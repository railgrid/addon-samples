<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { useToast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { AlertTriangle, CheckCircle2, Download, Plus, Sparkles } from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  CURRENCIES,
  NAME_PATTERN,
  formatMoney,
  newExpenseReport,
  pluralize,
  reportState,
  slugifyName,
  stateLabel,
  stateTone,
  type ExpensePolicy,
  type ExpenseReport,
  type IntegrationsResponse,
  type Overview,
} from '../addon'
import { errorMessage, type ExpensesAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import SpendCharts from '../components/SpendCharts.vue'
import type { ExpensesContext } from '../context'
import type { CompanionApproval, CompanionResult, CompanionVendor } from '../lib/railgridIntegrations'

const props = defineProps<{
  api: ExpensesAPI
  ctx: ExpensesContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
  integrations: IntegrationsResponse | null
  approvals: CompanionResult<CompanionApproval> | null
  vendors: CompanionResult<CompanionVendor> | null
}>()

const { toast } = useToast({ source: 'expenses' })

const loading = ref(true)
const error = ref('')
const reports = ref<ExpenseReport[]>([])
const policies = ref<ExpensePolicy[]>([])
const overview = ref<Overview | null>(null)

const searchQuery = ref('')
const stateFilter = ref('')
const policyFilter = ref('')

const seeding = ref(false)
const createOpen = ref(false)
const creating = ref(false)
const createError = ref('')

const formTitle = ref('')
const formName = ref('')
const formNameTouched = ref(false)
const formEmail = ref('')
const formDepartment = ref('Engineering')
const formPolicy = ref('')
const formCurrency = ref('USD')
const formNotes = ref('')

const stateOptions: FormSelectOption[] = [
  { value: '', label: 'All statuses' },
  { value: 'draft', label: 'Draft' },
  { value: 'submitted', label: 'Pending approval' },
  { value: 'approved', label: 'Approved' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'reimbursed', label: 'Reimbursed' },
]

const policyOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'All policies' },
  ...policies.value.map(p => ({
    value: p.metadata.name,
    label: p.spec?.displayName || p.metadata.name,
  })),
])

const createPolicyOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'No policy' },
  ...policies.value.map(p => ({
    value: p.metadata.name,
    label: p.spec?.displayName || p.metadata.name,
  })),
])

const currencyOptions: FormSelectOption[] = CURRENCIES.map(c => ({ value: c, label: c }))

async function load(): Promise<void> {
  error.value = ''
  try {
    const [repList, polList, ov] = await Promise.all([
      props.api.listReports(),
      props.api.listPolicies(),
      props.api.overview().catch(() => null),
    ])
    reports.value = repList.sort((a, b) =>
      (b.metadata.creationTimestamp ?? '').localeCompare(a.metadata.creationTimestamp ?? ''),
    )
    policies.value = polList.sort((a, b) => a.metadata.name.localeCompare(b.metadata.name))
    overview.value = ov
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)
useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.watchReports(), props.api.watchPolicies()] }),
  () => { void load() },
)

const kpiPending = computed(() =>
  overview.value
    ? overview.value.pendingApprovals
    : reports.value.filter(r => reportState(r) === 'submitted').length,
)

const kpiTotalSpend = computed(() =>
  overview.value
    ? overview.value.totalSpendCents
    : reports.value.reduce((acc, r) => acc + (r.status?.totalCents ?? 0), 0),
)

const kpiViolations = computed(() =>
  overview.value
    ? overview.value.policyViolations
    : reports.value.reduce((acc, r) => acc + (r.status?.policyViolationCount ?? 0), 0),
)

const kpiReimbursed = computed(() =>
  overview.value
    ? overview.value.reimbursedSpendCents
    : reports.value
        .filter(r => reportState(r) === 'reimbursed')
        .reduce((acc, r) => acc + (r.status?.totalCents ?? 0), 0),
)

const filteredReports = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return reports.value.filter(r => {
    if (stateFilter.value && reportState(r) !== stateFilter.value) return false
    if (policyFilter.value && (r.spec?.policyRef ?? '') !== policyFilter.value) return false
    if (!q) return true
    const hay = [
      r.metadata.name,
      r.spec?.title ?? '',
      r.spec?.employeeEmail ?? '',
      r.spec?.department ?? '',
      r.spec?.policyRef ?? '',
    ]
      .join(' ')
      .toLowerCase()
    return hay.includes(q)
  })
})

function openCreate(): void {
  formTitle.value = ''
  formName.value = ''
  formNameTouched.value = false
  formEmail.value = ''
  formDepartment.value = 'Engineering'
  formPolicy.value = policies.value[0]?.metadata.name ?? ''
  formCurrency.value = 'USD'
  formNotes.value = ''
  createError.value = ''
  createOpen.value = true
}

function onTitleInput(): void {
  if (!formNameTouched.value) {
    formName.value = slugifyName(formTitle.value)
  }
}

async function submitCreate(): Promise<void> {
  createError.value = ''
  const title = formTitle.value.trim()
  const name = formName.value.trim()
  const email = formEmail.value.trim()
  if (!title) {
    createError.value = 'Report title is required.'
    return
  }
  if (!NAME_PATTERN.test(name)) {
    createError.value = 'Resource name must be a lowercase DNS label (letters, numbers, hyphens).'
    return
  }
  if (!email) {
    createError.value = 'Employee email is required.'
    return
  }
  creating.value = true
  try {
    await props.api.createReport(
      newExpenseReport(name, {
        title,
        employeeEmail: email,
        department: formDepartment.value.trim(),
        policyRef: formPolicy.value,
        currency: formCurrency.value,
        notes: formNotes.value.trim(),
      }),
    )
    createOpen.value = false
    toast('ok', `Report created: ${title}`)
    props.go(`reports/${encodeURIComponent(name)}`)
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    creating.value = false
  }
}

async function seedDemoWorkspace(): Promise<void> {
  seeding.value = true
  error.value = ''
  try {
    const res = await props.api.seedDemo()
    toast('ok', `Demo workspace seeded (${pluralize(res.policiesCreated, 'policy', 'policies')}, ${pluralize(res.reportsCreated, 'report')})`)
    await load()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    seeding.value = false
  }
}

const kpiCompliancePct = computed(() => overview.value?.compliance?.compliancePct ?? (kpiViolations.value === 0 ? 100 : 0))

const exporting = ref(false)

async function onExportCSV(): Promise<void> {
  exporting.value = true
  error.value = ''
  try {
    const csv = await props.api.exportCSV()
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'expenses-ledger.csv'
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
    toast('ok', 'Ledger exported: expenses-ledger.csv')
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    exporting.value = false
  }
}

function policyLabel(name: string | undefined): string {
  if (!name) return '—'
  const match = policies.value.find(p => p.metadata.name === name)
  return match?.spec?.displayName || name
}
</script>

<template>
  <header class="ex-header">
    <div class="ex-header__title-group">
      <h1 class="ex-title">Expense Reports</h1>
      <p class="ex-subtitle">Track employee spend, enforce policy limits, approve reports, and settle reimbursements.</p>
    </div>
    <div class="ex-actions">
      <button
        v-if="reports.length > 0"
        type="button"
        class="k-btn k-btn--ghost"
        :disabled="exporting"
        @click="onExportCSV"
      >
        <Download :size="15" aria-hidden="true" />
        {{ exporting ? 'Exporting…' : 'Export CSV' }}
      </button>
      <button
        v-if="reports.length === 0"
        type="button"
        class="k-btn k-btn--ghost"
        :disabled="seeding"
        @click="seedDemoWorkspace"
      >
        <Sparkles :size="15" aria-hidden="true" />
        {{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}
      </button>
      <button type="button" class="k-btn k-btn--primary" @click="openCreate">
        <Plus :size="15" aria-hidden="true" />
        New Report
      </button>
    </div>
  </header>

  <ConnectedAppsBar
    :ctx="ctx"
    :integrations="integrations"
    :approvals="approvals"
    :vendors="vendors"
  />

  <div v-if="error" class="ex-error" role="alert">{{ error }}</div>

  <section class="ex-kpi-grid" aria-label="Expense metrics">
    <div class="ex-kpi-card">
      <span class="ex-kpi-label">Pending Approval</span>
      <span class="ex-kpi-value" :class="{ 'ex-kpi-value--warning': kpiPending > 0 }">
        {{ kpiPending }}
      </span>
      <span class="ex-kpi-hint">{{ pluralize(kpiPending, 'report') }} awaiting review</span>
    </div>
    <div class="ex-kpi-card">
      <span class="ex-kpi-label">Total Spend</span>
      <span class="ex-kpi-value">{{ formatMoney(kpiTotalSpend) }}</span>
      <span class="ex-kpi-hint">Across {{ pluralize(reports.length, 'report') }}</span>
    </div>
    <div class="ex-kpi-card">
      <span class="ex-kpi-label">Policy Compliance</span>
      <span
        class="ex-kpi-value"
        :class="kpiCompliancePct >= 90 ? 'ex-kpi-value--success' : kpiCompliancePct >= 70 ? 'ex-kpi-value--warning' : 'ex-kpi-value--danger'"
      >
        {{ kpiCompliancePct }}%
      </span>
      <span class="ex-kpi-hint">
        {{ kpiViolations === 0 ? 'All items compliant' : pluralize(kpiViolations, 'violation') + ' flagged' }}
      </span>
    </div>
    <div class="ex-kpi-card">
      <span class="ex-kpi-label">Reimbursed</span>
      <span class="ex-kpi-value ex-kpi-value--success">{{ formatMoney(kpiReimbursed) }}</span>
      <span class="ex-kpi-hint">Settled payouts</span>
    </div>
  </section>

  <SpendCharts
    v-if="!loading && (overview?.monthlyByCategory?.length || reports.length > 0)"
    :categories="overview?.monthlyByCategory ?? []"
    :compliance="overview?.compliance"
  />

  <section class="ex-card">
    <div class="ex-toolbar">
      <input
        v-model="searchQuery"
        type="search"
        class="k-input ex-search"
        placeholder="Search title, employee, department, or policy…"
        aria-label="Search expense reports"
      />
      <div class="ex-filter-select">
        <FormSelect
          v-model="stateFilter"
          :options="stateOptions"
          aria-label="Filter by status"
          size="sm"
        />
      </div>
      <div class="ex-filter-select">
        <FormSelect
          v-model="policyFilter"
          :options="policyOptions"
          aria-label="Filter by policy"
          size="sm"
        />
      </div>
    </div>

    <div v-if="loading" class="ex-empty">
      <p class="ex-subtitle">Loading expense reports…</p>
    </div>

    <div v-else-if="filteredReports.length === 0" class="ex-empty">
      <p class="ex-empty__title">
        {{ reports.length === 0 ? 'No expense reports yet' : 'No matching reports' }}
      </p>
      <p class="ex-subtitle">
        {{
          reports.length === 0
            ? 'Create a new expense report or load realistic sample policies and reports in one click.'
            : 'Try adjusting your search or filter criteria.'
        }}
      </p>
      <div v-if="reports.length === 0" class="ex-actions">
        <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="seedDemoWorkspace">
          <Sparkles :size="15" aria-hidden="true" />
          {{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}
        </button>
        <button type="button" class="k-btn k-btn--primary" @click="openCreate">
          <Plus :size="15" aria-hidden="true" />
          New Report
        </button>
      </div>
    </div>

    <div v-else class="ex-table-wrap">
      <table class="k-table">
        <thead>
          <tr>
            <th>Report</th>
            <th>Employee</th>
            <th>Policy</th>
            <th>Status</th>
            <th>Compliance</th>
            <th class="ex-num">Items</th>
            <th class="ex-num">Total</th>
            <th class="ex-num">Action</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="rep in filteredReports" :key="rep.metadata.uid || rep.metadata.name">
            <td>
              <a
                class="ex-link"
                :href="href(`reports/${encodeURIComponent(rep.metadata.name)}`)"
                @click="go(`reports/${encodeURIComponent(rep.metadata.name)}`, $event)"
              >
                {{ rep.spec?.title || rep.metadata.name }}
              </a>
              <div class="ex-muted">{{ rep.spec?.department || 'Unassigned' }} · {{ rep.metadata.name }}</div>
            </td>
            <td>{{ rep.spec?.employeeEmail || '—' }}</td>
            <td>{{ policyLabel(rep.spec?.policyRef) }}</td>
            <td>
              <StatusBadge
                :status="stateLabel(reportState(rep))"
                :tone="stateTone(reportState(rep))"
              />
            </td>
            <td>
              <span v-if="(rep.status?.policyViolationCount ?? 0) > 0" class="ex-badge-flag">
                <AlertTriangle :size="12" aria-hidden="true" />
                {{ pluralize(rep.status?.policyViolationCount ?? 0, 'violation') }}
              </span>
              <span v-else class="ex-badge-ok">
                <CheckCircle2 :size="12" aria-hidden="true" />
                Compliant
              </span>
            </td>
            <td class="ex-num">{{ pluralize(rep.status?.itemCount ?? 0, 'item') }}</td>
            <td class="ex-num">
              <strong>{{ formatMoney(rep.status?.totalCents ?? 0, rep.spec?.currency) }}</strong>
            </td>
            <td class="ex-num">
              <a
                class="k-btn k-btn--ghost"
                :href="href(`reports/${encodeURIComponent(rep.metadata.name)}`)"
                @click="go(`reports/${encodeURIComponent(rep.metadata.name)}`, $event)"
              >
                Open
              </a>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <ModalDialog
    :open="createOpen"
    panel-class="ex-modal-panel"
    title="New Expense Report"
    description="Create a draft expense report. Line items, receipts, and policy checks are added on the next screen."
    size="md"
    :busy="creating"
    @update:open="createOpen = $event"
    @close="createOpen = false"
  >
    <div class="ex-modal-body">
      <div v-if="createError" class="ex-error" role="alert">{{ createError }}</div>
      <form class="ex-form-grid" @submit.prevent="submitCreate">
        <label class="ex-field ex-field--full">
          <span class="ex-label">Report Title</span>
          <input
            v-model="formTitle"
            type="text"
            class="k-input"
            placeholder="e.g. Q4 Chicago Customer Summit"
            required
            @input="onTitleInput"
          />
        </label>
        <label class="ex-field">
          <span class="ex-label">Resource Name</span>
          <input
            v-model="formName"
            type="text"
            class="k-input"
            placeholder="q4-chicago-summit"
            required
            @input="formNameTouched = true"
          />
        </label>
        <label class="ex-field">
          <span class="ex-label">Employee Email</span>
          <input
            v-model="formEmail"
            type="email"
            class="k-input"
            placeholder="alex@company.com"
            required
          />
        </label>
        <label class="ex-field">
          <span class="ex-label">Department</span>
          <input
            v-model="formDepartment"
            type="text"
            class="k-input"
            placeholder="Engineering"
          />
        </label>
        <div class="ex-field">
          <span class="ex-label">Policy</span>
          <FormSelect v-model="formPolicy" :options="createPolicyOptions" aria-label="Expense policy" />
        </div>
        <div class="ex-field">
          <span class="ex-label">Currency</span>
          <FormSelect v-model="formCurrency" :options="currencyOptions" aria-label="Currency" />
        </div>
        <label class="ex-field ex-field--full">
          <span class="ex-label">Notes</span>
          <textarea
            v-model="formNotes"
            class="k-input"
            rows="2"
            placeholder="Optional trip context or business justification"
          />
        </label>
      </form>
    </div>
    <template #footer>
      <button type="button" class="k-btn k-btn--ghost" :disabled="creating" @click="createOpen = false">
        Cancel
      </button>
      <button type="button" class="k-btn k-btn--primary" :disabled="creating" @click="submitCreate">
        {{ creating ? 'Creating…' : 'Create Draft Report' }}
      </button>
    </template>
  </ModalDialog>
</template>
