<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  ArrowLeftRight,
  Download,
  RefreshCw,
  Trash2,
  UserMinus,
  UserPlus,
  Wrench,
} from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  assetTypeLabel,
  formatBpsPct,
  formatShortDate,
  formatUSD,
  licenseAlertLabel,
  parseDollarsToCents,
  stateLabel,
  stateTone,
  type AssetDetailResponse,
  type AssetState,
  type MaintenanceKind,
} from '../addon'
import { errorMessage, type AssetsAPI } from '../api'
import type { AssistantEvent, AssetsContext } from '../context'

const props = defineProps<{
  api: AssetsAPI
  ctx: AssetsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const detail = ref<AssetDetailResponse | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

// Checkout modal
const coOpen = ref(false)
const coBusy = ref(false)
const coError = ref<string | null>(null)
const coName = ref('')
const coEmail = ref('')
const coDept = ref('')
const coSeats = ref('1')
const coDue = ref('')
const coNote = ref('')

// Maintenance modal
const mntOpen = ref(false)
const mntBusy = ref(false)
const mntError = ref<string | null>(null)
const mntKind = ref<MaintenanceKind>('repair')
const mntSummary = ref('')
const mntCost = ref('')
const mntBy = ref('')
const mntNextDue = ref('')
const mntSetState = ref<AssetState | ''>('')

// Set State modal
const stateOpen = ref(false)
const stateBusy = ref(false)
const stateError = ref<string | null>(null)
const targetState = ref<AssetState>('in_stock')
const forceState = ref(false)
const stateNote = ref('')

async function load() {
  loading.value = true
  try {
    detail.value = await props.api.assetDetail(props.name)
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchAsset(props.name) }), load)

const summary = computed(() => detail.value?.summary)
const assignments = computed(() => detail.value?.assignments ?? [])
const maintenance = computed(() => detail.value?.maintenance ?? [])
const activeAssignments = computed(() => assignments.value.filter(a => a.status === 'active'))

const isCited = computed(() => props.cited?.resource === 'assets' && props.cited.name === props.name)

const mntKindOptions = [
  { value: 'repair', label: 'Repair' },
  { value: 'inspection', label: 'Inspection' },
  { value: 'firmware', label: 'Firmware Update' },
  { value: 'renewal', label: 'Renewal / True-up' },
  { value: 'incident', label: 'Incident' },
]

const mntStateOptions = [
  { value: '', label: 'Keep current state' },
  { value: 'maintenance', label: 'Move to Maintenance' },
  { value: 'in_stock', label: 'Return to In Stock' },
]

const stateOptions = [
  { value: 'in_stock', label: 'In Stock' },
  { value: 'assigned', label: 'Assigned' },
  { value: 'maintenance', label: 'Maintenance' },
  { value: 'retired', label: 'Retired' },
]

function openCheckout() {
  coError.value = null
  coName.value = ''
  coEmail.value = ''
  coDept.value = ''
  coSeats.value = '1'
  coDue.value = ''
  coNote.value = ''
  coOpen.value = true
}

async function submitCheckout() {
  coError.value = null
  if (!coName.value.trim()) {
    coError.value = 'Assignee name is required.'
    return
  }
  const seatCount = Math.max(1, Number.parseInt(coSeats.value, 10) || 1)
  coBusy.value = true
  try {
    await props.api.checkout(props.name, {
      assigneeName: coName.value.trim(),
      assigneeEmail: coEmail.value.trim() || undefined,
      department: coDept.value.trim() || undefined,
      seatCount,
      dueReturnAt: coDue.value.trim() || undefined,
      note: coNote.value.trim() || undefined,
    })
    coOpen.value = false
    toast('ok', `Checked out ${seatCount} seat(s) to ${coName.value.trim()}`)
    await load()
  } catch (e) {
    coError.value = errorMessage(e)
  } finally {
    coBusy.value = false
  }
}

async function handleCheckin(assignmentId: string, assigneeName: string) {
  const ok = await confirmDialog({
    title: 'Check in assignment',
    message: `Return the active assignment for ${assigneeName}?`,
    confirmLabel: 'Check In',
  })
  if (!ok) return
  try {
    await props.api.checkin(props.name, { assignmentId, note: 'Checked in via portal' })
    toast('ok', `Returned ${assigneeName}'s assignment`)
    await load()
  } catch (e) {
    toast('error', `Check-in failed: ${errorMessage(e)}`)
  }
}

function openMaintenance() {
  mntError.value = null
  mntKind.value = summary.value?.assetType === 'saas_license' ? 'renewal' : 'inspection'
  mntSummary.value = ''
  mntCost.value = ''
  mntBy.value = ''
  mntNextDue.value = ''
  mntSetState.value = ''
  mntOpen.value = true
}

async function submitMaintenance() {
  mntError.value = null
  if (!mntSummary.value.trim()) {
    mntError.value = 'Summary is required.'
    return
  }
  const costCents = parseDollarsToCents(mntCost.value)
  if (costCents < 0) {
    mntError.value = 'Cost must be a valid dollar amount.'
    return
  }
  mntBusy.value = true
  try {
    await props.api.logMaintenance(props.name, {
      kind: mntKind.value,
      summary: mntSummary.value.trim(),
      costCents,
      performedBy: mntBy.value.trim() || undefined,
      nextDueAt: mntNextDue.value.trim() || undefined,
      setState: mntSetState.value || undefined,
    })
    mntOpen.value = false
    toast('ok', 'Logged maintenance event')
    await load()
  } catch (e) {
    mntError.value = errorMessage(e)
  } finally {
    mntBusy.value = false
  }
}

function openSetState() {
  stateError.value = null
  targetState.value = summary.value?.state ?? 'in_stock'
  forceState.value = false
  stateNote.value = ''
  stateOpen.value = true
}

async function submitSetState() {
  stateError.value = null
  stateBusy.value = true
  try {
    await props.api.setState(props.name, {
      state: targetState.value,
      force: forceState.value,
      note: stateNote.value.trim() || undefined,
    })
    stateOpen.value = false
    toast('ok', `Asset state updated to ${stateLabel(targetState.value)}`)
    await load()
  } catch (e) {
    stateError.value = errorMessage(e)
  } finally {
    stateBusy.value = false
  }
}

async function handleExportCSV() {
  try {
    const csv = await props.api.assetCSV(props.name)
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${props.name}.csv`
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
  } catch (e) {
    toast('error', `Export failed: ${errorMessage(e)}`)
  }
}

async function handleDelete() {
  const ok = await confirmDialog({
    title: 'Delete asset',
    message: `Permanently delete ${summary.value?.displayName || props.name} and all assignment and maintenance rows?`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.removeAsset(props.name, detail.value?.asset.metadata.uid)
    toast('ok', `Deleted ${props.name}`)
    props.go('assets', undefined, { replace: true })
  } catch (e) {
    toast('error', `Delete failed: ${errorMessage(e)}`)
  }
}

const barTone = computed(() => {
  const alert = summary.value?.licenseAlert
  if (alert === 'oversubscribed') return 'is-danger'
  if (alert === 'near_full' || alert === 'underutilized') return 'is-warning'
  return 'is-success'
})
</script>

<template>
  <ResourcePage
    variant="default"
    :title="summary?.displayName || name"
    :subtitle="summary ? `${summary.assetTag} · ${assetTypeLabel(summary.assetType)} · ${summary.vendor || 'No vendor'}` : 'Loading asset...'"
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #back>
      <ResourceBackLink label="Back to Assets" :href="href('assets') || '#'" @click="go('assets', $event)" />
    </template>

    <template #actions>
      <div class="as-header-actions" v-if="summary">
        <button class="k-btn k-btn--primary" type="button" :disabled="summary.state === 'retired'" @click="openCheckout">
          <UserPlus :size="14" aria-hidden="true" /> Checkout
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="openMaintenance">
          <Wrench :size="14" aria-hidden="true" /> Log Event
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="openSetState">
          <ArrowLeftRight :size="14" aria-hidden="true" /> State
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="handleExportCSV">
          <Download :size="14" aria-hidden="true" /> CSV
        </button>
        <button class="k-btn k-btn--danger" type="button" @click="handleDelete">
          <Trash2 :size="14" aria-hidden="true" /> Delete
        </button>
      </div>
    </template>

    <div v-if="summary" class="as-sections">
      <InlineNotification
        v-if="isCited"
        tone="info"
        message="Opened from an assistant citation. Ledger counts and book value have been refreshed."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <section class="as-kpi-grid" aria-label="Asset summary metrics">
        <div class="as-kpi-card">
          <div class="as-kpi-label">Lifecycle State</div>
          <div class="as-kpi-value" style="font-size: 18px;">
            <span class="as-pill" :class="`as-pill--${stateTone(summary.state)}`" style="font-size: 13px; padding: 4px 10px;">
              {{ stateLabel(summary.state) }}
            </span>
          </div>
          <div class="as-kpi-sub">{{ summary.assignedTo || 'Unassigned' }}</div>
        </div>
        <div class="as-kpi-card">
          <div class="as-kpi-label">Book Value (Straight-Line)</div>
          <div class="as-kpi-value">{{ formatUSD(summary.bookValueCents) }}</div>
          <div class="as-kpi-sub">
            {{ summary.depreciationMonths > 0
              ? `-${formatUSD(summary.monthlyDepreciationCents)}/mo over ${summary.depreciationMonths} mo`
              : `Cost ${formatUSD(summary.purchasePriceCents)}` }}
          </div>
        </div>
        <div class="as-kpi-card" v-if="summary.monthlyCostCents > 0 || summary.assetType === 'saas_license'">
          <div class="as-kpi-label">SaaS Run-Rate</div>
          <div class="as-kpi-value">{{ formatUSD(summary.monthlyCostCents) }}<span style="font-size: 13px; color: var(--color-text-muted)">/mo</span></div>
          <div class="as-kpi-sub">{{ formatUSD(summary.annualRunRateCents) }} / year</div>
        </div>
        <div class="as-kpi-card">
          <div class="as-kpi-label">Seat Allocation</div>
          <div class="as-kpi-value">{{ summary.seatsUsed }} / {{ summary.totalSeats }}</div>
          <div class="as-bar-wrap" style="margin-top: 4px;">
            <div class="as-bar-track">
              <div class="as-bar-fill" :class="barTone" :style="{ width: `${Math.min(100, Math.round(summary.seatUtilizationBps / 100))}%` }" />
            </div>
            <span class="as-bar-label">{{ formatBpsPct(summary.seatUtilizationBps) }}</span>
          </div>
        </div>
        <div class="as-kpi-card">
          <div class="as-kpi-label">Warranty / Renewal</div>
          <div class="as-kpi-value" style="font-size: 17px;">
            <template v-if="summary.hasWarrantyDate">{{ formatShortDate(summary.warrantyExpiresAt) }}</template>
            <template v-else>Not set</template>
          </div>
          <div class="as-kpi-sub">
            <span
              v-if="summary.hasWarrantyDate"
              class="as-pill"
              :class="summary.warrantyExpired ? 'as-pill--danger' : summary.warrantyExpiringSoon ? 'as-pill--warning' : 'as-pill--success'"
            >
              {{ summary.warrantyExpired ? `Expired ${-summary.daysUntilWarranty}d ago` : summary.warrantyExpiringSoon ? `Due in ${summary.daysUntilWarranty}d` : `${summary.daysUntilWarranty}d remaining` }}
            </span>
            <span v-else>No expiration recorded</span>
          </div>
        </div>
      </section>

      <div class="as-detail-grid">
        <ResourceSectionCard title="Asset Metadata">
          <dl class="as-facts">
            <dt>Asset Tag</dt><dd class="as-mono">{{ summary.assetTag }}</dd>
            <dt>Category</dt><dd>{{ summary.categoryName || '—' }}</dd>
            <dt>Type</dt><dd>{{ assetTypeLabel(summary.assetType) }}</dd>
            <dt>Vendor</dt><dd>{{ summary.vendor || '—' }}</dd>
            <dt>Serial / Contract</dt><dd class="as-mono">{{ summary.serialNumber || '—' }}</dd>
            <dt>Location / Scope</dt><dd>{{ summary.location || '—' }}</dd>
            <dt>Purchase Date</dt><dd>{{ formatShortDate(summary.purchaseDate) }}</dd>
            <dt>Purchase Price</dt><dd>{{ formatUSD(summary.purchasePriceCents) }}</dd>
            <dt v-if="summary.licenseAlert">License Health</dt><dd v-if="summary.licenseAlert">{{ licenseAlertLabel(summary.licenseAlert) }}</dd>
            <dt>Notes</dt><dd>{{ summary.notes || '—' }}</dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Active Assignments" :description="`${activeAssignments.length} active checkout(s) holding ${summary.seatsUsed} of ${summary.totalSeats} seat(s).`">
          <div v-if="activeAssignments.length === 0" class="as-empty" style="padding: 20px;">
            <p class="as-empty-desc">No active checkouts. Click <strong>Checkout</strong> to assign this item or allocate seats.</p>
          </div>
          <div v-else class="as-table-wrap">
            <table class="k-table" aria-label="Active assignments">
              <colgroup>
                <col style="width: 42%;" />
                <col style="width: 14%;" />
                <col style="width: 22%;" />
                <col style="width: 96px;" />
              </colgroup>
              <thead>
                <tr>
                  <th>Assignee</th>
                  <th class="as-num">Seats</th>
                  <th>Since</th>
                  <th class="as-actions-col">Action</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="asg in activeAssignments" :key="asg.id">
                  <td>
                    <span class="as-cell-title">{{ asg.assigneeName }}</span>
                    <span class="as-cell-sub">{{ asg.assigneeEmail || asg.department || '—' }}</span>
                  </td>
                  <td class="as-num">{{ asg.seatCount }}</td>
                  <td class="as-nowrap">{{ formatShortDate(asg.checkedOutAt) }}</td>
                  <td class="as-actions-col">
                    <button class="k-btn k-btn--text as-nowrap" type="button" @click="handleCheckin(asg.id, asg.assigneeName)">
                      <UserMinus :size="13" aria-hidden="true" /> Return
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </ResourceSectionCard>
      </div>

      <ResourceSectionCard title="Assignment History" :description="`${assignments.length} total checkout/return record(s).`">
        <div v-if="assignments.length === 0" class="as-empty" style="padding: 20px;">
          <p class="as-empty-desc">No assignment history recorded yet.</p>
        </div>
        <div v-else class="as-table-wrap">
          <table class="k-table" aria-label="Assignment history">
            <colgroup>
              <col style="width: 28%;" />
              <col style="width: 14%;" />
              <col style="width: 10%;" />
              <col style="width: 12%;" />
              <col style="width: 16%;" />
              <col style="width: 20%;" />
            </colgroup>
            <thead>
              <tr>
                <th>Assignee</th>
                <th>Department</th>
                <th class="as-num">Seats</th>
                <th>Status</th>
                <th>Checked Out</th>
                <th>Returned / Note</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="asg in assignments" :key="asg.id">
                <td>
                  <span class="as-cell-title">{{ asg.assigneeName }}</span>
                  <span class="as-cell-sub">{{ asg.assigneeEmail || asg.recordedBy || '—' }}</span>
                </td>
                <td>{{ asg.department || '—' }}</td>
                <td class="as-num">{{ asg.seatCount }}</td>
                <td>
                  <span class="as-pill" :class="asg.status === 'active' ? 'as-pill--info' : 'as-pill--neutral'">
                    {{ asg.status }}
                  </span>
                </td>
                <td class="as-nowrap">{{ formatShortDate(asg.checkedOutAt) }}</td>
                <td>
                  <span class="as-cell-title" style="font-weight: 400;">{{ asg.returnedAt ? formatShortDate(asg.returnedAt) : 'Active' }}</span>
                  <span class="as-cell-sub">{{ asg.note || '—' }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard title="Maintenance & Renewal Log" :description="`${maintenance.length} recorded event(s).`">
        <template #actions>
          <button class="k-btn k-btn--ghost" type="button" @click="openMaintenance">
            <RefreshCw :size="13" aria-hidden="true" /> Log Event
          </button>
        </template>
        <div v-if="maintenance.length === 0" class="as-empty" style="padding: 20px;">
          <p class="as-empty-desc">No repairs, inspections, firmware updates, or renewals recorded yet.</p>
        </div>
        <div v-else class="as-table-wrap">
          <table class="k-table" aria-label="Maintenance and renewal history">
            <colgroup>
              <col style="width: 14%;" />
              <col style="width: 34%;" />
              <col style="width: 16%;" />
              <col style="width: 12%;" />
              <col style="width: 12%;" />
              <col style="width: 12%;" />
            </colgroup>
            <thead>
              <tr>
                <th>Kind</th>
                <th>Summary</th>
                <th>Performed By</th>
                <th>Date</th>
                <th>Next Due</th>
                <th class="as-num">Cost</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="ev in maintenance" :key="ev.id">
                <td><span class="as-pill as-pill--neutral">{{ ev.kind }}</span></td>
                <td>{{ ev.summary }}</td>
                <td>{{ ev.performedBy || '—' }}</td>
                <td class="as-nowrap">{{ formatShortDate(ev.performedAt) }}</td>
                <td class="as-nowrap">{{ formatShortDate(ev.nextDueAt) }}</td>
                <td class="as-num">{{ formatUSD(ev.costCents) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>
    </div>

    <!-- Checkout Modal -->
    <ModalDialog
      :open="coOpen"
      title="Checkout / Assign Seats"
      description="Protected by a Postgres advisory lock so seats cannot be oversubscribed."
      panel-class="as-app"
      :busy="coBusy"
      @close="coOpen = false"
    >
      <form class="as-form" @submit.prevent="submitCheckout">
        <InlineNotification v-if="coError" tone="error" :message="coError" />
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Assignee Name *</span>
            <input v-model="coName" class="k-input" placeholder="Maya Lin / Core Platform" required />
          </label>
          <label class="as-field">
            <span class="as-field-label">Email</span>
            <input v-model="coEmail" class="k-input" type="email" placeholder="maya.lin@acme.dev" />
          </label>
        </div>
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Department</span>
            <input v-model="coDept" class="k-input" placeholder="Platform Engineering" />
          </label>
          <label class="as-field">
            <span class="as-field-label">Seats to Allocate</span>
            <input v-model="coSeats" class="k-input" type="number" min="1" :max="summary?.totalSeats ?? 1000" />
          </label>
        </div>
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Due Return Date (optional)</span>
            <input v-model="coDue" class="k-input" type="date" />
          </label>
          <label class="as-field">
            <span class="as-field-label">Note</span>
            <input v-model="coNote" class="k-input" placeholder="Optional checkout context" />
          </label>
        </div>
        <div class="as-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="coBusy" @click="coOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="coBusy">{{ coBusy ? 'Assigning...' : 'Confirm Checkout' }}</button>
        </div>
      </form>
    </ModalDialog>

    <!-- Maintenance Modal -->
    <ModalDialog
      :open="mntOpen"
      title="Log Maintenance / Renewal Event"
      description="Record a repair, inspection, firmware update, renewal, or incident."
      panel-class="as-app"
      :busy="mntBusy"
      @close="mntOpen = false"
    >
      <form class="as-form" @submit.prevent="submitMaintenance">
        <InlineNotification v-if="mntError" tone="error" :message="mntError" />
        <div class="as-form-row">
          <div class="as-field">
            <span class="as-field-label">Event Kind *</span>
            <FormSelect v-model="mntKind" :options="mntKindOptions" aria-label="Event kind" />
          </div>
          <label class="as-field">
            <span class="as-field-label">Cost (USD)</span>
            <input v-model="mntCost" class="k-input" inputmode="decimal" placeholder="0.00" />
          </label>
        </div>
        <label class="as-field">
          <span class="as-field-label">Summary *</span>
          <input v-model="mntSummary" class="k-input" placeholder="Replaced battery / Q4 seat renewal" required />
        </label>
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Performed By</span>
            <input v-model="mntBy" class="k-input" placeholder="IT Ops / Procurement" />
          </label>
          <label class="as-field">
            <span class="as-field-label">Next Due Date (optional)</span>
            <input v-model="mntNextDue" class="k-input" type="date" />
          </label>
        </div>
        <div class="as-field">
          <span class="as-field-label">Lifecycle State Update</span>
          <FormSelect v-model="mntSetState" :options="mntStateOptions" aria-label="Update lifecycle state" />
        </div>
        <div class="as-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="mntBusy" @click="mntOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="mntBusy">{{ mntBusy ? 'Saving...' : 'Save Event' }}</button>
        </div>
      </form>
    </ModalDialog>

    <!-- Set State Modal -->
    <ModalDialog
      :open="stateOpen"
      title="Change Asset State"
      description="Transition lifecycle state. Retiring with active checkouts requires returning seats or enabling force."
      size="sm"
      panel-class="as-app"
      :busy="stateBusy"
      @close="stateOpen = false"
    >
      <form class="as-form" @submit.prevent="submitSetState">
        <InlineNotification v-if="stateError" tone="error" :message="stateError" />
        <div class="as-field">
          <span class="as-field-label">Target State</span>
          <FormSelect v-model="targetState" :options="stateOptions" aria-label="Target state" />
        </div>
        <label class="as-field">
          <span class="as-field-label">Note</span>
          <input v-model="stateNote" class="k-input" placeholder="Reason for transition" />
        </label>
        <label class="as-checkbox-row">
          <input v-model="forceState" type="checkbox" />
          <span>Force transition (auto-returns active seats when retiring)</span>
        </label>
        <div class="as-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="stateBusy" @click="stateOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="stateBusy">{{ stateBusy ? 'Updating...' : 'Update State' }}</button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
