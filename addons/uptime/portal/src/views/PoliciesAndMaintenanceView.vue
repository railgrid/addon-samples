<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Plus, Trash2 } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  NAME_PATTERN,
  newAlertPolicy,
  newMaintenanceWindow,
  parseTags,
  type AlertPolicy,
  type AlertSeverity,
  type MaintenanceStatus,
  type MaintenanceWindow,
} from '../addon'
import { errorMessage, type UptimeAPI } from '../api'
import type { UptimeContext } from '../context'

const props = defineProps<{
  api: UptimeAPI
  ctx: UptimeContext
}>()

const policies = ref<AlertPolicy[]>([])
const windows = ref<MaintenanceWindow[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const busyKey = ref<string | null>(null)

// AlertPolicy modal
const policyOpen = ref(false)
const policyBusy = ref(false)
const policyError = ref<string | null>(null)
const pName = ref('')
const pDisplayName = ref('')
const pSeverity = ref<AlertSeverity>('critical')
const pFailure = ref('2')
const pRecovery = ref('1')
const pLatency = ref('250')
const pNote = ref('')

// MaintenanceWindow modal
const mwOpen = ref(false)
const mwBusy = ref(false)
const mwError = ref<string | null>(null)
const mName = ref('')
const mDisplayName = ref('')
const mDescription = ref('')
const mRefs = ref('')
const mHours = ref('2')

const severityOptions = [
  { value: 'critical', label: 'Critical' },
  { value: 'warning', label: 'Warning' },
]

async function load() {
  loading.value = true
  try {
    const [pols, mws] = await Promise.all([props.api.listPolicies(), props.api.listWindows()])
    policies.value = pols
    windows.value = mws
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.watchPolicies(), props.api.watchWindows()] }),
  load,
)

const policyRows = computed(() => policies.value.map(p => ({ ...p, rowKey: p.metadata.name }) as Record<string, unknown>))
const windowRows = computed(() => windows.value.map(w => ({ ...w, rowKey: w.metadata.name }) as Record<string, unknown>))
function asPolicy(row: Record<string, unknown>): AlertPolicy {
  return row as unknown as AlertPolicy
}
function asWindow(row: Record<string, unknown>): MaintenanceWindow {
  return row as unknown as MaintenanceWindow
}

const policyCols = [
  { key: 'displayName', label: 'Policy', primary: true },
  { key: 'severity', label: 'Severity' },
  { key: 'thresholds', label: 'Thresholds' },
  { key: 'counts', label: 'Monitors / Firing' },
  { key: 'actions', label: '' },
]

const windowCols = [
  { key: 'displayName', label: 'Window', primary: true },
  { key: 'status', label: 'Status' },
  { key: 'startsAt', label: 'Starts' },
  { key: 'endsAt', label: 'Ends' },
  { key: 'monitorRefs', label: 'Scope' },
  { key: 'actions', label: '' },
]

function windowTone(st?: string): 'success' | 'warning' | 'danger' | 'muted' {
  switch (st) {
    case 'active':
      return 'warning'
    case 'scheduled':
      return 'muted'
    case 'completed':
      return 'success'
    case 'cancelled':
      return 'danger'
    default:
      return 'muted'
  }
}

async function submitPolicy() {
  if (!NAME_PATTERN.test(pName.value.trim())) {
    policyError.value = 'Name must be a valid DNS label.'
    return
  }
  if (!pDisplayName.value.trim()) {
    policyError.value = 'Display name is required.'
    return
  }
  policyBusy.value = true
  policyError.value = null
  try {
    await props.api.createPolicy(
      newAlertPolicy({
        name: pName.value,
        displayName: pDisplayName.value,
        severity: pSeverity.value,
        failureThreshold: Math.max(1, Number(pFailure.value) || 2),
        recoveryThreshold: Math.max(1, Number(pRecovery.value) || 1),
        latencyBudgetMs: Math.max(0, Number(pLatency.value) || 0),
        escalationNote: pNote.value,
      }),
    )
    policyOpen.value = false
    toast('ok', `Created policy ${pName.value.trim()}.`)
    await load()
  } catch (e) {
    policyError.value = errorMessage(e)
  } finally {
    policyBusy.value = false
  }
}

async function removePolicy(p: AlertPolicy) {
  const ok = await confirmDialog({
    title: `Delete policy ${p.metadata.name}?`,
    message: 'Monitors referencing this policy will revert to default thresholds.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  busyKey.value = `p:${p.metadata.name}`
  try {
    await props.api.deletePolicy(p.metadata.name, p.metadata.uid)
    toast('ok', `Deleted policy ${p.metadata.name}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busyKey.value = null
  }
}

async function submitWindow() {
  if (!NAME_PATTERN.test(mName.value.trim())) {
    mwError.value = 'Name must be a valid DNS label.'
    return
  }
  if (!mDisplayName.value.trim()) {
    mwError.value = 'Display name is required.'
    return
  }
  mwBusy.value = true
  mwError.value = null
  try {
    const start = new Date()
    const hours = Math.max(1, Number(mHours.value) || 2)
    const end = new Date(start.getTime() + hours * 3600 * 1000)
    await props.api.createWindow(
      newMaintenanceWindow({
        name: mName.value,
        displayName: mDisplayName.value,
        description: mDescription.value,
        monitorRefs: parseTags(mRefs.value),
        startsAt: start.toISOString().replace(/\.\d{3}Z$/, 'Z'),
        endsAt: end.toISOString().replace(/\.\d{3}Z$/, 'Z'),
        status: 'scheduled',
      }),
    )
    mwOpen.value = false
    toast('ok', `Scheduled maintenance window ${mName.value.trim()}.`)
    await load()
  } catch (e) {
    mwError.value = errorMessage(e)
  } finally {
    mwBusy.value = false
  }
}

async function transition(mw: MaintenanceWindow, next: MaintenanceStatus) {
  busyKey.value = `mw:${mw.metadata.name}`
  try {
    await props.api.transitionWindow(mw.metadata.name, next)
    toast('ok', `Transitioned ${mw.metadata.name} to ${next}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busyKey.value = null
  }
}

async function removeWindow(mw: MaintenanceWindow) {
  const ok = await confirmDialog({
    title: `Delete window ${mw.metadata.name}?`,
    message: 'This deletes the MaintenanceWindow object from the workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  busyKey.value = `mw:${mw.metadata.name}`
  try {
    await props.api.deleteWindow(mw.metadata.name, mw.metadata.uid)
    toast('ok', `Deleted window ${mw.metadata.name}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busyKey.value = null
  }
}
</script>

<template>
  <ResourcePage
    title="Policies & Maintenance"
    subtitle="Alert thresholds, latency budgets, and planned maintenance windows suppressing alerts."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <div class="up-sections">
      <ResourceSectionCard title="Alert Policies" description="Failure/recovery thresholds and latency budgets attached to monitors.">
        <template #actions>
          <button class="k-btn k-btn--primary" type="button" @click="policyOpen = true">
            <Plus :size="14" aria-hidden="true" /> New Policy
          </button>
        </template>
        <ResourceTable
          :columns="policyCols"
          :rows="policyRows"
          variant="simple"
          row-key="rowKey"
          aria-label="Alert policies"
          :loaded="loaded"
          :loading="loading"
          empty-text="No alert policies configured."
        >
          <template #displayName="{ row }">
            <strong>{{ asPolicy(row).spec?.displayName || asPolicy(row).metadata.name }}</strong>
            <span class="up-sub">{{ asPolicy(row).spec?.escalationNote || asPolicy(row).metadata.name }}</span>
          </template>
          <template #severity="{ row }">
            <StatusBadge :status="asPolicy(row).spec?.severity || 'warning'" :tone="asPolicy(row).spec?.severity === 'critical' ? 'danger' : 'warning'" />
          </template>
          <template #thresholds="{ row }">
            <span class="up-mono">
              fail {{ asPolicy(row).spec?.failureThreshold ?? 2 }} · rec {{ asPolicy(row).spec?.recoveryThreshold ?? 1 }} · p95 {{ asPolicy(row).spec?.latencyBudgetMs ? `${asPolicy(row).spec?.latencyBudgetMs}ms` : 'off' }}
            </span>
          </template>
          <template #counts="{ row }">
            <span class="up-mono">{{ asPolicy(row).status?.monitorCount ?? 0 }} / {{ asPolicy(row).status?.firingCount ?? 0 }} firing</span>
          </template>
          <template #actions="{ row }">
            <div class="up-row-actions">
              <button
                class="k-btn k-btn--danger"
                type="button"
                :disabled="busyKey === `p:${asPolicy(row).metadata.name}`"
                @click="removePolicy(asPolicy(row))"
              >
                <Trash2 :size="13" aria-hidden="true" /> Delete
              </button>
            </div>
          </template>
        </ResourceTable>
      </ResourceSectionCard>

      <ResourceSectionCard title="Maintenance Windows" description="Suppresses alert firing while active for targeted monitors (or all monitors if empty).">
        <template #actions>
          <button class="k-btn k-btn--primary" type="button" @click="mwOpen = true">
            <Plus :size="14" aria-hidden="true" /> Schedule Window
          </button>
        </template>
        <ResourceTable
          :columns="windowCols"
          :rows="windowRows"
          variant="simple"
          row-key="rowKey"
          aria-label="Maintenance windows"
          :loaded="loaded"
          :loading="loading"
          empty-text="No maintenance windows scheduled."
        >
          <template #displayName="{ row }">
            <strong>{{ asWindow(row).spec?.displayName || asWindow(row).metadata.name }}</strong>
            <span class="up-sub">{{ asWindow(row).spec?.description || asWindow(row).metadata.name }}</span>
          </template>
          <template #status="{ row }">
            <StatusBadge :status="asWindow(row).spec?.status || 'scheduled'" :tone="windowTone(asWindow(row).spec?.status)" />
          </template>
          <template #startsAt="{ row }">
            <ResourceTimestamp v-if="asWindow(row).spec?.startsAt" :value="asWindow(row).spec!.startsAt" label="Starts" />
          </template>
          <template #endsAt="{ row }">
            <ResourceTimestamp v-if="asWindow(row).spec?.endsAt" :value="asWindow(row).spec!.endsAt" label="Ends" />
          </template>
          <template #monitorRefs="{ row }">
            <span v-if="asWindow(row).spec?.monitorRefs?.length">{{ asWindow(row).spec!.monitorRefs!.join(', ') }}</span>
            <span v-else class="up-sub">All monitors</span>
          </template>
          <template #actions="{ row }">
            <div class="up-row-actions">
              <button
                v-if="asWindow(row).spec?.status === 'scheduled'"
                class="k-btn k-btn--ghost"
                type="button"
                :disabled="busyKey === `mw:${asWindow(row).metadata.name}`"
                @click="transition(asWindow(row), 'active')"
              >
                Activate
              </button>
              <button
                v-if="asWindow(row).spec?.status === 'active'"
                class="k-btn k-btn--ghost"
                type="button"
                :disabled="busyKey === `mw:${asWindow(row).metadata.name}`"
                @click="transition(asWindow(row), 'completed')"
              >
                Complete
              </button>
              <button
                v-if="asWindow(row).spec?.status === 'scheduled' || asWindow(row).spec?.status === 'active'"
                class="k-btn k-btn--ghost"
                type="button"
                :disabled="busyKey === `mw:${asWindow(row).metadata.name}`"
                @click="transition(asWindow(row), 'cancelled')"
              >
                Cancel
              </button>
              <button
                class="k-btn k-btn--danger"
                type="button"
                :aria-label="`Delete window ${asWindow(row).metadata.name}`"
                title="Delete window"
                :disabled="busyKey === `mw:${asWindow(row).metadata.name}`"
                @click="removeWindow(asWindow(row))"
              >
                <Trash2 :size="13" aria-hidden="true" />
              </button>
            </div>
          </template>
        </ResourceTable>
      </ResourceSectionCard>
    </div>

    <ModalDialog :open="policyOpen" title="New Alert Policy" size="sm" panel-class="up-modal-panel" @close="policyOpen = false">
      <form @submit.prevent="submitPolicy">
        <div class="up-form-grid">
          <label class="up-field">
            <span class="up-field-label">Resource Name</span>
            <input v-model="pName" class="k-input" type="text" placeholder="tier1-critical" required />
          </label>
          <label class="up-field">
            <span class="up-field-label">Display Name</span>
            <input v-model="pDisplayName" class="k-input" type="text" placeholder="Tier-1 Critical" required />
          </label>
          <div class="up-field">
            <span class="up-field-label">Severity</span>
            <FormSelect v-model="pSeverity" :options="severityOptions" aria-label="Severity" />
          </div>
          <label class="up-field">
            <span class="up-field-label">Latency Budget (ms)</span>
            <input v-model="pLatency" class="k-input" type="number" min="0" />
          </label>
          <label class="up-field">
            <span class="up-field-label">Failure Threshold</span>
            <input v-model="pFailure" class="k-input" type="number" min="1" max="20" />
          </label>
          <label class="up-field">
            <span class="up-field-label">Recovery Threshold</span>
            <input v-model="pRecovery" class="k-input" type="number" min="1" max="20" />
          </label>
          <label class="up-field up-form-full">
            <span class="up-field-label">Escalation Note</span>
            <input v-model="pNote" class="k-input" type="text" placeholder="Runbook or team escalation note" />
          </label>
        </div>
        <p v-if="policyError" class="up-field-error" style="margin-top: 10px;">{{ policyError }}</p>
        <div class="up-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="policyBusy" @click="policyOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="policyBusy">Create Policy</button>
        </div>
      </form>
    </ModalDialog>

    <ModalDialog :open="mwOpen" title="Schedule Maintenance Window" size="sm" panel-class="up-modal-panel" @close="mwOpen = false">
      <form @submit.prevent="submitWindow">
        <div class="up-form-grid">
          <label class="up-field">
            <span class="up-field-label">Resource Name</span>
            <input v-model="mName" class="k-input" type="text" placeholder="db-upgrade-window" required />
          </label>
          <label class="up-field">
            <span class="up-field-label">Display Name</span>
            <input v-model="mDisplayName" class="k-input" type="text" placeholder="Database Upgrade" required />
          </label>
          <label class="up-field up-form-full">
            <span class="up-field-label">Monitor Names (comma-separated, blank = all)</span>
            <input v-model="mRefs" class="k-input" type="text" placeholder="analytics-replica-tcp" />
          </label>
          <label class="up-field">
            <span class="up-field-label">Duration (hours from now)</span>
            <input v-model="mHours" class="k-input" type="number" min="1" max="168" />
          </label>
          <label class="up-field up-form-full">
            <span class="up-field-label">Description</span>
            <input v-model="mDescription" class="k-input" type="text" placeholder="Planned maintenance notes" />
          </label>
        </div>
        <p v-if="mwError" class="up-field-error" style="margin-top: 10px;">{{ mwError }}</p>
        <div class="up-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="mwBusy" @click="mwOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="mwBusy">Schedule</button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
