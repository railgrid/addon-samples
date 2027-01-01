<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Check, Plus, ShieldOff, X } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  DEFAULT_OVERRIDE_DURATION_MINUTES,
  MAX_OVERRIDE_DURATION_MINUTES,
  NAME_PATTERN,
  formatTimestamp,
  newDeployOverride,
  overrideBucket,
  overridePhase,
  phaseTone,
  type DeployOverride,
  type FreezeWindow,
} from '../addon'
import { errorMessage, type ReleaseGatesAPI } from '../api'
import type { ReleaseGatesContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: ReleaseGatesAPI
  ctx: ReleaseGatesContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const {
  items: overrides,
  synced: overridesSynced,
  error: overridesError,
} = useWatchedCollection<DeployOverride>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.overridesWatchTarget(),
}))

const { items: freezes } = useWatchedCollection<FreezeWindow>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.freezesWatchTarget(),
}))

type TabKey = 'pending' | 'active' | 'history'
const activeTab = ref<TabKey>('pending')
const showCreate = ref(false)
const actionError = ref('')
const busyName = ref('')

// Inline decision drawer state (for Deny note or optional Approve/Revoke note)
const decision = ref<{ name: string; action: 'approve' | 'deny' | 'revoke'; note: string } | null>(null)
const decisionError = ref('')

// Create override form state
const ovrName = ref('')
const ovrFreezeRef = ref('')
const ovrEnv = ref('prod')
const ovrService = ref('')
const ovrRequester = ref('')
const ovrJustification = ref('')
const ovrDuration = ref(String(DEFAULT_OVERRIDE_DURATION_MINUTES))
const formError = ref('')
const creating = ref(false)

const freezeOptions = computed<FormSelectOption[]>(() =>
  freezes.value.map(fw => ({
    value: fw.metadata.name,
    label: fw.spec?.displayName ? `${fw.spec.displayName} (${fw.metadata.name})` : fw.metadata.name,
  })),
)

const selectedFreezeRef = computed({
  get: () => ovrFreezeRef.value || freezes.value[0]?.metadata.name || '',
  set: (value: string) => { ovrFreezeRef.value = value },
})

const pendingList = computed(() => overrides.value.filter(o => overrideBucket(o) === 'pending'))
const activeList = computed(() => overrides.value.filter(o => overrideBucket(o) === 'active'))
const historyList = computed(() => overrides.value.filter(o => overrideBucket(o) === 'history'))

const filtered = computed(() => {
  if (activeTab.value === 'pending') return pendingList.value
  if (activeTab.value === 'active') return activeList.value
  return historyList.value
})

const columns = [
  { key: 'name', label: 'Override', primary: true },
  { key: 'freezeRef', label: 'Freeze' },
  { key: 'target', label: 'Target' },
  { key: 'duration', label: 'TTL' },
  { key: 'phase', label: 'Phase' },
  { key: 'expiresAt', label: 'Expires' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() => filtered.value.map(ovr => ({
  name: ovr.metadata.name,
  freezeRef: ovr.spec?.freezeRef ?? '—',
  target: ovr.spec?.service ? `${ovr.spec.environment}/${ovr.spec.service}` : `${ovr.spec?.environment ?? '—'} (all)`,
  duration: `${ovr.spec?.durationMinutes ?? DEFAULT_OVERRIDE_DURATION_MINUTES}m`,
  phase: overridePhase(ovr),
  expiresAt: formatTimestamp(ovr.status?.expiresAt),
  actions: '',
})))

const detail = (name: unknown) => routePath({ page: 'override-detail', name: String(name) })

function openDecision(name: string, action: 'approve' | 'deny' | 'revoke') {
  decisionError.value = ''
  decision.value = { name, action, note: '' }
}

async function submitDecision() {
  if (!decision.value) return
  const { name, action, note } = decision.value
  if (action === 'deny' && !note.trim()) {
    decisionError.value = 'A note is required when denying an override.'
    return
  }
  busyName.value = name
  decisionError.value = ''
  actionError.value = ''
  try {
    if (action === 'approve') {
      await props.api.approveOverride(name, note)
      toast('ok', `Override ${name} approved.`)
    } else if (action === 'deny') {
      await props.api.denyOverride(name, note)
      toast('info', `Override ${name} denied.`)
    } else {
      await props.api.revokeOverride(name, note)
      toast('info', `Override ${name} revoked.`)
    }
    decision.value = null
  } catch (e) {
    decisionError.value = errorMessage(e)
  } finally {
    busyName.value = ''
  }
}

async function createOverride() {
  formError.value = ''
  const name = ovrName.value.trim()
  const freezeRef = selectedFreezeRef.value.trim()
  const env = ovrEnv.value.trim()
  const justification = ovrJustification.value.trim()
  const duration = Number(ovrDuration.value)

  if (!NAME_PATTERN.test(name) || name.length > 63) {
    formError.value = 'Name must use lowercase letters, digits, and dashes (max 63 chars).'
    return
  }
  if (!freezeRef) {
    formError.value = 'Select a freeze window to override.'
    return
  }
  if (!env) {
    formError.value = 'Target environment is required.'
    return
  }
  if (!justification) {
    formError.value = 'Justification is required.'
    return
  }
  if (!Number.isInteger(duration) || duration < 1 || duration > MAX_OVERRIDE_DURATION_MINUTES) {
    formError.value = `Duration must be a whole number between 1 and ${MAX_OVERRIDE_DURATION_MINUTES} minutes.`
    return
  }

  creating.value = true
  try {
    await props.api.createOverride(newDeployOverride({
      name,
      freezeRef,
      environment: env,
      service: ovrService.value,
      requester: ovrRequester.value,
      justification,
      durationMinutes: duration,
    }))
    toast('ok', `Override request ${name} created (Pending approval).`)
    showCreate.value = false
    activeTab.value = 'pending'
    ovrName.value = ''
    ovrService.value = ''
    ovrRequester.value = ''
    ovrJustification.value = ''
    ovrDuration.value = String(DEFAULT_OVERRIDE_DURATION_MINUTES)
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `Override "${name}" already exists.` : errorMessage(e)
  } finally {
    creating.value = false
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Overrides"
    subtitle="Request, approve, deny, or revoke time-limited exceptions to active freeze windows."
    :loaded="overridesSynced"
    :error="overridesError || null"
    :stale="overridesSynced && !!overridesError"
  >
    <template #actions>
      <a class="k-btn k-btn--ghost" :href="href('gates')" @click="go('gates', $event)">Release Gates</a>
      <button class="k-btn k-btn--primary" type="button" @click="showCreate = !showCreate">
        <component :is="showCreate ? X : Plus" :size="14" aria-hidden="true" />
        {{ showCreate ? 'Close form' : 'Request override' }}
      </button>
    </template>

    <div class="rg-sections">
      <!-- Create Override Form -->
      <section v-if="showCreate" class="rg-panel" aria-label="Request deploy override">
        <div class="rg-panel__header">
          <div>
            <h3 class="rg-panel__title">Request deploy override</h3>
            <p class="rg-panel__description">New requests start in Pending phase and require explicit reviewer approval before unblocking deploys.</p>
          </div>
        </div>
        <form class="rg-sections" novalidate @submit.prevent="createOverride">
          <div class="rg-form-grid">
            <label class="rg-field" for="rg-ovr-name">
              <span class="rg-field-label">Object name</span>
              <input id="rg-ovr-name" v-model="ovrName" class="k-input" placeholder="hotfix-payments-01" autocomplete="off" required />
            </label>
            <div class="rg-field">
              <span class="rg-field-label">Freeze window</span>
              <FormSelect
                v-model="selectedFreezeRef"
                :options="freezeOptions"
                :disabled="freezeOptions.length === 0"
                aria-label="Freeze window"
                placeholder="Select freeze window"
              />
              <span v-if="freezeOptions.length === 0" class="rg-field-hint">Create a FreezeWindow first on Release Gates.</span>
            </div>
            <label class="rg-field" for="rg-ovr-env">
              <span class="rg-field-label">Environment</span>
              <input id="rg-ovr-env" v-model="ovrEnv" class="k-input" placeholder="prod" autocomplete="off" required />
            </label>
            <label class="rg-field" for="rg-ovr-service">
              <span class="rg-field-label">Service (optional)</span>
              <input id="rg-ovr-service" v-model="ovrService" class="k-input" placeholder="Leave empty for all services" autocomplete="off" />
            </label>
            <label class="rg-field" for="rg-ovr-duration">
              <span class="rg-field-label">Duration (minutes, max {{ MAX_OVERRIDE_DURATION_MINUTES }})</span>
              <input id="rg-ovr-duration" v-model="ovrDuration" class="k-input" type="number" min="1" :max="MAX_OVERRIDE_DURATION_MINUTES" required />
            </label>
            <label class="rg-field" for="rg-ovr-requester">
              <span class="rg-field-label">Requester (optional)</span>
              <input id="rg-ovr-requester" v-model="ovrRequester" class="k-input" placeholder="oncall-eng" autocomplete="off" />
            </label>
            <label class="rg-field rg-field--full" for="rg-ovr-justification">
              <span class="rg-field-label">Justification</span>
              <textarea id="rg-ovr-justification" v-model="ovrJustification" class="k-input" rows="2" placeholder="Describe the urgency, blast radius, and rollback plan." required />
            </label>
          </div>
          <InlineNotification v-if="formError" tone="error" :message="formError" dismissible @dismiss="formError = ''" />
          <div class="rg-form-actions">
            <button class="k-btn k-btn--ghost" type="button" @click="showCreate = false">Cancel</button>
            <button class="k-btn k-btn--primary" type="submit" :disabled="creating || freezeOptions.length === 0">
              {{ creating ? 'Submitting…' : 'Create override request' }}
            </button>
          </div>
        </form>
      </section>

      <!-- Inline Decision Panel -->
      <section v-if="decision" class="rg-decision-drawer" aria-label="Override decision">
        <div class="rg-panel__header">
          <div>
            <h3 class="rg-panel__title">
              {{ decision.action === 'approve' ? 'Approve' : decision.action === 'deny' ? 'Deny' : 'Revoke' }}
              override "{{ decision.name }}"
            </h3>
            <p class="rg-panel__description">
              {{ decision.action === 'deny' ? 'Provide a reason for denying this request.' : 'Optional note recorded on the override audit status.' }}
            </p>
          </div>
        </div>
        <form class="rg-sections" @submit.prevent="submitDecision">
          <label class="rg-field" for="rg-decision-note">
            <span class="rg-field-label">{{ decision.action === 'deny' ? 'Decision note (required)' : 'Decision note (optional)' }}</span>
            <input id="rg-decision-note" v-model="decision.note" class="k-input" :placeholder="decision.action === 'deny' ? 'Reason for denial' : 'Approved for emergency patch'" />
          </label>
          <InlineNotification v-if="decisionError" tone="error" :message="decisionError" dismissible @dismiss="decisionError = ''" />
          <div class="rg-form-actions">
            <button class="k-btn k-btn--ghost" type="button" @click="decision = null">Cancel</button>
            <button
              class="k-btn"
              :class="decision.action === 'approve' ? 'k-btn--primary' : 'k-btn--danger'"
              type="submit"
              :disabled="busyName === decision.name"
            >
              {{ busyName === decision.name ? 'Saving…' : decision.action === 'approve' ? 'Confirm approve' : decision.action === 'deny' ? 'Confirm deny' : 'Confirm revoke' }}
            </button>
          </div>
        </form>
      </section>

      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <!-- Tabs -->
      <div class="rg-tabs" role="tablist" aria-label="Override status tabs">
        <button
          class="rg-tab"
          :class="{ 'rg-tab--active': activeTab === 'pending' }"
          type="button"
          role="tab"
          :aria-selected="activeTab === 'pending'"
          @click="activeTab = 'pending'"
        >
          Pending <span class="rg-tab__count">{{ pendingList.length }}</span>
        </button>
        <button
          class="rg-tab"
          :class="{ 'rg-tab--active': activeTab === 'active' }"
          type="button"
          role="tab"
          :aria-selected="activeTab === 'active'"
          @click="activeTab = 'active'"
        >
          Active <span class="rg-tab__count">{{ activeList.length }}</span>
        </button>
        <button
          class="rg-tab"
          :class="{ 'rg-tab--active': activeTab === 'history' }"
          type="button"
          role="tab"
          :aria-selected="activeTab === 'history'"
          @click="activeTab = 'history'"
        >
          History <span class="rg-tab__count">{{ historyList.length }}</span>
        </button>
      </div>

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="Deploy overrides"
        row-key="name"
        searchable
        search-placeholder="Search overrides…"
        :loaded="overridesSynced"
        :empty-text="activeTab === 'pending' ? 'No pending override requests.' : activeTab === 'active' ? 'No active approved overrides.' : 'No historical overrides yet.'"
        :row-aria-label="(row) => `Open override ${String(row.name)}`"
        @row-click="(row) => go(detail(row.name))"
      >
        <template #name="{ value }">
          <a class="k-btn k-btn--text k-table-resource-link" :href="href(detail(value))" @click.stop="go(detail(value), $event)">
            {{ value }}
          </a>
        </template>
        <template #phase="{ row }">
          <StatusBadge :status="String(row.phase)" :tone="phaseTone(String(row.phase))" />
        </template>
        <template #actions="{ row }">
          <div class="rg-row-actions" @click.stop>
            <template v-if="String(row.phase) === 'Pending'">
              <button
                class="k-btn k-btn--primary"
                type="button"
                :disabled="busyName === String(row.name)"
                @click="openDecision(String(row.name), 'approve')"
              >
                <Check :size="13" aria-hidden="true" /> Approve
              </button>
              <button
                class="k-btn k-btn--danger"
                type="button"
                :disabled="busyName === String(row.name)"
                @click="openDecision(String(row.name), 'deny')"
              >
                Deny
              </button>
            </template>
            <button
              v-else-if="String(row.phase) === 'Approved'"
              class="k-btn k-btn--danger"
              type="button"
              :disabled="busyName === String(row.name)"
              @click="openDecision(String(row.name), 'revoke')"
            >
              <ShieldOff :size="13" aria-hidden="true" /> Revoke
            </button>
          </div>
        </template>
      </ResourceTable>
    </div>
  </ResourcePage>
</template>
