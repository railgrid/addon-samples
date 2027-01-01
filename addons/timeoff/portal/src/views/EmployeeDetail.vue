<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Ban,
  CalendarPlus,
  Check,
  Scale,
  Trash2,
  X,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  addDaysISO,
  computeWorkingDays,
  formatDateRange,
  formatHours,
  formatShortDate,
  formatSignedHours,
  leaveTypeLabel,
  ledgerTone,
  pluralize,
  statusTone,
  type EmployeeDetailResponse,
  type LeaveRequest,
} from '../addon'
import { errorMessage, type TimeoffAPI } from '../api'
import type { AssistantEvent, TimeoffContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: TimeoffAPI
  ctx: TimeoffContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()

const detail = ref<EmployeeDetailResponse | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const busy = ref(false)

async function load() {
  loading.value = true
  try {
    detail.value = await props.api.employeeDetail(props.name)
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchEmployee(props.name) }), load)
watch(() => props.cited, () => {
  if (props.cited?.type === 'resource' && props.cited.name === props.name) {
    void load()
  }
})

const emp = computed(() => detail.value?.employee ?? null)
const policy = computed(() => detail.value?.policy ?? null)
const balance = computed(() => detail.value?.balance ?? {
  startingHours: 0,
  accruedHours: 0,
  adjustedHours: 0,
  usedHours: 0,
  pendingHours: 0,
  availableHours: 0,
  pendingRequestCount: 0,
  upcomingRequestCount: 0,
})
const requests = computed(() => detail.value?.requests ?? [])
const ledger = computed(() => detail.value?.ledger ?? [])

const overviewPath = routePath({ page: 'overview' })
const isCited = computed(() => props.cited?.type === 'resource' && props.cited.name === props.name)

// Request Leave modal
const reqOpen = ref(false)
const reqStart = ref('')
const reqEnd = ref('')
const reqHours = ref('')
const reqReason = ref('')
const reqError = ref('')

const estimatedWorkingDays = computed(() =>
  computeWorkingDays(reqStart.value, reqEnd.value, policy.value?.spec?.holidays ?? []),
)

function openRequestModal() {
  const today = new Date().toISOString().slice(0, 10)
  reqStart.value = addDaysISO(today, 1)
  reqEnd.value = addDaysISO(today, 2)
  reqHours.value = ''
  reqReason.value = ''
  reqError.value = ''
  reqOpen.value = true
}

async function submitRequest() {
  const parsedHours = reqHours.value.trim() ? Number.parseInt(reqHours.value.trim(), 10) : 0
  if (Number.isNaN(parsedHours) || parsedHours < 0) {
    reqError.value = 'Hours override must be a non-negative integer.'
    return
  }
  busy.value = true
  reqError.value = ''
  try {
    const out = await props.api.requestLeave(props.name, {
      startDate: reqStart.value,
      endDate: reqEnd.value,
      hours: parsedHours > 0 ? parsedHours : undefined,
      reason: reqReason.value.trim(),
    })
    toast(
      'ok',
      out.request.status === 'approved'
        ? `Auto-approved ${formatHours(out.request.hours)} leave request.`
        : `Submitted ${formatHours(out.request.hours)} leave request.`,
    )
    reqOpen.value = false
    await load()
  } catch (e) {
    reqError.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}

// Adjust Balance modal
const adjOpen = ref(false)
const adjKind = ref<'adjustment' | 'accrual' | 'carryover'>('adjustment')
const adjDelta = ref('8')
const adjNote = ref('')
const adjError = ref('')

const adjustKindOptions = [
  { value: 'adjustment', label: 'Adjustment' },
  { value: 'accrual', label: 'Accrual' },
  { value: 'carryover', label: 'Carryover' },
]

function openAdjustModal() {
  adjKind.value = 'adjustment'
  adjDelta.value = '8'
  adjNote.value = ''
  adjError.value = ''
  adjOpen.value = true
}

async function submitAdjust() {
  const delta = Number.parseInt(adjDelta.value, 10)
  if (Number.isNaN(delta) || delta === 0) {
    adjError.value = 'Delta hours must be a non-zero integer.'
    return
  }
  busy.value = true
  adjError.value = ''
  try {
    await props.api.adjustBalance(props.name, {
      kind: adjKind.value,
      deltaHours: delta,
      note: adjNote.value.trim(),
    })
    toast('ok', `Recorded ${formatSignedHours(delta)} ${adjKind.value} ledger entry.`)
    adjOpen.value = false
    await load()
  } catch (e) {
    adjError.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}

// Decide / Cancel actions
async function handleDecide(req: LeaveRequest, decision: 'approve' | 'deny') {
  const ok = await confirmDialog({
    title: decision === 'approve' ? 'Approve leave request?' : 'Deny leave request?',
    message: `${formatDateRange(req.startDate, req.endDate)} (${formatHours(req.hours)})`,
    confirmLabel: decision === 'approve' ? 'Approve' : 'Deny',
    danger: decision === 'deny',
  })
  if (!ok) return
  busy.value = true
  try {
    await props.api.decideLeave(props.name, { requestId: req.id, decision })
    toast('ok', decision === 'approve' ? 'Leave request approved.' : 'Leave request denied.')
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busy.value = false
  }
}

async function handleCancel(req: LeaveRequest) {
  const msg = req.status === 'approved'
    ? `Cancelling ${formatDateRange(req.startDate, req.endDate)} will record a +${req.hours}h refund in the immutable ledger.`
    : `Cancel pending request for ${formatDateRange(req.startDate, req.endDate)}?`
  const ok = await confirmDialog({
    title: 'Cancel leave request?',
    message: msg,
    confirmLabel: 'Cancel request',
    danger: true,
  })
  if (!ok) return
  busy.value = true
  try {
    await props.api.cancelLeave(props.name, { requestId: req.id, note: 'Cancelled from employee view' })
    toast('ok', req.status === 'approved' ? `Cancelled and refunded ${formatHours(req.hours)}.` : 'Request cancelled.')
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busy.value = false
  }
}

async function handleDeleteEmployee() {
  const ok = await confirmDialog({
    title: 'Delete employee balance?',
    message: `Remove ${emp.value?.spec?.employeeName ?? props.name} and clean up all associated leave requests and ledger rows?`,
    confirmLabel: 'Delete employee',
    danger: true,
  })
  if (!ok) return
  busy.value = true
  try {
    await props.api.deleteEmployee(props.name, emp.value?.metadata.uid)
    toast('ok', 'Employee balance deleted.')
    props.go(overviewPath, undefined, { replace: true })
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <ResourcePage
    variant="default"
    :title="emp?.spec?.employeeName || props.name"
    :subtitle="emp?.spec ? `${emp.spec.department} · ${emp.spec.employeeEmail}` : 'Employee leave balance and audit ledger'"
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #back>
      <ResourceBackLink :href="href(overviewPath) ?? '#'" @back="go(overviewPath, $event)" />
    </template>

    <template #actions>
      <div class="to-toolbar-actions">
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="openAdjustModal">
          <Scale :size="14" aria-hidden="true" />
          <span class="to-btn-label">Adjust balance</span>
        </button>
        <button class="k-btn k-btn--primary" type="button" :disabled="busy" @click="openRequestModal">
          <CalendarPlus :size="14" aria-hidden="true" />
          <span class="to-btn-label">Request leave</span>
        </button>
        <button class="k-btn k-btn--danger" type="button" :disabled="busy" @click="handleDeleteEmployee">
          <Trash2 :size="14" aria-hidden="true" />
          <span class="to-btn-label">Delete</span>
        </button>
      </div>
    </template>

    <div class="to-sections">
      <InlineNotification
        v-if="isCited"
        tone="info"
        message="Opened from an assistant reference. Showing the latest balance and ledger."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <!-- Balance Breakdown KPIs -->
      <div class="to-kpi-grid" aria-label="Employee balance breakdown">
        <div class="to-kpi-card">
          <span class="to-kpi-label">Available</span>
          <span class="to-kpi-value" :class="{ 'to-avail-neg': balance.availableHours < 0, 'to-avail-low': balance.availableHours >= 0 && balance.availableHours <= 16 }">
            {{ formatHours(balance.availableHours) }}
          </span>
          <span class="to-kpi-sub">Starting + accrued + adj − used − pending</span>
        </div>
        <div class="to-kpi-card">
          <span class="to-kpi-label">Starting</span>
          <span class="to-kpi-value">{{ formatHours(balance.startingHours) }}</span>
          <span class="to-kpi-sub">Opening balance</span>
        </div>
        <div class="to-kpi-card">
          <span class="to-kpi-label">Accrued</span>
          <span class="to-kpi-value">{{ formatHours(balance.accruedHours) }}</span>
          <span class="to-kpi-sub">Spec accrual</span>
        </div>
        <div class="to-kpi-card">
          <span class="to-kpi-label">Adjusted</span>
          <span class="to-kpi-value" :class="{ 'to-delta-pos': balance.adjustedHours > 0, 'to-delta-neg': balance.adjustedHours < 0 }">
            {{ formatSignedHours(balance.adjustedHours) }}
          </span>
          <span class="to-kpi-sub">Ledger adjustments</span>
        </div>
        <div class="to-kpi-card">
          <span class="to-kpi-label">Used</span>
          <span class="to-kpi-value">{{ formatHours(balance.usedHours) }}</span>
          <span class="to-kpi-sub">{{ pluralize(balance.upcomingRequestCount, 'upcoming request') }}</span>
        </div>
        <div class="to-kpi-card">
          <span class="to-kpi-label">Pending</span>
          <span class="to-kpi-value">{{ formatHours(balance.pendingHours) }}</span>
          <span class="to-kpi-sub">{{ pluralize(balance.pendingRequestCount, 'pending request') }}</span>
        </div>
      </div>

      <!-- Policy Details -->
      <ResourceSectionCard v-if="policy?.spec" title="Governing policy" :description="policy.spec.displayName">
        <dl class="to-facts">
          <dt>Leave type</dt>
          <dd><span class="to-pill to-pill--accent">{{ leaveTypeLabel(policy.spec.leaveType) }}</span></dd>
          <dt>Annual accrual</dt>
          <dd>{{ formatHours(policy.spec.annualAccrualHours) }}</dd>
          <dt>Carryover cap</dt>
          <dd>{{ formatHours(policy.spec.carryoverCapHours ?? 0) }}</dd>
          <dt>Max negative balance</dt>
          <dd>{{ policy.spec.maxNegativeHours ? `-${policy.spec.maxNegativeHours}h` : '0h (no overdraft)' }}</dd>
          <dt>Approval workflow</dt>
          <dd>{{ policy.spec.requiresApproval ? 'Manager approval required' : 'Auto-approved on submit' }}</dd>
          <dt>Minimum notice</dt>
          <dd>{{ pluralize(policy.spec.minNoticeDays ?? 0, 'day') }}</dd>
          <dt>Excluded holidays</dt>
          <dd>
            <div v-if="policy.spec.holidays?.length" class="to-holiday-chips">
              <span v-for="h in policy.spec.holidays" :key="h" class="to-pill">{{ formatShortDate(h) }}</span>
            </div>
            <span v-else>None configured</span>
          </dd>
        </dl>
      </ResourceSectionCard>

      <!-- Requests Table -->
      <ResourceSectionCard title="Leave requests" :description="requests.length ? pluralize(requests.length, 'request') : 'No leave requests submitted yet.'">
        <div class="to-table-wrap">
          <table class="k-table" aria-label="Employee leave requests">
            <colgroup>
              <col />
              <col style="width: 190px" />
              <col style="width: 78px" />
              <col style="width: 108px" />
              <col style="width: 220px" />
            </colgroup>
            <thead>
              <tr>
                <th>Reason & reviewer</th>
                <th>Dates</th>
                <th class="to-num">Hours</th>
                <th>Status</th>
                <th class="to-num">Actions</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="requests.length === 0">
                <td colspan="5" class="to-empty">No leave requests recorded for this employee.</td>
              </tr>
              <tr v-for="req in requests" :key="req.id">
                <td>
                  <div class="to-cell-primary">
                    <span class="to-cell-title">{{ req.reason || `${leaveTypeLabel(req.leaveType)} request` }}</span>
                    <span class="to-cell-sub">
                      <template v-if="req.decisionNote">{{ req.decisionNote }} · </template>
                      <template v-if="req.decidedBy">{{ req.decidedBy }}</template>
                      <template v-else>Submitted {{ formatShortDate(req.createdAt) }}</template>
                    </span>
                  </div>
                </td>
                <td><span class="to-cell-sub" style="color: var(--color-text-primary)">{{ formatDateRange(req.startDate, req.endDate) }}</span></td>
                <td class="to-num">{{ formatHours(req.hours) }}</td>
                <td><StatusBadge :status="req.status" :tone="statusTone(req.status)" /></td>
                <td>
                  <div class="to-row-actions">
                    <template v-if="req.status === 'pending'">
                      <button class="k-btn k-btn--primary" type="button" :disabled="busy" @click="handleDecide(req, 'approve')">
                        <Check :size="13" aria-hidden="true" /> Approve
                      </button>
                      <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="handleDecide(req, 'deny')">
                        <X :size="13" aria-hidden="true" /> Deny
                      </button>
                    </template>
                    <button
                      v-else-if="req.status === 'approved'"
                      class="k-btn k-btn--ghost"
                      type="button"
                      :disabled="busy"
                      @click="handleCancel(req)"
                    >
                      <Ban :size="13" aria-hidden="true" /> Cancel
                    </button>
                    <span v-else class="to-cell-sub">—</span>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>

      <!-- Immutable Ledger Feed -->
      <ResourceSectionCard title="Immutable balance ledger" description="Append-only audit trail of accruals, usage deductions, refunds, carryover, and manual adjustments.">
        <div class="to-table-wrap">
          <table class="k-table" aria-label="Immutable balance ledger">
            <colgroup>
              <col style="width: 120px" />
              <col style="width: 90px" />
              <col />
              <col style="width: 170px" />
              <col style="width: 120px" />
            </colgroup>
            <thead>
              <tr>
                <th>Kind</th>
                <th class="to-num">Delta</th>
                <th>Note</th>
                <th>Recorded by</th>
                <th class="to-num">Date</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="ledger.length === 0">
                <td colspan="5" class="to-empty">No ledger entries recorded yet.</td>
              </tr>
              <tr v-for="entry in ledger" :key="entry.id">
                <td><StatusBadge :status="entry.kind" :tone="ledgerTone(entry.kind)" /></td>
                <td class="to-num" :class="entry.deltaHours > 0 ? 'to-delta-pos' : 'to-delta-neg'">
                  {{ formatSignedHours(entry.deltaHours) }}
                </td>
                <td>
                  <div class="to-cell-primary">
                    <span class="to-cell-title" style="font-weight: 400">{{ entry.note || '—' }}</span>
                    <span v-if="entry.requestId" class="to-cell-sub">Request {{ entry.requestId }}</span>
                  </div>
                </td>
                <td><span class="to-cell-sub">{{ entry.recordedBy || '—' }}</span></td>
                <td class="to-num"><span class="to-cell-sub">{{ formatShortDate(entry.createdAt) }}</span></td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>
    </div>

    <!-- Request Leave Modal -->
    <ModalDialog
      :open="reqOpen"
      title="Request leave"
      :description="`For ${emp?.spec?.employeeName ?? props.name} (${formatHours(balance.availableHours)} available)`"
      size="md"
      :busy="busy"
      @close="reqOpen = false"
    >
      <form class="to-form-grid" @submit.prevent="submitRequest">
        <p v-if="reqError" class="to-field-error">{{ reqError }}</p>
        <div class="to-field-row">
          <div class="to-field">
            <label class="to-field-label" for="ed-req-start">Start date</label>
            <input id="ed-req-start" v-model="reqStart" class="k-input" type="date" required />
          </div>
          <div class="to-field">
            <label class="to-field-label" for="ed-req-end">End date</label>
            <input id="ed-req-end" v-model="reqEnd" class="k-input" type="date" required />
          </div>
        </div>
        <div class="to-field">
          <label class="to-field-label" for="ed-req-hours">Hours override (optional, half-days)</label>
          <input id="ed-req-hours" v-model="reqHours" class="k-input" type="number" min="0" step="1" :placeholder="`Auto (${estimatedWorkingDays * 8}h)`" />
          <span class="to-field-hint">{{ pluralize(estimatedWorkingDays, 'working day') }} ({{ estimatedWorkingDays * 8 }}h default)</span>
        </div>
        <div class="to-field">
          <label class="to-field-label" for="ed-req-reason">Reason (optional)</label>
          <input id="ed-req-reason" v-model="reqReason" class="k-input" placeholder="e.g. Personal day" autocomplete="off" />
        </div>
        <div class="to-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="reqOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="busy">Submit request</button>
        </div>
      </form>
    </ModalDialog>

    <!-- Adjust Balance Modal -->
    <ModalDialog
      :open="adjOpen"
      title="Adjust balance"
      description="Appends an immutable row to the employee's leave ledger."
      size="sm"
      :busy="busy"
      @close="adjOpen = false"
    >
      <form class="to-form-grid" @submit.prevent="submitAdjust">
        <p v-if="adjError" class="to-field-error">{{ adjError }}</p>
        <div class="to-field">
          <label class="to-field-label" for="ed-adj-kind">Entry kind</label>
          <FormSelect id="ed-adj-kind" v-model="adjKind" :options="adjustKindOptions" />
        </div>
        <div class="to-field">
          <label class="to-field-label" for="ed-adj-delta">Delta hours (signed integer)</label>
          <input id="ed-adj-delta" v-model="adjDelta" class="k-input" type="number" step="1" required />
        </div>
        <div class="to-field">
          <label class="to-field-label" for="ed-adj-note">Audit note</label>
          <input id="ed-adj-note" v-model="adjNote" class="k-input" placeholder="e.g. FY26 carryover bonus" autocomplete="off" />
        </div>
        <div class="to-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="adjOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="busy">Record adjustment</button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
