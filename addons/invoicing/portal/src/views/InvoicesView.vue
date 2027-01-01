<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import {
  AlertTriangle,
  CheckCircle2,
  Clock,
  Download,
  FilePlus2,
  FileText,
  Layers,
  RefreshCw,
  Search,
  Sparkles,
  Wallet,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  NAME_PATTERN,
  STATE_LABELS,
  formatCents,
  formatShortDate,
  newInvoice,
  parsePercentToBps,
  pluralize,
  slugifyName,
  stateBadgeClass,
  type InvoiceState,
  type OverviewInvoiceRow,
  type OverviewResponse,
} from '../addon'
import { errorMessage, triggerCsvDownload, type InvoicingAPI } from '../api'
import type { InvoicingContext } from '../context'
import { seedDemoWorkspace } from '../demo'
import {
  formatArrDollars,
  matchCustomerAgreements,
  matchCustomerToCRM,
  type ContractsProbeResult,
  type CRMProbeResult,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: InvoicingAPI
  ctx: InvoicingContext
  crm: CRMProbeResult
  contracts: ContractsProbeResult
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{
  'open-copilot': [meta?: { title?: string }]
}>()

const loading = ref(true)
const error = ref('')
const data = ref<OverviewResponse | null>(null)
const search = ref('')
const stateFilter = ref('all')
const seeding = ref(false)
const exporting = ref(false)

const createOpen = ref(false)
const creating = ref(false)
const createError = ref('')
const formNumber = ref('')
const formCustomer = ref('')
const formCurrency = ref('USD')
const formTaxPercent = ref('0')
const formDueAt = ref('')
const formNotes = ref('')
const formInstructions = ref('')

const stateOptions = [
  { value: 'all', label: 'All states' },
  { value: 'draft', label: 'Draft' },
  { value: 'issued', label: 'Issued' },
  { value: 'partially_paid', label: 'Partial' },
  { value: 'paid', label: 'Paid' },
  { value: 'voided', label: 'Voided' },
]

const currencyOptions = [
  { value: 'USD', label: 'USD' },
  { value: 'EUR', label: 'EUR' },
  { value: 'GBP', label: 'GBP' },
  { value: 'CAD', label: 'CAD' },
  { value: 'AUD', label: 'AUD' },
]

const customerMap = computed(() => {
  const m = new Map<string, { name: string; displayName: string; billingEmail?: string }>()
  for (const c of data.value?.customers ?? []) {
    m.set(c.name, c)
  }
  return m
})

const customerOptions = computed(() =>
  (data.value?.customers ?? []).map(c => ({ value: c.name, label: c.displayName || c.name })),
)

const filteredInvoices = computed<OverviewInvoiceRow[]>(() => {
  const rows = data.value?.recentInvoices ?? []
  const q = search.value.trim().toLowerCase()
  return rows.filter(row => {
    if (stateFilter.value !== 'all' && row.state !== stateFilter.value) return false
    if (!q) return true
    return (
      row.invoiceNumber.toLowerCase().includes(q) ||
      row.customerName.toLowerCase().includes(q) ||
      row.name.toLowerCase().includes(q)
    )
  })
})

const kpis = computed(() => data.value?.kpis ?? {
  openReceivablesCents: 0,
  overdueCents: 0,
  collected30dCents: 0,
  draftTotalCents: 0,
  openInvoiceCount: 0,
  overdueInvoiceCount: 0,
  draftInvoiceCount: 0,
  paidInvoiceCount: 0,
  voidedInvoiceCount: 0,
  customerCount: 0,
})

function crmBadge(customerRef: string, customerName: string): string | null {
  if (!props.crm.available) return null
  const cust = customerMap.value.get(customerRef)
  const match = matchCustomerToCRM(props.crm, {
    name: customerRef,
    displayName: cust?.displayName || customerName,
    billingEmail: cust?.billingEmail,
  })
  if (!match?.account.spec?.arrCents) return null
  return `${formatArrDollars(match.account.spec.arrCents)} ARR`
}

function agreementCount(customerRef: string, customerName: string): number {
  if (!props.contracts.available) return 0
  const cust = customerMap.value.get(customerRef)
  return matchCustomerAgreements(props.contracts, {
    name: customerRef,
    displayName: cust?.displayName || customerName,
    billingEmail: cust?.billingEmail,
  }).length
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    data.value = await props.api.overview()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function openCreate(): void {
  createError.value = ''
  const seq = String((data.value?.recentInvoices.length ?? 0) + 1).padStart(4, '0')
  const year = new Date().getUTCFullYear()
  formNumber.value = `INV-${year}-${seq}`
  formCustomer.value = data.value?.customers[0]?.name ?? ''
  formCurrency.value = data.value?.customers[0]?.currency ?? 'USD'
  formTaxPercent.value = '0'
  formDueAt.value = ''
  formNotes.value = ''
  formInstructions.value = ''
  createOpen.value = true
}

async function submitCreate(): Promise<void> {
  createError.value = ''
  const num = formNumber.value.trim()
  if (!num) {
    createError.value = 'Invoice number is required.'
    return
  }
  if (!formCustomer.value.trim()) {
    createError.value = 'Select a customer account first (or seed the demo workspace).'
    return
  }
  const taxBps = parsePercentToBps(formTaxPercent.value)
  if (taxBps === null) {
    createError.value = 'Tax rate must be a percentage between 0 and 100 (up to 2 decimals).'
    return
  }
  const name = slugifyName(num)
  if (!NAME_PATTERN.test(name)) {
    createError.value = 'Invoice number must contain letters or digits.'
    return
  }

  creating.value = true
  try {
    const created = await props.api.createInvoice(newInvoice({
      invoiceNumber: num,
      customerRef: formCustomer.value,
      currency: formCurrency.value,
      taxRateBps: taxBps,
      dueAt: formDueAt.value.trim() || undefined,
      notes: formNotes.value.trim() || undefined,
      paymentInstructions: formInstructions.value.trim() || undefined,
    }, name))
    createOpen.value = false
    toast('ok', `Invoice ${num} saved as draft.`)
    props.go(routePath({ page: 'detail', name: created.metadata.name }))
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    creating.value = false
  }
}

async function runSeed(): Promise<void> {
  seeding.value = true
  error.value = ''
  try {
    const result = await seedDemoWorkspace(props.api)
    toast('ok', `Demo workspace ready: seeded ${pluralize(result.customers, 'customer')} and ${pluralize(result.invoices, 'new invoice')}.`)
    await load()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    seeding.value = false
  }
}

async function exportLedger(): Promise<void> {
  exporting.value = true
  try {
    const csv = await props.api.exportCsv()
    triggerCsvDownload('invoices-ledger.csv', csv)
    toast('ok', 'Exported formula-safe RFC 4180 CSV.')
  } catch (err) {
    toast('error', `Export failed: ${errorMessage(err)}`)
  } finally {
    exporting.value = false
  }
}

function labelForState(state: InvoiceState): string {
  return STATE_LABELS[state] ?? state
}

onMounted(load)
</script>

<template>
  <section class="iv-header">
    <div class="iv-header-title">
      <h1 class="iv-title">Invoices</h1>
      <p class="iv-subtitle">Wholesale billing ledger with exact integer-cents totals and statement publishing.</p>
    </div>
    <div class="iv-header-actions">
      <button class="k-btn k-btn--ghost" type="button" @click="emit('open-copilot', { title: 'Invoices Overview' })">
        <Sparkles :size="14" />
        AR Copilot
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="runSeed">
        <Layers :size="14" />
        {{ seeding ? 'Seeding…' : 'Seed Demo' }}
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="exporting" @click="exportLedger">
        <Download :size="14" />
        CSV
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading" aria-label="Refresh" @click="load">
        <RefreshCw :size="14" />
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openCreate">
        <FilePlus2 :size="14" />
        New Invoice
      </button>
    </div>
  </section>

  <div v-if="error" class="iv-notice iv-notice--error" role="alert">
    <AlertTriangle :size="15" />
    <span>{{ error }}</span>
  </div>

  <section class="iv-kpi-grid" aria-label="Receivables summary">
    <div class="iv-kpi-card">
      <div class="iv-kpi-top">
        <span class="iv-kpi-label">Open Receivables</span>
        <Wallet :size="15" class="iv-muted" />
      </div>
      <div class="iv-kpi-value">{{ formatCents(kpis.openReceivablesCents) }}</div>
      <div class="iv-kpi-meta">{{ pluralize(kpis.openInvoiceCount, 'open invoice') }}</div>
    </div>

    <div class="iv-kpi-card">
      <div class="iv-kpi-top">
        <span class="iv-kpi-label">Overdue Balance</span>
        <AlertTriangle :size="15" class="iv-muted" />
      </div>
      <div class="iv-kpi-value" :class="{ 'iv-kpi-value--danger': kpis.overdueCents > 0 }">
        {{ formatCents(kpis.overdueCents) }}
      </div>
      <div class="iv-kpi-meta">{{ pluralize(kpis.overdueInvoiceCount, 'overdue invoice') }}</div>
    </div>

    <div class="iv-kpi-card">
      <div class="iv-kpi-top">
        <span class="iv-kpi-label">Collected 30d</span>
        <CheckCircle2 :size="15" class="iv-muted" />
      </div>
      <div class="iv-kpi-value iv-kpi-value--success">{{ formatCents(kpis.collected30dCents) }}</div>
      <div class="iv-kpi-meta">{{ pluralize(kpis.paidInvoiceCount, 'paid invoice') }}</div>
    </div>

    <div class="iv-kpi-card">
      <div class="iv-kpi-top">
        <span class="iv-kpi-label">Draft Total</span>
        <Clock :size="15" class="iv-muted" />
      </div>
      <div class="iv-kpi-value">{{ formatCents(kpis.draftTotalCents) }}</div>
      <div class="iv-kpi-meta">{{ pluralize(kpis.draftInvoiceCount, 'draft') }} · {{ pluralize(kpis.customerCount, 'customer') }}</div>
    </div>
  </section>

  <section class="iv-card">
    <div class="iv-toolbar">
      <div class="iv-search-wrap">
        <Search :size="14" class="iv-search-icon" />
        <input
          v-model="search"
          class="k-input iv-search-input"
          type="search"
          placeholder="Search invoice number or customer…"
          aria-label="Search invoices"
        />
      </div>
      <div class="iv-filter-select">
        <FormSelect v-model="stateFilter" :options="stateOptions" aria-label="Filter by state" />
      </div>
      <span class="iv-muted iv-toolbar-count">
        {{ pluralize(filteredInvoices.length, 'invoice') }}
      </span>
    </div>

    <div v-if="loading && !data" class="iv-empty">
      <p class="iv-empty-text">Loading invoices…</p>
    </div>

    <div v-else-if="filteredInvoices.length === 0" class="iv-empty">
      <FileText :size="28" class="iv-muted" />
      <h2 class="iv-empty-title">No invoices found</h2>
      <p class="iv-empty-text">
        Create your first draft invoice or seed a sample workspace with 3 customer accounts and 5 invoices across every aging state.
      </p>
      <div class="iv-header-actions">
        <button class="k-btn k-btn--primary" type="button" :disabled="seeding" @click="runSeed">
          <Sparkles :size="14" />
          {{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="openCreate">
          <FilePlus2 :size="14" />
          New Invoice
        </button>
      </div>
    </div>

    <div v-else class="iv-table-wrap">
      <table class="k-table">
        <colgroup>
          <col style="width: 15%" />
          <col style="width: 22%" />
          <col style="width: 10%" />
          <col style="width: 10%" />
          <col style="width: 10%" />
          <col style="width: 9%" />
          <col style="width: 10%" />
          <col style="width: 7%" />
          <col style="width: 84px" />
        </colgroup>
        <thead>
          <tr>
            <th>Number</th>
            <th>Customer</th>
            <th>Due Date</th>
            <th>Aging</th>
            <th class="iv-num">Total</th>
            <th class="iv-num">Paid</th>
            <th class="iv-num">Balance</th>
            <th>State</th>
            <th class="iv-num">Action</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in filteredInvoices" :key="row.name">
            <td>
              <a
                class="iv-link"
                :href="href(routePath({ page: 'detail', name: row.name }))"
                @click="go(routePath({ page: 'detail', name: row.name }), $event)"
              >
                {{ row.invoiceNumber || row.name }}
              </a>
            </td>
            <td :title="row.customerName">
              <div class="iv-customer-stack">
                <span class="iv-ellipsis iv-customer-stack__name">{{ row.customerName }}</span>
                <div
                  v-if="crmBadge(row.customerRef, row.customerName) || agreementCount(row.customerRef, row.customerName) > 0"
                  class="iv-customer-stack__badges"
                >
                  <span v-if="crmBadge(row.customerRef, row.customerName)" class="iv-pill iv-pill--sky iv-pill--xs">
                    {{ crmBadge(row.customerRef, row.customerName) }}
                  </span>
                  <span v-if="agreementCount(row.customerRef, row.customerName) > 0" class="iv-pill iv-pill--neutral iv-pill--xs">
                    {{ pluralize(agreementCount(row.customerRef, row.customerName), 'contract') }}
                  </span>
                </div>
              </div>
            </td>
            <td class="iv-muted iv-tabular">{{ formatShortDate(row.dueAt) }}</td>
            <td>
              <span v-if="row.overdue" class="iv-pill iv-pill--danger">
                {{ row.daysPastDue }}d overdue
              </span>
              <span v-else-if="row.state === 'paid' || row.state === 'voided'" class="iv-muted">—</span>
              <span v-else class="iv-pill iv-pill--neutral">Current</span>
            </td>
            <td class="iv-num">{{ formatCents(row.totalCents, row.currency) }}</td>
            <td class="iv-num">{{ formatCents(row.paidCents, row.currency) }}</td>
            <td class="iv-num iv-strong">{{ formatCents(row.balanceDueCents, row.currency) }}</td>
            <td>
              <span :class="stateBadgeClass(row.state)">{{ labelForState(row.state) }}</span>
            </td>
            <td class="iv-actions-cell">
              <a
                class="k-btn k-btn--ghost iv-btn-sm"
                :href="href(routePath({ page: 'detail', name: row.name }))"
                @click="go(routePath({ page: 'detail', name: row.name }), $event)"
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
    title="New Draft Invoice"
    description="Create an invoice header, then add line items before issuing."
    panel-class="iv-modal-panel"
    :busy="creating"
    @close="createOpen = false"
  >
    <div v-if="createError" class="iv-notice iv-notice--error iv-mb-12" role="alert">
      <AlertTriangle :size="14" />
      <span>{{ createError }}</span>
    </div>
    <form @submit.prevent="submitCreate">
      <div class="iv-form-grid">
        <label class="iv-field">
          <span class="iv-field-label">Invoice Number</span>
          <input v-model="formNumber" class="k-input" type="text" placeholder="INV-2026-0042" required />
        </label>
        <div class="iv-field">
          <span class="iv-field-label">Customer Account</span>
          <FormSelect
            v-if="customerOptions.length > 0"
            v-model="formCustomer"
            :options="customerOptions"
            placeholder="Select customer"
          />
          <input v-else v-model="formCustomer" class="k-input" type="text" placeholder="customer-slug" />
          <span v-if="customerOptions.length === 0" class="iv-field-hint">
            No customer accounts yet. Create one in A/R Aging or seed the demo workspace.
          </span>
        </div>
        <div class="iv-field">
          <span class="iv-field-label">Currency</span>
          <FormSelect v-model="formCurrency" :options="currencyOptions" />
        </div>
        <label class="iv-field">
          <span class="iv-field-label">Tax Rate (%)</span>
          <input v-model="formTaxPercent" class="k-input" type="text" inputmode="decimal" placeholder="8.25" />
        </label>
        <label class="iv-field iv-field--full">
          <span class="iv-field-label">Due Date (optional)</span>
          <input v-model="formDueAt" class="k-input" type="date" />
          <span class="iv-field-hint">Leave blank to auto-calculate from the customer's payment terms when issued.</span>
        </label>
        <label class="iv-field iv-field--full">
          <span class="iv-field-label">Notes</span>
          <textarea v-model="formNotes" class="k-input" rows="2" placeholder="PO reference or customer message…" />
        </label>
        <label class="iv-field iv-field--full">
          <span class="iv-field-label">Payment Instructions</span>
          <textarea v-model="formInstructions" class="k-input" rows="2" placeholder="ACH routing, wire details, or check remittance address…" />
        </label>
      </div>
      <div class="iv-modal-actions">
        <button class="k-btn k-btn--ghost" type="button" :disabled="creating" @click="createOpen = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="creating">
          {{ creating ? 'Creating…' : 'Create Draft' }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
