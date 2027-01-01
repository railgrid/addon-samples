<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { toast } from '@portal/portalkit/toast'
import {
  CalendarDays,
  CalendarPlus,
  Check,
  Clock,
  Download,
  MessageSquare,
  Plane,
  Plus,
  ShieldCheck,
  Sparkles,
  UserPlus,
  Users,
  X,
} from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  NAME_PATTERN,
  addDaysISO,
  computeWorkingDays,
  formatDateRange,
  formatHours,
  formatShortDate,
  leaveTypeLabel,
  newEmployeeBalance,
  newLeavePolicy,
  parseHolidays,
  pluralize,
  slugifyName,
  statusTone,
  type LeaveRequest,
  type LeaveType,
  type OverviewResponse,
} from '../addon'
import { errorMessage, type TimeoffAPI } from '../api'
import { canAskAssistant, type TimeoffContext } from '../context'
import { routePath } from '../routes'
import { seedDemoWorkspace } from '../seed'

const props = defineProps<{
  api: TimeoffAPI
  ctx: TimeoffContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const data = ref<OverviewResponse | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const busy = ref(false)
const seeding = ref(false)
const exporting = ref(false)

async function load() {
  loading.value = true
  try {
    data.value = await props.api.overview()
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }), load)

const employees = computed(() => data.value?.employees ?? [])
const policies = computed(() => data.value?.policies ?? [])
const pendingQueue = computed(() => data.value?.pendingQueue ?? [])
const upcomingOOO = computed(() => data.value?.upcomingOOO ?? [])
const kpis = computed(() => data.value?.kpis ?? {
  employeesTracked: 0,
  pendingApprovals: 0,
  currentlyOOOToday: 0,
  totalAvailableHours: 0,
  approvedHoursYTD: 0,
  activePolicies: 0,
})

const showAsk = computed(() => canAskAssistant(props.ctx))
function askAssistant() {
  props.ctx.askAssistant?.('Summarize pending leave approvals, who is currently out of office, and any low leave balances in this workspace.')
}

async function runSeed() {
  seeding.value = true
  try {
    await seedDemoWorkspace(props.api)
    toast('ok', 'Seeded demo leave policies, employees, and overlapping requests.')
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    seeding.value = false
  }
}

async function downloadExport() {
  exporting.value = true
  try {
    const csv = await props.api.exportCSV('all')
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `timeoff-export-${data.value?.today ?? 'report'}.csv`
    document.body.appendChild(link)
    link.click()
    link.remove()
    URL.revokeObjectURL(url)
    toast('ok', 'Exported RFC-4180 CSV report.')
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    exporting.value = false
  }
}

const employeePath = (name: string) => routePath({ page: 'employee', name })
const calendarPath = routePath({ page: 'calendar' })

// --- Quick Decide modal ---
const decideOpen = ref(false)
const decideTarget = ref<LeaveRequest | null>(null)
const decideAction = ref<'approve' | 'deny'>('approve')
const decideNote = ref('')
const decideError = ref('')

function openDecide(req: LeaveRequest, action: 'approve' | 'deny') {
  decideTarget.value = req
  decideAction.value = action
  decideNote.value = ''
  decideError.value = ''
  decideOpen.value = true
}

async function submitDecide() {
  const req = decideTarget.value
  if (!req || !req.objectName) {
    decideError.value = 'Employee object name is missing for this request.'
    return
  }
  busy.value = true
  decideError.value = ''
  try {
    await props.api.decideLeave(req.objectName, {
      requestId: req.id,
      decision: decideAction.value,
      decisionNote: decideNote.value.trim(),
    })
    toast('ok', decideAction.value === 'approve' ? `Approved ${req.employeeName}'s leave request.` : `Denied ${req.employeeName}'s leave request.`)
    decideOpen.value = false
    await load()
  } catch (e) {
    decideError.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}

// --- Request Leave modal ---
const reqOpen = ref(false)
const reqEmployee = ref('')
const reqStart = ref('')
const reqEnd = ref('')
const reqHours = ref('')
const reqReason = ref('')
const reqError = ref('')

const employeeOptions = computed(() => employees.value.map(e => ({
  value: e.name,
  label: `${e.employeeName} (${e.department} — ${formatHours(e.balance.availableHours)} avail)`,
})))

const selectedPolicy = computed(() => {
  const emp = employees.value.find(e => e.name === reqEmployee.value)
  if (!emp) return null
  return policies.value.find(p => p.name === emp.policyRef) ?? null
})

const estimatedWorkingDays = computed(() =>
  computeWorkingDays(reqStart.value, reqEnd.value, selectedPolicy.value?.holidays ?? []),
)

function openRequestModal(empName?: string) {
  const today = data.value?.today ?? new Date().toISOString().slice(0, 10)
  reqEmployee.value = empName || employees.value[0]?.name || ''
  reqStart.value = addDaysISO(today, 1)
  reqEnd.value = addDaysISO(today, 2)
  reqHours.value = ''
  reqReason.value = ''
  reqError.value = ''
  reqOpen.value = true
}

async function submitRequest() {
  if (!reqEmployee.value) {
    reqError.value = 'Select an employee.'
    return
  }
  if (!reqStart.value || !reqEnd.value) {
    reqError.value = 'Enter start and end dates.'
    return
  }
  const parsedHours = reqHours.value.trim() ? Number.parseInt(reqHours.value.trim(), 10) : 0
  if (Number.isNaN(parsedHours) || parsedHours < 0) {
    reqError.value = 'Hours override must be a non-negative integer.'
    return
  }
  busy.value = true
  reqError.value = ''
  try {
    const out = await props.api.requestLeave(reqEmployee.value, {
      startDate: reqStart.value,
      endDate: reqEnd.value,
      hours: parsedHours > 0 ? parsedHours : undefined,
      reason: reqReason.value.trim(),
    })
    toast(
      'ok',
      out.request.status === 'approved'
        ? `Auto-approved ${formatHours(out.request.hours)} leave request.`
        : `Submitted ${formatHours(out.request.hours)} leave request for approval.`,
    )
    reqOpen.value = false
    await load()
  } catch (e) {
    reqError.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}

// --- New Policy modal ---
const polOpen = ref(false)
const polDisplayName = ref('')
const polSlug = ref('')
const polType = ref<LeaveType>('pto')
const polAnnual = ref('160')
const polCarryover = ref('40')
const polMaxNeg = ref('0')
const polMinNotice = ref('0')
const polRequiresApproval = ref(true)
const polHolidays = ref('')
const polNotes = ref('')
const polError = ref('')

const leaveTypeOptions = [
  { value: 'pto', label: 'PTO' },
  { value: 'sick', label: 'Sick' },
  { value: 'parental', label: 'Parental' },
  { value: 'bereavement', label: 'Bereavement' },
  { value: 'unpaid', label: 'Unpaid' },
  { value: 'sabbatical', label: 'Sabbatical' },
]

function openPolicyModal() {
  polDisplayName.value = ''
  polSlug.value = ''
  polType.value = 'pto'
  polAnnual.value = '160'
  polCarryover.value = '40'
  polMaxNeg.value = '0'
  polMinNotice.value = '0'
  polRequiresApproval.value = true
  polHolidays.value = `${new Date().getUTCFullYear()}-12-25`
  polNotes.value = ''
  polError.value = ''
  polOpen.value = true
}

async function submitPolicy() {
  const displayName = polDisplayName.value.trim()
  const slug = slugifyName(polSlug.value.trim() || displayName)
  if (!displayName || !NAME_PATTERN.test(slug)) {
    polError.value = 'Provide a policy display name and valid slug (lowercase letters, numbers, hyphens).'
    return
  }
  const annual = Number.parseInt(polAnnual.value, 10)
  const carryover = Number.parseInt(polCarryover.value, 10)
  const maxNeg = Number.parseInt(polMaxNeg.value, 10)
  const minNotice = Number.parseInt(polMinNotice.value, 10)
  if ([annual, carryover, maxNeg, minNotice].some(v => Number.isNaN(v) || v < 0)) {
    polError.value = 'All hour and notice limits must be non-negative integers.'
    return
  }
  busy.value = true
  polError.value = ''
  try {
    await props.api.createPolicy(newLeavePolicy(slug, {
      displayName,
      slug,
      leaveType: polType.value,
      annualAccrualHours: annual,
      carryoverCapHours: carryover,
      maxNegativeHours: maxNeg,
      requiresApproval: polRequiresApproval.value,
      minNoticeDays: minNotice,
      holidays: parseHolidays(polHolidays.value),
      active: true,
      notes: polNotes.value.trim(),
    }))
    toast('ok', `Created policy ${displayName}.`)
    polOpen.value = false
    await load()
  } catch (e) {
    polError.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}

// --- New Employee modal ---
const empOpen = ref(false)
const empFullName = ref('')
const empEmail = ref('')
const empDepartment = ref('Engineering')
const empManager = ref('')
const empPolicy = ref('')
const empStarting = ref('120')
const empAccrued = ref('0')
const empNotes = ref('')
const empError = ref('')

const policyOptions = computed(() => policies.value.map(p => ({
  value: p.name,
  label: `${p.displayName} (${leaveTypeLabel(p.leaveType)})`,
})))

function openEmployeeModal() {
  empFullName.value = ''
  empEmail.value = ''
  empDepartment.value = 'Engineering'
  empManager.value = ''
  empPolicy.value = policies.value[0]?.name ?? ''
  empStarting.value = '120'
  empAccrued.value = '0'
  empNotes.value = ''
  empError.value = ''
  empOpen.value = true
}

async function submitEmployee() {
  const fullName = empFullName.value.trim()
  const name = slugifyName(fullName)
  const email = empEmail.value.trim()
  const dept = empDepartment.value.trim()
  if (!fullName || !NAME_PATTERN.test(name)) {
    empError.value = 'Enter a valid employee name.'
    return
  }
  if (!email.includes('@')) {
    empError.value = 'Enter a valid work email address.'
    return
  }
  if (!dept || !empPolicy.value) {
    empError.value = 'Department and leave policy are required.'
    return
  }
  const startingHours = Number.parseInt(empStarting.value, 10)
  const accruedHours = Number.parseInt(empAccrued.value, 10)
  if (Number.isNaN(startingHours) || Number.isNaN(accruedHours) || accruedHours < 0) {
    empError.value = 'Starting and accrued hours must be integers (accrued >= 0).'
    return
  }
  busy.value = true
  empError.value = ''
  try {
    await props.api.createEmployee(newEmployeeBalance(name, {
      employeeName: fullName,
      employeeEmail: email,
      department: dept,
      managerEmail: empManager.value.trim(),
      policyRef: empPolicy.value,
      startingHours,
      accruedHours,
      notes: empNotes.value.trim(),
    }))
    toast('ok', `Added employee balance for ${fullName}.`)
    empOpen.value = false
    await load()
  } catch (e) {
    empError.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Time Off"
    subtitle="PTO balances, pending manager approvals, and exact integer-hour leave ledger."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <div class="to-toolbar-actions">
        <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="askAssistant">
          <MessageSquare :size="14" aria-hidden="true" />
          <span class="to-btn-label">Ask assistant</span>
        </button>
        <a class="k-btn k-btn--ghost" :href="href(calendarPath)" @click="go(calendarPath, $event)">
          <CalendarDays :size="14" aria-hidden="true" />
          <span class="to-btn-label">Team calendar</span>
        </a>
        <button class="k-btn k-btn--ghost" type="button" :disabled="exporting" @click="downloadExport">
          <Download :size="14" aria-hidden="true" />
          <span class="to-btn-label">{{ exporting ? 'Exporting…' : 'Export CSV' }}</span>
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="runSeed">
          <Sparkles :size="14" aria-hidden="true" />
          <span class="to-btn-label">{{ seeding ? 'Seeding…' : 'Seed demo' }}</span>
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="openPolicyModal">
          <Plus :size="14" aria-hidden="true" />
          <span class="to-btn-label">New policy</span>
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="policies.length === 0" @click="openEmployeeModal">
          <UserPlus :size="14" aria-hidden="true" />
          <span class="to-btn-label">Add employee</span>
        </button>
        <button class="k-btn k-btn--primary" type="button" :disabled="employees.length === 0" @click="openRequestModal()">
          <CalendarPlus :size="14" aria-hidden="true" />
          <span class="to-btn-label">Request leave</span>
        </button>
      </div>
    </template>

    <div class="to-sections">
      <div class="to-kpi-grid" aria-label="Time off metrics">
        <div class="to-kpi-card">
          <div class="to-kpi-head">
            <span class="to-kpi-label">Employees tracked</span>
            <Users :size="15" class="to-kpi-icon" aria-hidden="true" />
          </div>
          <div class="to-kpi-value">{{ kpis.employeesTracked }}</div>
          <div class="to-kpi-sub">{{ pluralize(kpis.activePolicies, 'active policy', 'active policies') }}</div>
        </div>
        <div class="to-kpi-card">
          <div class="to-kpi-head">
            <span class="to-kpi-label">Pending approvals</span>
            <Clock :size="15" class="to-kpi-icon to-kpi-icon--warn" aria-hidden="true" />
          </div>
          <div class="to-kpi-value">{{ kpis.pendingApprovals }}</div>
          <div class="to-kpi-sub">{{ kpis.pendingApprovals === 0 ? 'Queue clear' : 'Awaiting decision' }}</div>
        </div>
        <div class="to-kpi-card">
          <div class="to-kpi-head">
            <span class="to-kpi-label">OOO today</span>
            <Plane :size="15" class="to-kpi-icon to-kpi-icon--ok" aria-hidden="true" />
          </div>
          <div class="to-kpi-value">{{ kpis.currentlyOOOToday }}</div>
          <div class="to-kpi-sub">{{ formatShortDate(data?.today) }}</div>
        </div>
        <div class="to-kpi-card">
          <div class="to-kpi-head">
            <span class="to-kpi-label">Available balance</span>
            <ShieldCheck :size="15" class="to-kpi-icon" aria-hidden="true" />
          </div>
          <div class="to-kpi-value">{{ formatHours(kpis.totalAvailableHours) }}</div>
          <div class="to-kpi-sub">Total across team</div>
        </div>
        <div class="to-kpi-card">
          <div class="to-kpi-head">
            <span class="to-kpi-label">Approved YTD</span>
            <CalendarDays :size="15" class="to-kpi-icon to-kpi-icon--ok" aria-hidden="true" />
          </div>
          <div class="to-kpi-value">{{ formatHours(kpis.approvedHoursYTD) }}</div>
          <div class="to-kpi-sub">Used in current year</div>
        </div>
      </div>

      <InlineNotification
        v-if="loaded && !error && policies.length === 0 && employees.length === 0"
        tone="info"
        message="No leave policies or employees yet. Click Seed demo to load sample policies, balances, and overlapping requests."
      />

      <!-- Pending Approvals Queue -->
      <ResourceSectionCard
        title="Pending approvals"
        :description="pendingQueue.length ? `${pluralize(pendingQueue.length, 'request')} waiting for review.` : 'No requests currently awaiting approval.'"
      >
        <div class="to-table-wrap">
          <table class="k-table" aria-label="Pending approvals queue">
            <colgroup>
              <col />
              <col style="width: 140px" />
              <col style="width: 190px" />
              <col style="width: 82px" />
              <col style="width: 220px" />
            </colgroup>
            <thead>
              <tr>
                <th>Employee</th>
                <th>Policy</th>
                <th>Dates</th>
                <th class="to-num">Hours</th>
                <th class="to-num">Actions</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="pendingQueue.length === 0">
                <td colspan="5" class="to-empty">All caught up — no pending leave approvals.</td>
              </tr>
              <tr v-for="req in pendingQueue" :key="req.id">
                <td>
                  <div class="to-cell-primary">
                    <a
                      v-if="req.objectName"
                      class="to-row-link"
                      :href="href(employeePath(req.objectName))"
                      @click="go(employeePath(req.objectName), $event)"
                    >{{ req.employeeName }}</a>
                    <span v-else class="to-cell-title">{{ req.employeeName }}</span>
                    <span class="to-cell-sub">{{ req.department }}<template v-if="req.reason"> · {{ req.reason }}</template></span>
                  </div>
                </td>
                <td>
                  <span class="to-pill to-pill--accent">{{ leaveTypeLabel(req.leaveType) }}</span>
                </td>
                <td>
                  <span class="to-cell-sub" style="color: var(--color-text-primary)">{{ formatDateRange(req.startDate, req.endDate) }}</span>
                </td>
                <td class="to-num">{{ formatHours(req.hours) }}</td>
                <td>
                  <div class="to-row-actions">
                    <button class="k-btn k-btn--primary" type="button" @click="openDecide(req, 'approve')">
                      <Check :size="13" aria-hidden="true" /> Approve
                    </button>
                    <button class="k-btn k-btn--ghost" type="button" @click="openDecide(req, 'deny')">
                      <X :size="13" aria-hidden="true" /> Deny
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>

      <!-- Employee Balances Ledger -->
      <ResourceSectionCard
        title="Employee balances"
        :description="employees.length ? `Exact integer-hour balances across ${pluralize(employees.length, 'employee')}.` : 'Add employees or seed demo data to track balances.'"
      >
        <div class="to-table-wrap">
          <table class="k-table" aria-label="Employee leave balances">
            <colgroup>
              <col />
              <col style="width: 130px" />
              <col style="width: 130px" />
              <col style="width: 82px" />
              <col style="width: 82px" />
              <col style="width: 90px" />
              <col style="width: 136px" />
            </colgroup>
            <thead>
              <tr>
                <th>Employee</th>
                <th>Department</th>
                <th>Policy</th>
                <th class="to-num">Used</th>
                <th class="to-num">Pending</th>
                <th class="to-num">Available</th>
                <th class="to-num">Actions</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="employees.length === 0">
                <td colspan="7" class="to-empty">No employee balances tracked yet.</td>
              </tr>
              <tr v-for="emp in employees" :key="emp.name">
                <td>
                  <div class="to-cell-primary">
                    <a
                      class="to-row-link"
                      :href="href(employeePath(emp.name))"
                      @click="go(employeePath(emp.name), $event)"
                    >{{ emp.employeeName }}</a>
                    <span class="to-cell-sub">{{ emp.employeeEmail }}</span>
                  </div>
                </td>
                <td>
                  <span class="to-cell-sub" style="color: var(--color-text-secondary)">{{ emp.department }}</span>
                </td>
                <td>
                  <span class="to-pill">{{ emp.policyRef }}</span>
                </td>
                <td class="to-num">{{ formatHours(emp.balance.usedHours) }}</td>
                <td class="to-num">{{ formatHours(emp.balance.pendingHours) }}</td>
                <td
                  class="to-num"
                  :class="{
                    'to-avail-neg': emp.balance.availableHours < 0,
                    'to-avail-low': emp.balance.availableHours >= 0 && emp.balance.availableHours <= 16,
                  }"
                >
                  {{ formatHours(emp.balance.availableHours) }}
                </td>
                <td>
                  <div class="to-row-actions">
                    <button class="k-btn k-btn--ghost" type="button" @click="openRequestModal(emp.name)">
                      <CalendarPlus :size="13" aria-hidden="true" /> Request
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>

      <!-- Upcoming OOO -->
      <ResourceSectionCard
        v-if="upcomingOOO.length > 0"
        title="Upcoming approved OOO"
        description="Next 60 days of approved time off across the workspace."
      >
        <div class="to-table-wrap">
          <table class="k-table" aria-label="Upcoming approved time off">
            <colgroup>
              <col />
              <col style="width: 140px" />
              <col style="width: 190px" />
              <col style="width: 82px" />
              <col style="width: 108px" />
            </colgroup>
            <thead>
              <tr>
                <th>Employee</th>
                <th>Department</th>
                <th>Dates</th>
                <th class="to-num">Hours</th>
                <th class="to-num">Status</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="item in upcomingOOO" :key="item.id">
                <td>
                  <div class="to-cell-primary">
                    <a
                      v-if="item.objectName"
                      class="to-row-link"
                      :href="href(employeePath(item.objectName))"
                      @click="go(employeePath(item.objectName), $event)"
                    >{{ item.employeeName }}</a>
                    <span v-else class="to-cell-title">{{ item.employeeName }}</span>
                    <span class="to-cell-sub">{{ leaveTypeLabel(item.leaveType) }}<template v-if="item.reason"> · {{ item.reason }}</template></span>
                  </div>
                </td>
                <td><span class="to-cell-sub" style="color: var(--color-text-secondary)">{{ item.department }}</span></td>
                <td><span class="to-cell-sub" style="color: var(--color-text-primary)">{{ formatDateRange(item.startDate, item.endDate) }}</span></td>
                <td class="to-num">{{ formatHours(item.hours) }}</td>
                <td class="to-num"><StatusBadge :status="item.status" :tone="statusTone(item.status)" /></td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>
    </div>

    <!-- Decide Leave Modal -->
    <ModalDialog
      :open="decideOpen"
      :title="decideAction === 'approve' ? 'Approve leave request' : 'Deny leave request'"
      :description="decideTarget ? `${decideTarget.employeeName} · ${formatDateRange(decideTarget.startDate, decideTarget.endDate)} (${formatHours(decideTarget.hours)})` : ''"
      size="sm"
      :busy="busy"
      @close="decideOpen = false"
    >
      <form class="to-form-grid" @submit.prevent="submitDecide">
        <p v-if="decideError" class="to-field-error">{{ decideError }}</p>
        <div class="to-field">
          <label class="to-field-label" for="to-decide-note">Reviewer note (optional)</label>
          <input id="to-decide-note" v-model="decideNote" class="k-input" placeholder="e.g. Coverage confirmed" autocomplete="off" />
        </div>
        <div class="to-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="decideOpen = false">Cancel</button>
          <button
            class="k-btn"
            :class="decideAction === 'approve' ? 'k-btn--primary' : 'k-btn--danger'"
            type="submit"
            :disabled="busy"
          >
            {{ decideAction === 'approve' ? 'Confirm approval' : 'Confirm denial' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <!-- Request Leave Modal -->
    <ModalDialog
      :open="reqOpen"
      title="Request leave"
      description="Working days exclude weekends and holidays defined on the employee's policy."
      size="md"
      :busy="busy"
      @close="reqOpen = false"
    >
      <form class="to-form-grid" @submit.prevent="submitRequest">
        <p v-if="reqError" class="to-field-error">{{ reqError }}</p>
        <div class="to-field">
          <label class="to-field-label" for="to-req-emp">Employee</label>
          <FormSelect id="to-req-emp" v-model="reqEmployee" :options="employeeOptions" placeholder="Select employee" />
          <span v-if="selectedPolicy" class="to-field-hint">
            Policy: {{ selectedPolicy.displayName }} ·
            {{ selectedPolicy.requiresApproval ? 'Requires approval' : 'Auto-approved' }} ·
            Min notice: {{ selectedPolicy.minNoticeDays }}d
          </span>
        </div>
        <div class="to-field-row">
          <div class="to-field">
            <label class="to-field-label" for="to-req-start">Start date</label>
            <input id="to-req-start" v-model="reqStart" class="k-input" type="date" required />
          </div>
          <div class="to-field">
            <label class="to-field-label" for="to-req-end">End date</label>
            <input id="to-req-end" v-model="reqEnd" class="k-input" type="date" required />
          </div>
        </div>
        <div class="to-field">
          <label class="to-field-label" for="to-req-hours">Hours override (optional, for half-days)</label>
          <input id="to-req-hours" v-model="reqHours" class="k-input" type="number" min="0" step="1" :placeholder="`Auto (${estimatedWorkingDays * 8}h)`" />
          <span class="to-field-hint">
            Calculated: {{ pluralize(estimatedWorkingDays, 'working day') }} ({{ estimatedWorkingDays * 8 }}h default)
          </span>
        </div>
        <div class="to-field">
          <label class="to-field-label" for="to-req-reason">Reason (optional)</label>
          <input id="to-req-reason" v-model="reqReason" class="k-input" placeholder="e.g. Family vacation" autocomplete="off" />
        </div>
        <div class="to-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="reqOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="busy">Submit request</button>
        </div>
      </form>
    </ModalDialog>

    <!-- New Policy Modal -->
    <ModalDialog
      :open="polOpen"
      title="New leave policy"
      description="All allowances and caps use exact integer hours."
      size="md"
      :busy="busy"
      @close="polOpen = false"
    >
      <form class="to-form-grid" @submit.prevent="submitPolicy">
        <p v-if="polError" class="to-field-error">{{ polError }}</p>
        <div class="to-field-row">
          <div class="to-field">
            <label class="to-field-label" for="to-pol-name">Display name</label>
            <input id="to-pol-name" v-model="polDisplayName" class="k-input" placeholder="US Paid Time Off" required />
          </div>
          <div class="to-field">
            <label class="to-field-label" for="to-pol-slug">Slug</label>
            <input id="to-pol-slug" v-model="polSlug" class="k-input" :placeholder="slugifyName(polDisplayName) || 'us-pto'" />
          </div>
        </div>
        <div class="to-field-row">
          <div class="to-field">
            <label class="to-field-label" for="to-pol-type">Leave type</label>
            <FormSelect id="to-pol-type" v-model="polType" :options="leaveTypeOptions" />
          </div>
          <div class="to-field">
            <label class="to-field-label" for="to-pol-annual">Annual accrual (hours)</label>
            <input id="to-pol-annual" v-model="polAnnual" class="k-input" type="number" min="0" max="2080" required />
          </div>
        </div>
        <div class="to-field-row">
          <div class="to-field">
            <label class="to-field-label" for="to-pol-carry">Carryover cap (hours)</label>
            <input id="to-pol-carry" v-model="polCarryover" class="k-input" type="number" min="0" max="2080" />
          </div>
          <div class="to-field">
            <label class="to-field-label" for="to-pol-neg">Max negative (hours)</label>
            <input id="to-pol-neg" v-model="polMaxNeg" class="k-input" type="number" min="0" max="400" />
          </div>
        </div>
        <div class="to-field-row">
          <div class="to-field">
            <label class="to-field-label" for="to-pol-notice">Min notice (days)</label>
            <input id="to-pol-notice" v-model="polMinNotice" class="k-input" type="number" min="0" max="365" />
          </div>
          <div class="to-field" style="justify-content: flex-end; padding-bottom: 6px">
            <label class="to-checkbox-row">
              <input v-model="polRequiresApproval" type="checkbox" />
              Requires manager approval
            </label>
          </div>
        </div>
        <div class="to-field">
          <label class="to-field-label" for="to-pol-holidays">Excluded holidays (YYYY-MM-DD, comma or newline)</label>
          <input id="to-pol-holidays" v-model="polHolidays" class="k-input" placeholder="2027-01-01, 2027-12-25" />
        </div>
        <div class="to-field">
          <label class="to-field-label" for="to-pol-notes">Notes (optional)</label>
          <input id="to-pol-notes" v-model="polNotes" class="k-input" placeholder="Policy eligibility notes" />
        </div>
        <div class="to-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="polOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="busy">Create policy</button>
        </div>
      </form>
    </ModalDialog>

    <!-- Add Employee Modal -->
    <ModalDialog
      :open="empOpen"
      title="Add employee balance"
      description="Bind an employee to a leave policy with opening exact integer hours."
      size="md"
      :busy="busy"
      @close="empOpen = false"
    >
      <form class="to-form-grid" @submit.prevent="submitEmployee">
        <p v-if="empError" class="to-field-error">{{ empError }}</p>
        <div class="to-field-row">
          <div class="to-field">
            <label class="to-field-label" for="to-emp-name">Full name</label>
            <input id="to-emp-name" v-model="empFullName" class="k-input" placeholder="Jordan Kim" required />
          </div>
          <div class="to-field">
            <label class="to-field-label" for="to-emp-email">Work email</label>
            <input id="to-emp-email" v-model="empEmail" class="k-input" type="email" placeholder="jordan@acme.io" required />
          </div>
        </div>
        <div class="to-field-row">
          <div class="to-field">
            <label class="to-field-label" for="to-emp-dept">Department</label>
            <input id="to-emp-dept" v-model="empDepartment" class="k-input" placeholder="Engineering" required />
          </div>
          <div class="to-field">
            <label class="to-field-label" for="to-emp-mgr">Manager email (optional)</label>
            <input id="to-emp-mgr" v-model="empManager" class="k-input" type="email" placeholder="manager@acme.io" />
          </div>
        </div>
        <div class="to-field">
          <label class="to-field-label" for="to-emp-pol">Leave policy</label>
          <FormSelect id="to-emp-pol" v-model="empPolicy" :options="policyOptions" placeholder="Select policy" />
        </div>
        <div class="to-field-row">
          <div class="to-field">
            <label class="to-field-label" for="to-emp-start">Starting hours</label>
            <input id="to-emp-start" v-model="empStarting" class="k-input" type="number" min="-400" max="2080" required />
          </div>
          <div class="to-field">
            <label class="to-field-label" for="to-emp-accrued">Accrued hours</label>
            <input id="to-emp-accrued" v-model="empAccrued" class="k-input" type="number" min="0" max="2080" required />
          </div>
        </div>
        <div class="to-field">
          <label class="to-field-label" for="to-emp-notes">Notes (optional)</label>
          <input id="to-emp-notes" v-model="empNotes" class="k-input" placeholder="Role or start-date note" />
        </div>
        <div class="to-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="empOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="busy">Add employee</button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
