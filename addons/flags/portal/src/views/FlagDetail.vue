<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { MessageSquare, Play, Plus, Power, Save, ShieldAlert, ShieldCheck, Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { errorMessage, type FlagsAPI } from '../api'
import {
  DEFAULT_ENVIRONMENTS,
  flagStatus,
  formatReason,
  formatSubjectList,
  parseSubjectList,
  type EnvironmentRule,
  type EvaluationResult,
  type Flag,
} from '../addon'
import { canAskAssistant, type AssistantEvent, type FlagsContext } from '../context'
import { askToDelete, remove } from './remove'

const props = defineProps<{
  api: FlagsAPI
  ctx: FlagsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

interface EditableRule {
  name: string
  enabled: boolean
  rolloutPercent: number
  allowText: string
  denyText: string
}

const flag = ref<Flag | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const actionError = ref('')
const saveBusy = ref(false)
const killBusy = ref(false)
const deleting = ref(false)
const dirty = ref(false)
const ruleBusy = ref<Record<string, boolean>>({})

const editableRules = ref<EditableRule[]>([])
const newEnvName = ref('')

// Evaluator panel state
const evalEnv = ref('production')
const evalSubject = ref('')
const evalBusy = ref(false)
const evalError = ref('')
const evalResult = ref<EvaluationResult | null>(null)

function syncEditableRules(next: Flag) {
  editableRules.value = (next.spec?.environments ?? []).map(rule => ({
    name: rule.name,
    enabled: !!rule.enabled,
    rolloutPercent: Math.max(0, Math.min(100, Number(rule.rolloutPercent ?? 0))),
    allowText: formatSubjectList(rule.allowList),
    denyText: formatSubjectList(rule.denyList),
  }))
  if (!evalEnv.value && editableRules.value.length > 0) {
    evalEnv.value = editableRules.value[0].name
  }
  dirty.value = false
}

async function load() {
  loading.value = true
  try {
    const next = await props.api.get(props.name)
    flag.value = next
    if (!dirty.value) {
      syncEditableRules(next)
    }
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `There is no Flag ${props.name} in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchTarget(props.name)] }), load)

const citedHere = computed(() => props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.name === props.name) void load()
})

const status = computed(() => (flag.value ? flagStatus(flag.value) : ''))
const showAsk = computed(() => canAskAssistant(props.ctx))

const envOptions = computed(() => {
  const seen = new Set<string>()
  const opts: { value: string; label: string }[] = []
  const add = (env: string) => {
    const k = env.toLowerCase()
    if (!seen.has(k)) {
      seen.add(k)
      opts.push({ value: env, label: env })
    }
  }
  for (const rule of editableRules.value) add(rule.name)
  for (const env of DEFAULT_ENVIRONMENTS) add(env)
  return opts
})

function statusTone(s: string): 'success' | 'warning' | 'danger' | 'muted' {
  if (s === 'Kill Switch') return 'danger'
  if (s === 'Ready') return 'success'
  if (s === 'Pending' || s === 'Deleting') return 'warning'
  return 'muted'
}

function addEnvironment() {
  const env = newEnvName.value.trim()
  if (!env) return
  if (editableRules.value.some(r => r.name.toLowerCase() === env.toLowerCase())) {
    actionError.value = `Environment "${env}" already exists.`
    return
  }
  editableRules.value.push({
    name: env,
    enabled: false,
    rolloutPercent: 0,
    allowText: '',
    denyText: '',
  })
  evalEnv.value = env
  newEnvName.value = ''
  dirty.value = true
  actionError.value = ''
}

function removeEnvironment(index: number) {
  editableRules.value.splice(index, 1)
  dirty.value = true
}

function clampPercent(rule: EditableRule) {
  const n = Number(rule.rolloutPercent)
  rule.rolloutPercent = Number.isFinite(n) ? Math.max(0, Math.min(100, Math.round(n))) : 0
  dirty.value = true
}

async function saveRules() {
  if (!flag.value) return
  saveBusy.value = true
  actionError.value = ''
  try {
    const environments: EnvironmentRule[] = editableRules.value.map(r => ({
      name: r.name.trim(),
      enabled: r.enabled,
      rolloutPercent: Math.max(0, Math.min(100, Math.round(Number(r.rolloutPercent) || 0))),
      allowList: parseSubjectList(r.allowText),
      denyList: parseSubjectList(r.denyText),
    }))
    const updated: Flag = {
      ...flag.value,
      spec: {
        ...flag.value.spec,
        environments,
      },
    }
    const saved = await props.api.update(updated)
    flag.value = saved
    syncEditableRules(saved)
    toast('ok', `Saved environment rules for ${props.name}.`)
  } catch (e) {
    actionError.value = `Could not save rules: ${errorMessage(e)}`
  } finally {
    saveBusy.value = false
  }
}

async function quickToggleRule(rule: EditableRule) {
  actionError.value = ''
  ruleBusy.value = { ...ruleBusy.value, [rule.name]: true }
  try {
    const nextEnabled = !rule.enabled
    const res = await props.api.toggle(props.name, {
      environment: rule.name,
      enabled: nextEnabled,
      rolloutPercent: rule.rolloutPercent,
    })
    rule.enabled = res.enabled
    rule.rolloutPercent = res.rolloutPercent
    toast('info', `${props.name} (${res.environment}) ${res.enabled ? 'enabled' : 'disabled'}.`)
    await load()
  } catch (e) {
    actionError.value = `Could not toggle ${rule.name}: ${errorMessage(e)}`
  } finally {
    const next = { ...ruleBusy.value }
    delete next[rule.name]
    ruleBusy.value = next
  }
}

async function toggleKillSwitch() {
  if (!flag.value) return
  const nextActive = !flag.value.spec?.killSwitch
  killBusy.value = true
  actionError.value = ''
  try {
    await props.api.killSwitch(props.name, { active: nextActive })
    toast(nextActive ? 'warning' : 'ok', nextActive ? `Kill switch activated for ${props.name}.` : `Kill switch released for ${props.name}.`)
    await load()
  } catch (e) {
    actionError.value = `Kill switch update failed: ${errorMessage(e)}`
  } finally {
    killBusy.value = false
  }
}

async function runEvaluate() {
  if (!evalEnv.value.trim()) {
    evalError.value = 'Select an environment to evaluate.'
    return
  }
  evalBusy.value = true
  evalError.value = ''
  evalResult.value = null
  try {
    evalResult.value = await props.api.evaluate(props.name, {
      environment: evalEnv.value.trim(),
      ...(evalSubject.value.trim() ? { subject: evalSubject.value.trim() } : {}),
    })
  } catch (e) {
    evalError.value = errorMessage(e)
  } finally {
    evalBusy.value = false
  }
}

function ask() {
  const f = flag.value
  const envSummary = (f?.spec?.environments ?? [])
    .map(r => `${r.name}: ${r.enabled ? `${r.rolloutPercent}%` : 'disabled'}`)
    .join(', ')
  const message = f
    ? `Explain feature flag "${props.name}" (key "${f.spec?.key ?? props.name}") in this workspace: killSwitch=${!!f.spec?.killSwitch}, defaultValue=${!!f.spec?.defaultValue}, environments=[${envSummary || 'none'}]. What happens during evaluation, and are there any risks or misconfigurations?`
    : `Explain feature flag "${props.name}" in this workspace.`
  props.ctx.askAssistant?.(message)
}

async function destroy() {
  if (!(await askToDelete(props.name))) return
  deleting.value = true
  try {
    await remove(props.api, props.name, flag.value?.metadata.uid)
    props.go('flags', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('flags') ?? ''" @back="go('flags', $event)">Feature Flags</ResourceBackLink>
  <ResourcePage
    :title="flag?.spec?.displayName || name"
    kind="Flag"
    :loaded="loaded && !!flag"
    :loading="loading"
    :error="error"
    :stale="!!flag && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status>
      <StatusBadge :status="status" :tone="statusTone(status)" />
    </template>
    <template #actions>
      <button
        class="k-btn"
        :class="flag?.spec?.killSwitch ? 'k-btn--primary' : 'k-btn--danger'"
        type="button"
        :disabled="killBusy || !flag"
        @click="toggleKillSwitch"
      >
        <ShieldCheck v-if="flag?.spec?.killSwitch" :size="14" aria-hidden="true" />
        <ShieldAlert v-else :size="14" aria-hidden="true" />
        {{ killBusy ? 'Updating…' : (flag?.spec?.killSwitch ? 'Release Kill Switch' : 'Activate Kill Switch') }}
      </button>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!flag" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !flag" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="fl-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply. Showing current state."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />
      <InlineNotification
        v-if="flag?.spec?.killSwitch"
        tone="warning"
        title="Kill switch is active"
        message="Every evaluation of this flag currently returns false with reason kill_switch, overriding allow lists and rollouts."
      />
      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <template v-if="flag">
        <ResourceSectionCard title="Overview" description="Flag metadata, defaults, and latest audit information.">
          <dl class="fl-facts">
            <dt>Resource Name</dt><dd><code class="fl-key-code">{{ flag.metadata.name }}</code></dd>
            <dt>Flag Key</dt><dd><code class="fl-key-code">{{ flag.spec?.key || flag.metadata.name }}</code></dd>
            <dt>Description</dt><dd>{{ flag.spec?.description || '—' }}</dd>
            <dt>Default Value</dt><dd>{{ flag.spec?.defaultValue ? 'true' : 'false' }}</dd>
            <dt>Active Environments</dt><dd>{{ flag.status?.activeEnvironments ?? 0 }}</dd>
            <dt>Last Toggled By</dt><dd>{{ flag.status?.lastToggledBy || '—' }}</dd>
            <dt>Last Toggled At</dt><dd>{{ flag.status?.lastToggledAt || '—' }}</dd>
            <dt>Tags</dt>
            <dd>
              <div v-if="(flag.spec?.tags ?? []).length" class="fl-tag-row">
                <span v-for="tag in flag.spec?.tags" :key="tag" class="k-badge">{{ tag }}</span>
              </div>
              <span v-else>—</span>
            </dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Environment Rules" description="Precedence: kill switch → deny list → allow list → disabled env → FNV-1a rollout % → default value.">
          <div class="fl-rule-list">
            <p v-if="!editableRules.length" class="fl-empty-note">
              No environment rules configured. Evaluations fall back to defaultValue ({{ flag.spec?.defaultValue ? 'true' : 'false' }}).
            </p>
            <div v-for="(rule, index) in editableRules" :key="rule.name" class="fl-rule-card">
              <div class="fl-rule-head">
                <div class="fl-rule-title">
                  <span>{{ rule.name }}</span>
                  <span class="k-badge" :class="rule.enabled ? 'fl-badge-true' : 'fl-badge-false'">
                    {{ rule.enabled ? `${rule.rolloutPercent}%` : 'Disabled' }}
                  </span>
                </div>
                <div class="fl-rule-actions">
                  <button
                    class="k-btn k-btn--ghost"
                    type="button"
                    :disabled="!!ruleBusy[rule.name]"
                    @click="quickToggleRule(rule)"
                  >
                    <Power :size="13" aria-hidden="true" />
                    {{ rule.enabled ? 'Quick disable' : 'Quick enable' }}
                  </button>
                  <button class="k-btn k-btn--danger" type="button" @click="removeEnvironment(index)">
                    <Trash2 :size="13" aria-hidden="true" /> Remove
                  </button>
                </div>
              </div>

              <div class="fl-rule-grid">
                <div class="fl-field">
                  <span class="fl-field-label">Enabled</span>
                  <label class="fl-inline-check">
                    <input v-model="rule.enabled" type="checkbox" @change="dirty = true" />
                    <span>{{ rule.enabled ? 'Active for rollout' : 'Off (env_disabled)' }}</span>
                  </label>
                </div>

                <div class="fl-field">
                  <span class="fl-field-label">Rollout Percent (0–100)</span>
                  <div class="fl-range-row">
                    <input
                      v-model.number="rule.rolloutPercent"
                      class="fl-range-input"
                      type="range"
                      min="0"
                      max="100"
                      @input="clampPercent(rule)"
                    />
                    <input
                      v-model.number="rule.rolloutPercent"
                      class="k-input fl-number-input"
                      type="number"
                      min="0"
                      max="100"
                      @change="clampPercent(rule)"
                    />
                  </div>
                  <div class="fl-progress">
                    <div
                      class="fl-progress-bar"
                      :class="{
                        'fl-progress-bar--off': !rule.enabled || rule.rolloutPercent === 0,
                        'fl-progress-bar--success': rule.enabled && rule.rolloutPercent === 100,
                      }"
                      :style="{ width: `${rule.enabled ? rule.rolloutPercent : 0}%` }"
                    />
                  </div>
                </div>
              </div>

              <div class="fl-rule-grid">
                <label class="fl-field" :for="`fl-allow-${index}`">
                  <span class="fl-field-label">Allow List (always true)</span>
                  <textarea
                    :id="`fl-allow-${index}`"
                    v-model="rule.allowText"
                    class="k-input fl-textarea"
                    placeholder="user-1, vip@example.com"
                    @input="dirty = true"
                  />
                  <span class="fl-field-hint">Comma or newline separated subject IDs.</span>
                </label>
                <label class="fl-field" :for="`fl-deny-${index}`">
                  <span class="fl-field-label">Deny List (always false; beats allow list)</span>
                  <textarea
                    :id="`fl-deny-${index}`"
                    v-model="rule.denyText"
                    class="k-input fl-textarea"
                    placeholder="blocked-user"
                    @input="dirty = true"
                  />
                  <span class="fl-field-hint">Comma or newline separated subject IDs.</span>
                </label>
              </div>
            </div>

            <div class="fl-add-env-row">
              <label class="fl-field" for="fl-new-env">
                <span class="fl-field-label">Add environment rule</span>
                <input
                  id="fl-new-env"
                  v-model="newEnvName"
                  class="k-input"
                  placeholder="canary"
                  autocomplete="off"
                  @keyup.enter="addEnvironment"
                />
              </label>
              <button class="k-btn k-btn--ghost" type="button" @click="addEnvironment">
                <Plus :size="14" aria-hidden="true" /> Add
              </button>
              <button class="k-btn k-btn--primary" type="button" :disabled="saveBusy" @click="saveRules">
                <Save :size="14" aria-hidden="true" /> {{ saveBusy ? 'Saving…' : (dirty ? 'Save changes' : 'Save rules') }}
              </button>
            </div>
          </div>
        </ResourceSectionCard>

        <ResourceSectionCard title="Evaluator" description="Evaluate this flag server-side using the evaluate verb.">
          <form class="fl-eval-grid" @submit.prevent="runEvaluate">
            <div class="fl-field">
              <label class="fl-field-label" for="fl-detail-eval-env">Environment</label>
              <FormSelect
                id="fl-detail-eval-env"
                v-model="evalEnv"
                :options="envOptions"
                placeholder="Select environment"
              />
            </div>
            <label class="fl-field" for="fl-detail-eval-subject">
              <span class="fl-field-label">Subject (optional)</span>
              <input id="fl-detail-eval-subject" v-model="evalSubject" class="k-input" placeholder="user-42" autocomplete="off" />
            </label>
            <button class="k-btn k-btn--primary" type="submit" :disabled="evalBusy">
              <Play :size="14" aria-hidden="true" /> {{ evalBusy ? 'Evaluating…' : 'Evaluate' }}
            </button>
          </form>

          <InlineNotification v-if="evalError" tone="error" :message="evalError" dismissible @dismiss="evalError = ''" />

          <div v-if="evalResult" class="fl-eval-result" role="status">
            <div class="fl-eval-result-head">
              <span class="k-badge" :class="evalResult.value ? 'fl-badge-true' : 'fl-badge-false'">
                {{ evalResult.value ? 'TRUE' : 'FALSE' }}
              </span>
              <span class="k-badge">{{ formatReason(evalResult.reason) }}</span>
            </div>
            <div class="fl-eval-result-meta">
              <div>Environment: <strong>{{ evalResult.environment }}</strong></div>
              <div>Matched rule: <strong>{{ evalResult.matchedRule || '—' }}</strong></div>
              <div>FNV-1a bucket: <strong>{{ evalResult.bucket }} / 99</strong></div>
            </div>
            <div class="fl-bucket-track" role="progressbar" :aria-valuenow="evalResult.bucket" aria-valuemin="0" aria-valuemax="99">
              <div class="fl-bucket-fill" :style="{ width: `${evalResult.bucket + 1}%` }" />
            </div>
          </div>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="flag.status?.conditions ?? []"
          :generation="flag.metadata.generation"
          :observed-generation="flag.status?.observedGeneration"
          empty-text="The add-on has not reported conditions for this Flag yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
