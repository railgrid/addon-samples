<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Play, Plus, Power, ShieldAlert, ShieldCheck } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { errorMessage, type FlagsAPI } from '../api'
import {
  activeEnvironmentCount,
  environmentRuleFor,
  flagStatus,
  formatReason,
  knownEnvironments,
  NAME_PATTERN,
  newFlag,
  parseSubjectList,
  type EvaluationResult,
  type Flag,
} from '../addon'
import type { FlagsContext } from '../context'
import { routePath } from '../routes'
import { askToDelete, remove as removeFlag } from './remove'

const props = defineProps<{
  api: FlagsAPI
  ctx: FlagsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items, synced, error } = useWatchedCollection<Flag>(() => ({ fetch: props.ctx.fetch, target: props.api.watchTarget() }))

const selectedEnv = ref<string>('all')
const busyRow = ref<Record<string, boolean>>({})
const deleting = ref<Record<string, boolean>>({})
const actionError = ref('')

// Inline evaluator state
const evalFlagName = ref('')
const evalEnv = ref('production')
const evalSubject = ref('')
const evalBusy = ref(false)
const evalError = ref('')
const evalResult = ref<EvaluationResult | null>(null)

// Inline quick-create panel state
const showCreate = ref(false)
const createName = ref('')
const createKey = ref('')
const createDisplayName = ref('')
const createDescription = ref('')
const createDefault = ref(false)
const createTags = ref('')
const createError = ref('')
const createBusy = ref(false)

const environments = computed(() => knownEnvironments(items.value))
const envOptions = computed(() => environments.value.map(env => ({ value: env, label: env })))
const flagOptions = computed(() => items.value.map(f => ({
  value: f.metadata.name,
  label: f.spec?.displayName ? `${f.spec.displayName} (${f.spec.key || f.metadata.name})` : (f.spec?.key || f.metadata.name),
})))

watch(items, list => {
  if (!evalFlagName.value && list.length > 0) {
    evalFlagName.value = list[0].metadata.name
  } else if (evalFlagName.value && list.length > 0 && !list.some(f => f.metadata.name === evalFlagName.value)) {
    evalFlagName.value = list[0].metadata.name
  }
}, { immediate: true })

watch(selectedEnv, env => {
  if (env !== 'all') {
    evalEnv.value = env
  }
})

const filteredItems = computed(() => {
  if (selectedEnv.value === 'all') return items.value
  return items.value.filter(flag => {
    const rule = environmentRuleFor(flag, selectedEnv.value)
    return rule !== undefined || flag.spec?.killSwitch === true
  })
})

const totalFlags = computed(() => items.value.length)
const killSwitchedCount = computed(() => items.value.filter(f => f.spec?.killSwitch).length)
const activeEnvSum = computed(() => items.value.reduce((sum, f) => sum + activeEnvironmentCount(f), 0))
const partialRolloutCount = computed(() => items.value.filter(f =>
  !f.spec?.killSwitch && (f.spec?.environments ?? []).some(r => r.enabled && r.rolloutPercent > 0 && r.rolloutPercent < 100),
).length)

const activeEnvLabel = computed(() => (selectedEnv.value === 'all' ? 'production' : selectedEnv.value))

const columns = computed(() => [
  { key: 'name', label: 'Flag', primary: true },
  { key: 'key', label: 'Key' },
  { key: 'rollout', label: selectedEnv.value === 'all' ? 'Rollout (envs)' : `Rollout (${selectedEnv.value})` },
  { key: 'status', label: 'Status' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
])

const rows = computed(() => filteredItems.value.map(flag => {
  const rule = environmentRuleFor(flag, activeEnvLabel.value)
  const totalRules = (flag.spec?.environments ?? []).length
  const activeRules = activeEnvironmentCount(flag)
  const pct = flag.spec?.killSwitch
    ? 0
    : selectedEnv.value === 'all'
      ? (totalRules > 0 ? Math.round((activeRules / totalRules) * 100) : (flag.spec?.defaultValue ? 100 : 0))
      : (rule?.enabled ? rule.rolloutPercent : 0)

  return {
    name: flag.metadata.name,
    uid: flag.metadata.uid,
    displayName: flag.spec?.displayName || '',
    key: flag.spec?.key || flag.metadata.name,
    tags: flag.spec?.tags ?? [],
    killSwitch: !!flag.spec?.killSwitch,
    defaultValue: !!flag.spec?.defaultValue,
    ruleEnabled: rule?.enabled ?? false,
    ruleExists: !!rule,
    rolloutPercent: rule?.rolloutPercent ?? 0,
    activeRules,
    totalRules,
    progressPct: pct,
    status: deleting.value[flag.metadata.name] ? 'Deleting' : flagStatus(flag),
    flag,
    actions: '',
  }
}))

const detail = (name: unknown) => routePath({ page: 'detail', name: String(name) })

function statusTone(status: string): 'success' | 'warning' | 'danger' | 'muted' {
  if (status === 'Kill Switch') return 'danger'
  if (status === 'Ready') return 'success'
  if (status === 'Pending' || status === 'Deleting') return 'warning'
  return 'muted'
}

async function quickToggle(row: Record<string, unknown>) {
  const name = String(row.name)
  const env = activeEnvLabel.value
  const nextEnabled = !row.ruleEnabled
  actionError.value = ''
  busyRow.value = { ...busyRow.value, [name]: true }
  try {
    const res = await props.api.toggle(name, {
      environment: env,
      enabled: nextEnabled,
      ...(row.ruleExists ? {} : { rolloutPercent: nextEnabled ? 100 : 0 }),
    })
    toast('info', `${name} (${res.environment}) ${res.enabled ? 'enabled' : 'disabled'}.`)
  } catch (e) {
    actionError.value = `Could not toggle ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...busyRow.value }
    delete next[name]
    busyRow.value = next
  }
}

async function quickKillSwitch(row: Record<string, unknown>) {
  const name = String(row.name)
  const nextActive = !row.killSwitch
  actionError.value = ''
  busyRow.value = { ...busyRow.value, [name]: true }
  try {
    await props.api.killSwitch(name, { active: nextActive })
    toast(nextActive ? 'warning' : 'ok', nextActive ? `Kill switch activated for ${name}.` : `Kill switch released for ${name}.`)
  } catch (e) {
    actionError.value = `Could not update kill switch for ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...busyRow.value }
    delete next[name]
    busyRow.value = next
  }
}

async function remove(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDelete(name))) return
  actionError.value = ''
  deleting.value = { ...deleting.value, [name]: true }
  try {
    await removeFlag(props.api, name, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    actionError.value = `Could not delete ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...deleting.value }
    delete next[name]
    deleting.value = next
  }
}

async function runEvaluate() {
  if (!evalFlagName.value) {
    evalError.value = 'Select a flag to evaluate.'
    return
  }
  if (!evalEnv.value.trim()) {
    evalError.value = 'Select or enter an environment.'
    return
  }
  evalBusy.value = true
  evalError.value = ''
  evalResult.value = null
  try {
    evalResult.value = await props.api.evaluate(evalFlagName.value, {
      environment: evalEnv.value.trim(),
      ...(evalSubject.value.trim() ? { subject: evalSubject.value.trim() } : {}),
    })
  } catch (e) {
    evalError.value = errorMessage(e)
  } finally {
    evalBusy.value = false
  }
}

async function submitQuickCreate() {
  createError.value = ''
  const name = createName.value.trim()
  const key = (createKey.value.trim() || name)
  if (!NAME_PATTERN.test(name) || name.length > 63) {
    createError.value = 'Name must use lowercase letters, digits, and dashes (max 63 chars).'
    return
  }
  if (!key || key.length > 128) {
    createError.value = 'Flag key is required (max 128 chars).'
    return
  }
  createBusy.value = true
  try {
    await props.api.create(newFlag({
      name,
      key,
      displayName: createDisplayName.value.trim() || undefined,
      description: createDescription.value.trim() || undefined,
      defaultValue: createDefault.value,
      tags: parseSubjectList(createTags.value),
      environments: [
        { name: 'production', enabled: false, rolloutPercent: 0 },
        { name: 'staging', enabled: true, rolloutPercent: 100 },
        { name: 'development', enabled: true, rolloutPercent: 100 },
      ],
    }))
    toast('ok', `Flag ${name} created.`)
    evalFlagName.value = name
    createName.value = ''
    createKey.value = ''
    createDisplayName.value = ''
    createDescription.value = ''
    createDefault.value = false
    createTags.value = ''
    showCreate.value = false
  } catch (e) {
    createError.value = errorMessage(e)
  } finally {
    createBusy.value = false
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Feature Flags"
    subtitle="Deterministic FNV-1a percentage rollouts, allow/deny targeting lists, per-environment rules, and instant kill switches."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" @click="showCreate = !showCreate">
        <Plus :size="14" aria-hidden="true" /> {{ showCreate ? 'Hide form' : 'Quick create' }}
      </button>
      <a class="k-btn k-btn--primary" :href="href('new')" @click="go('new', $event)">
        <Plus :size="14" aria-hidden="true" /> New flag
      </a>
    </template>

    <div class="fl-sections">
      <div class="fl-kpis">
        <div class="fl-kpi-card">
          <span class="k-eyebrow">Total Flags</span>
          <span class="fl-kpi-value">{{ totalFlags }}</span>
        </div>
        <div class="fl-kpi-card">
          <span class="k-eyebrow">Active Envs</span>
          <span class="fl-kpi-value fl-kpi-value--success">{{ activeEnvSum }}</span>
        </div>
        <div class="fl-kpi-card">
          <span class="k-eyebrow">Partial Rollouts</span>
          <span class="fl-kpi-value fl-kpi-value--warning">{{ partialRolloutCount }}</span>
        </div>
        <div class="fl-kpi-card">
          <span class="k-eyebrow">Kill Switched</span>
          <span class="fl-kpi-value" :class="{ 'fl-kpi-value--danger': killSwitchedCount > 0 }">{{ killSwitchedCount }}</span>
        </div>
      </div>

      <ResourceSectionCard v-if="showCreate" title="Create Feature Flag" description="Creates a Flag with default production (0%), staging (100%), and development (100%) environment rules.">
        <form class="fl-sections" novalidate @submit.prevent="submitQuickCreate">
          <div class="fl-create-grid">
            <label class="fl-field" for="fl-quick-name">
              <span class="fl-field-label">Resource Name</span>
              <input id="fl-quick-name" v-model="createName" class="k-input" placeholder="new-checkout" autocomplete="off" required />
            </label>
            <label class="fl-field" for="fl-quick-key">
              <span class="fl-field-label">Flag Key</span>
              <input id="fl-quick-key" v-model="createKey" class="k-input" placeholder="new_checkout (defaults to name)" autocomplete="off" />
            </label>
            <label class="fl-field" for="fl-quick-display">
              <span class="fl-field-label">Display Name</span>
              <input id="fl-quick-display" v-model="createDisplayName" class="k-input" placeholder="New Checkout Flow" autocomplete="off" />
            </label>
            <label class="fl-field" for="fl-quick-tags">
              <span class="fl-field-label">Tags</span>
              <input id="fl-quick-tags" v-model="createTags" class="k-input" placeholder="billing, checkout" autocomplete="off" />
            </label>
          </div>
          <label class="fl-field" for="fl-quick-desc">
            <span class="fl-field-label">Description</span>
            <input id="fl-quick-desc" v-model="createDescription" class="k-input" placeholder="What this flag gates" autocomplete="off" />
          </label>
          <div class="fl-rule-actions">
            <label class="fl-inline-check">
              <input v-model="createDefault" type="checkbox" />
              <span>Default value enabled when no environment rule matches</span>
            </label>
          </div>
          <InlineNotification v-if="createError" tone="error" :message="createError" dismissible @dismiss="createError = ''" />
          <div class="fl-btn-group">
            <button class="k-btn k-btn--primary" type="submit" :disabled="createBusy">
              {{ createBusy ? 'Creating…' : 'Create flag' }}
            </button>
            <button class="k-btn k-btn--ghost" type="button" @click="showCreate = false">Cancel</button>
          </div>
        </form>
      </ResourceSectionCard>

      <div class="fl-toolbar-card">
        <span class="fl-toolbar-label">Environment filter</span>
        <div class="fl-env-tabs" role="tablist" aria-label="Filter flags by environment">
          <button
            class="fl-env-tab"
            :class="{ 'is-active': selectedEnv === 'all' }"
            type="button"
            role="tab"
            :aria-selected="selectedEnv === 'all'"
            @click="selectedEnv = 'all'"
          >
            All ({{ items.length }})
          </button>
          <button
            v-for="env in environments"
            :key="env"
            class="fl-env-tab"
            :class="{ 'is-active': selectedEnv === env }"
            type="button"
            role="tab"
            :aria-selected="selectedEnv === env"
            @click="selectedEnv = env"
          >
            {{ env }}
          </button>
        </div>
      </div>

      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="Feature flags"
        row-key="name"
        searchable
        search-placeholder="Search flags…"
        :loaded="synced"
        empty-text="No feature flags match this filter. Create one to get started."
        :row-aria-label="(row) => `Open flag ${String(row.name)}`"
        @row-click="(row) => go(detail(row.name))"
      >
        <template #name="{ row }">
          <div>
            <a class="k-btn k-btn--ghost k-table-resource-link" :href="href(detail(row.name))" @click.stop="go(detail(row.name), $event)">
              {{ row.displayName || row.name }}
            </a>
            <div v-if="(row.tags as string[]).length || row.killSwitch" class="fl-tag-row">
              <span v-if="row.killSwitch" class="k-badge fl-badge-kill">KILL SWITCH</span>
              <span v-for="tag in (row.tags as string[])" :key="tag" class="k-badge">{{ tag }}</span>
            </div>
          </div>
        </template>

        <template #key="{ value }">
          <code class="fl-key-code">{{ value }}</code>
        </template>

        <template #rollout="{ row }">
          <div class="fl-rollout">
            <div class="fl-rollout-meta">
              <template v-if="row.killSwitch">
                <span>Forced OFF</span>
                <span>0%</span>
              </template>
              <template v-else-if="selectedEnv === 'all'">
                <span>{{ row.activeRules }} / {{ row.totalRules || 0 }} active</span>
                <span>{{ row.progressPct }}%</span>
              </template>
              <template v-else-if="!row.ruleExists">
                <span>Default ({{ row.defaultValue ? 'on' : 'off' }})</span>
                <span>{{ row.defaultValue ? '100%' : '0%' }}</span>
              </template>
              <template v-else>
                <span>{{ row.ruleEnabled ? 'Enabled' : 'Disabled' }}</span>
                <span>{{ row.ruleEnabled ? row.rolloutPercent : 0 }}%</span>
              </template>
            </div>
            <div class="fl-progress" role="progressbar" :aria-valuenow="Number(row.progressPct)" aria-valuemin="0" aria-valuemax="100">
              <div
                class="fl-progress-bar"
                :class="{
                  'fl-progress-bar--danger': row.killSwitch,
                  'fl-progress-bar--off': !row.killSwitch && Number(row.progressPct) === 0,
                  'fl-progress-bar--success': !row.killSwitch && Number(row.progressPct) === 100,
                }"
                :style="{ width: `${row.progressPct}%` }"
              />
            </div>
          </div>
        </template>

        <template #status="{ row }">
          <StatusBadge :status="String(row.status)" :tone="statusTone(String(row.status))" />
        </template>

        <template #actions="{ row }">
          <div class="fl-row-actions" @click.stop>
            <button
              class="k-btn k-btn--ghost"
              type="button"
              :disabled="!!busyRow[String(row.name)] || !!row.killSwitch"
              :title="`${row.ruleEnabled ? 'Disable' : 'Enable'} ${activeEnvLabel}`"
              @click="quickToggle(row)"
            >
              <Power :size="13" aria-hidden="true" />
              {{ row.ruleEnabled ? `Off (${activeEnvLabel})` : `On (${activeEnvLabel})` }}
            </button>
            <button
              class="k-btn"
              :class="row.killSwitch ? 'k-btn--ghost' : 'k-btn--danger'"
              type="button"
              :disabled="!!busyRow[String(row.name)]"
              @click="quickKillSwitch(row)"
            >
              <ShieldCheck v-if="row.killSwitch" :size="13" aria-hidden="true" />
              <ShieldAlert v-else :size="13" aria-hidden="true" />
              {{ row.killSwitch ? 'Release' : 'Kill' }}
            </button>
            <ResourceTableDeleteButton
              :label="`Delete flag ${String(row.name)}`"
              :busy-label="`Deleting flag ${String(row.name)}…`"
              :busy="!!deleting[String(row.name)]"
              :disabled="!!deleting[String(row.name)]"
              @click="remove(row)"
            />
          </div>
        </template>
      </ResourceTable>

      <ResourceSectionCard title="Flag Evaluator" description="Test flag evaluation against the add-on's deterministic FNV-1a engine.">
        <form class="fl-eval-grid" @submit.prevent="runEvaluate">
          <div class="fl-field">
            <label class="fl-field-label" for="fl-list-eval-flag">Flag</label>
            <FormSelect
              id="fl-list-eval-flag"
              v-model="evalFlagName"
              :options="flagOptions"
              placeholder="Select a flag"
              :disabled="!flagOptions.length"
            />
          </div>
          <div class="fl-field">
            <label class="fl-field-label" for="fl-list-eval-env">Environment</label>
            <FormSelect
              id="fl-list-eval-env"
              v-model="evalEnv"
              :options="envOptions"
              placeholder="Select environment"
            />
          </div>
          <label class="fl-field" for="fl-list-eval-subject">
            <span class="fl-field-label">Subject (optional)</span>
            <input id="fl-list-eval-subject" v-model="evalSubject" class="k-input" placeholder="user-123" autocomplete="off" />
          </label>
          <button class="k-btn k-btn--primary" type="submit" :disabled="evalBusy || !flagOptions.length">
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
            <code class="fl-key-code">{{ evalResult.key }}</code>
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
    </div>
  </ResourcePage>
</template>
