<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { useWatchRefresh, useWatchedCollection } from '@portal/portalkit/useWatch'
import { MessageSquare, Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  formatTimestamp,
  freezePhase,
  overridePhase,
  phaseTone,
  type DeployOverride,
  type FreezeWindow,
  type GateDecision,
} from '../addon'
import { errorMessage, type ReleaseGatesAPI } from '../api'
import { canAskAssistant, type AssistantEvent, type ReleaseGatesContext } from '../context'
import { routePath } from '../routes'
import { askDeleteFreeze, deleteFreeze } from './confirm'

const props = defineProps<{
  api: ReleaseGatesAPI
  ctx: ReleaseGatesContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const fw = ref<FreezeWindow | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleting = ref(false)

const checkEnv = ref('')
const checkService = ref('')
const checking = ref(false)
const checkError = ref('')
const checkResult = ref<GateDecision | null>(null)

const { items: allOverrides } = useWatchedCollection<DeployOverride>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.overridesWatchTarget(),
}))

const linkedOverrides = computed(() => allOverrides.value.filter(o => o.spec?.freezeRef === props.name))

async function load() {
  loading.value = true
  try {
    fw.value = await props.api.getFreeze(props.name)
    if (!checkEnv.value && fw.value.spec?.environments?.length) {
      checkEnv.value = fw.value.spec.environments[0]
    }
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `FreezeWindow "${props.name}" was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.freezesWatchTarget(props.name)] }), load)

const citedHere = computed(() => props.cited?.resource === 'freezewindows' && props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.resource === 'freezewindows' && event?.name === props.name) void load()
})

const phase = computed(() => (fw.value ? freezePhase(fw.value) : ''))
const showAsk = computed(() => canAskAssistant(props.ctx))

async function runCheck() {
  if (!checkEnv.value.trim()) {
    checkError.value = 'Enter an environment.'
    return
  }
  checking.value = true
  checkError.value = ''
  checkResult.value = null
  try {
    checkResult.value = await props.api.checkAllowed(props.name, checkEnv.value.trim(), checkService.value.trim())
  } catch (e) {
    checkError.value = errorMessage(e)
  } finally {
    checking.value = false
  }
}

function ask() {
  const item = fw.value
  const message = item
    ? `Explain FreezeWindow "${props.name}" (phase: ${phase.value}, environments: ${(item.spec?.environments ?? []).join(', ')}, services: ${(item.spec?.services ?? []).join(', ') || 'all'}). Are there any active or pending overrides targeting it?`
    : `Explain FreezeWindow "${props.name}" in this workspace.`
  props.ctx.askAssistant?.(message)
}

async function destroy() {
  if (!(await askDeleteFreeze(props.name))) return
  deleting.value = true
  try {
    await deleteFreeze(props.api, props.name, fw.value?.metadata.uid)
    props.go('gates', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('gates') ?? ''" @back="go('gates', $event)">Release Gates</ResourceBackLink>
  <ResourcePage
    :title="fw?.spec?.displayName || name"
    kind="FreezeWindow"
    :loaded="loaded && !!fw"
    :loading="loading"
    :error="error"
    :stale="!!fw && !!error"
    retryable
    @retry="load"
  >
    <template v-if="phase" #status>
      <StatusBadge :status="phase" :tone="phaseTone(phase)" />
    </template>
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!fw" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !fw" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="rg-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply. Showing current live state."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <template v-if="fw">
        <ResourceSectionCard title="Window specification" description="Scope and schedule for this freeze.">
          <dl class="rg-facts">
            <dt>Object name</dt><dd>{{ fw.metadata.name }}</dd>
            <dt>Environments</dt><dd>{{ (fw.spec?.environments ?? []).join(', ') || '—' }}</dd>
            <dt>Services</dt><dd>{{ (fw.spec?.services ?? []).join(', ') || 'All services' }}</dd>
            <dt>Starts at</dt><dd>{{ formatTimestamp(fw.spec?.startsAt) }}</dd>
            <dt>Ends at</dt><dd>{{ formatTimestamp(fw.spec?.endsAt) }}</dd>
            <dt>Owner</dt><dd>{{ fw.spec?.owner || '—' }}</dd>
            <dt>Reason</dt><dd>{{ fw.spec?.reason || '—' }}</dd>
          </dl>
        </ResourceSectionCard>

        <section class="rg-panel" aria-label="Check deploy gate">
          <div class="rg-panel__header">
            <div>
              <h3 class="rg-panel__title">Check Deploy Gate</h3>
              <p class="rg-panel__description">Evaluate whether a deploy is allowed right now.</p>
            </div>
          </div>
          <form class="rg-inline-form" @submit.prevent="runCheck">
            <label class="rg-field rg-field--grow" for="rg-detail-env">
              <span class="rg-field-label">Environment</span>
              <input id="rg-detail-env" v-model="checkEnv" class="k-input" placeholder="prod" required />
            </label>
            <label class="rg-field rg-field--grow" for="rg-detail-svc">
              <span class="rg-field-label">Service (optional)</span>
              <input id="rg-detail-svc" v-model="checkService" class="k-input" placeholder="payments" />
            </label>
            <button class="k-btn k-btn--primary" type="submit" :disabled="checking">
              {{ checking ? 'Checking…' : 'Check allowed' }}
            </button>
          </form>
          <InlineNotification v-if="checkError" tone="error" :message="checkError" dismissible @dismiss="checkError = ''" />
          <InlineNotification
            v-if="checkResult"
            :tone="checkResult.allowed ? 'success' : 'error'"
            :title="checkResult.allowed ? 'Deploy allowed' : `Deploy blocked by ${checkResult.blockedByFreeze}`"
            :message="checkResult.reason"
            dismissible
            @dismiss="checkResult = null"
          />
        </section>

        <ResourceSectionCard title="Overrides" description="DeployOverride requests targeting this freeze window.">
          <p v-if="linkedOverrides.length === 0" class="rg-muted">No overrides reference this freeze window.</p>
          <table v-else class="k-table">
            <thead>
              <tr>
                <th>Override</th>
                <th>Target</th>
                <th>Phase</th>
                <th>Expires</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="ovr in linkedOverrides" :key="ovr.metadata.name">
                <td>
                  <a
                    class="k-btn k-btn--text k-table-resource-link"
                    :href="href(routePath({ page: 'override-detail', name: ovr.metadata.name }))"
                    @click="go(routePath({ page: 'override-detail', name: ovr.metadata.name }), $event)"
                  >
                    {{ ovr.metadata.name }}
                  </a>
                </td>
                <td>{{ ovr.spec?.environment }}{{ ovr.spec?.service ? `/${ovr.spec.service}` : ' (all)' }}</td>
                <td><StatusBadge :status="overridePhase(ovr)" :tone="phaseTone(overridePhase(ovr))" /></td>
                <td>{{ formatTimestamp(ovr.status?.expiresAt) }}</td>
              </tr>
            </tbody>
          </table>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="fw.status?.conditions ?? []"
          :generation="fw.metadata.generation"
          :observed-generation="fw.status?.observedGeneration"
          empty-text="No reconciliation conditions reported yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
