<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import {
  AlertTriangle,
  ArrowLeft,
  Ban,
  Building2,
  Check,
  CheckCircle2,
  Copy,
  CreditCard,
  Download,
  ExternalLink,
  FileSignature,
  FileText,
  Plus,
  Printer,
  Send,
  Sparkles,
  Trash2,
  X,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  BUCKET_LABELS,
  METHOD_LABELS,
  STATE_LABELS,
  STATEMENT_DOC_ANNOTATION,
  STATEMENT_DOC_TITLE_ANNOTATION,
  formatBps,
  formatCents,
  formatShortDate,
  parseMoneyToCents,
  pluralize,
  slugifyName,
  stateBadgeClass,
  type InvoiceDetail,
  type InvoiceState,
  type PaymentMethod,
  type PublishStatementDocResult,
} from '../addon'
import { errorMessage, triggerCsvDownload, type InvoicingAPI } from '../api'
import type { AssistantEvent, InvoicingContext } from '../context'
import {
  copyText,
  formatArrDollars,
  matchCustomerAgreements,
  matchCustomerToCRM,
  publishWorksuiteDocWithUserSession,
  triggerMarkdownDownload,
  type ContractsProbeResult,
  type CRMProbeResult,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: InvoicingAPI
  ctx: InvoicingContext
  name: string
  cited: AssistantEvent | null
  crm: CRMProbeResult
  contracts: ContractsProbeResult
  worksuiteAvailable: boolean
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{
  'dismiss-cited': []
  'open-copilot': [meta?: { title?: string; invoiceNumber?: string; customerName?: string }]
}>()

const loading = ref(true)
const error = ref('')
const busy = ref(false)
const detail = ref<InvoiceDetail | null>(null)

// Inline add line form (draft only)
const lineDesc = ref('')
const lineQty = ref('1')
const lineUnitPrice = ref('')
const lineError = ref('')

// Payment modal
const paymentOpen = ref(false)
const paymentAmount = ref('')
const paymentMethod = ref<PaymentMethod>('ach')
const paymentRef = ref('')
const paymentNote = ref('')
const paymentDate = ref('')
const paymentError = ref('')

// Void modal
const voidOpen = ref(false)
const voidReason = ref('')
const voidError = ref('')

// Publish Statement -> Worksuite modal
const statementOpen = ref(false)
const statementBusy = ref(false)
const statementTitle = ref('')
const statementNotes = ref('')
const statementIncludeAll = ref(true)
const statementError = ref('')
const statementResult = ref<PublishStatementDocResult | null>(null)
const sessionPublishing = ref(false)
const sessionResult = ref<{ ok: boolean; message: string; documentRef?: string } | null>(null)
const copied = ref(false)

const methodOptions = [
  { value: 'ach', label: 'ACH' },
  { value: 'wire', label: 'Wire' },
  { value: 'card', label: 'Card' },
  { value: 'check', label: 'Check' },
  { value: 'credit', label: 'Credit' },
]

const state = computed<InvoiceState>(() => detail.value?.invoice.spec?.state || 'draft')
const currency = computed(() => detail.value?.invoice.spec?.currency || 'USD')
const isDraft = computed(() => state.value === 'draft')
const isOpen = computed(() => state.value === 'issued' || state.value === 'partially_paid')
const canVoid = computed(() => state.value !== 'voided' && state.value !== 'paid')

const customerDisplayName = computed(
  () => detail.value?.customer?.spec?.displayName || detail.value?.invoice.spec?.customerRef || '',
)

const existingStatementDoc = computed(
  () => detail.value?.invoice.metadata?.annotations?.[STATEMENT_DOC_ANNOTATION] || '',
)
const existingStatementTitle = computed(
  () => detail.value?.invoice.metadata?.annotations?.[STATEMENT_DOC_TITLE_ANNOTATION] || 'Published Statement',
)

const matchedCRM = computed(() => {
  if (!detail.value || !props.crm.available) return null
  return matchCustomerToCRM(props.crm, {
    name: detail.value.invoice.spec?.customerRef,
    displayName: customerDisplayName.value,
    billingEmail: detail.value.customer?.spec?.billingEmail,
  })
})

const matchedAgreements = computed(() => {
  if (!detail.value || !props.contracts.available) return []
  return matchCustomerAgreements(props.contracts, {
    name: detail.value.invoice.spec?.customerRef,
    displayName: customerDisplayName.value,
    billingEmail: detail.value.customer?.spec?.billingEmail,
  })
})

function externalHref(addon: string, path: string): string | undefined {
  return addonTargetHref(props.ctx, { addon, path })
}

function goExternal(addon: string, path: string, event: MouseEvent): void {
  if (!isPlainClick(event)) return
  if (props.ctx.navigateTo) {
    event.preventDefault()
    props.ctx.navigateTo({ addon, path })
  }
}

function contractBadgeClass(contractState: string | undefined): string {
  switch ((contractState ?? '').toLowerCase()) {
    case 'signed':
      return 'iv-pill iv-pill--success'
    case 'partially_signed':
      return 'iv-pill iv-pill--warning'
    case 'sent':
      return 'iv-pill iv-pill--accent'
    default:
      return 'iv-pill iv-pill--neutral'
  }
}

function contractStateLabel(contractState: string | undefined): string {
  const s = (contractState ?? 'active').toLowerCase()
  if (s === 'partially_signed') return 'Partial'
  return s.charAt(0).toUpperCase() + s.slice(1).replace(/_/g, ' ')
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    detail.value = await props.api.invoiceDetail(props.name)
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

async function addLine(): Promise<void> {
  lineError.value = ''
  const desc = lineDesc.value.trim()
  if (!desc) {
    lineError.value = 'Description is required.'
    return
  }
  const qty = Number.parseInt(lineQty.value, 10)
  if (!Number.isFinite(qty) || qty <= 0) {
    lineError.value = 'Quantity must be a positive integer.'
    return
  }
  const cents = parseMoneyToCents(lineUnitPrice.value)
  if (cents === null || cents < 0) {
    lineError.value = 'Enter a valid unit price (e.g. 125.00).'
    return
  }

  busy.value = true
  try {
    await props.api.addLine(props.name, { description: desc, quantity: qty, unitPriceCents: cents })
    lineDesc.value = ''
    lineQty.value = '1'
    lineUnitPrice.value = ''
    await load()
    toast('ok', 'Line item added.')
  } catch (err) {
    lineError.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function removeLine(id: string): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    await props.api.deleteLine(props.name, id)
    await load()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function issueInvoice(): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    await props.api.issue(props.name)
    await load()
    toast('ok', 'Invoice issued. Line items are now frozen.')
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

function openPaymentModal(): void {
  paymentError.value = ''
  const bal = detail.value?.totals.balanceDueCents ?? 0
  paymentAmount.value = `${Math.floor(bal / 100)}.${String(bal % 100).padStart(2, '0')}`
  paymentMethod.value = 'ach'
  paymentRef.value = ''
  paymentNote.value = ''
  paymentDate.value = new Date().toISOString().slice(0, 10)
  paymentOpen.value = true
}

async function submitPayment(): Promise<void> {
  paymentError.value = ''
  const cents = parseMoneyToCents(paymentAmount.value)
  if (cents === null || cents <= 0) {
    paymentError.value = 'Enter a positive payment amount (e.g. 500.00).'
    return
  }
  const balance = detail.value?.totals.balanceDueCents ?? 0
  if (cents > balance) {
    paymentError.value = `Amount exceeds balance due (${formatCents(balance, currency.value)}).`
    return
  }
  busy.value = true
  try {
    await props.api.recordPayment(props.name, {
      amountCents: cents,
      method: paymentMethod.value,
      reference: paymentRef.value.trim() || undefined,
      note: paymentNote.value.trim() || undefined,
      paidAt: paymentDate.value.trim() || undefined,
    })
    paymentOpen.value = false
    await load()
    toast('ok', `Payment recorded: ${formatCents(cents, currency.value)} via ${METHOD_LABELS[paymentMethod.value]}.`)
  } catch (err) {
    paymentError.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

function openVoidModal(): void {
  voidError.value = ''
  voidReason.value = ''
  voidOpen.value = true
}

async function submitVoid(): Promise<void> {
  voidError.value = ''
  const reason = voidReason.value.trim()
  if (!reason) {
    voidError.value = 'A reason is required to void an invoice.'
    return
  }
  busy.value = true
  try {
    await props.api.voidInvoice(props.name, { reason })
    voidOpen.value = false
    await load()
    toast('ok', 'Invoice voided.')
  } catch (err) {
    voidError.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

function openStatementModal(): void {
  if (!detail.value) return
  const num = detail.value.invoice.spec?.invoiceNumber || props.name
  statementTitle.value = `Account Statement: ${customerDisplayName.value} — ${num}`
  statementNotes.value = ''
  statementIncludeAll.value = true
  statementError.value = ''
  statementResult.value = null
  sessionResult.value = null
  copied.value = false
  statementOpen.value = true
}

async function submitStatement(): Promise<void> {
  statementBusy.value = true
  statementError.value = ''
  sessionResult.value = null
  try {
    const res = await props.api.publishStatementDoc(props.name, {
      title: statementTitle.value.trim() || undefined,
      notes: statementNotes.value.trim() || undefined,
      includeCustomerInvoices: statementIncludeAll.value,
    })
    statementResult.value = res
    if (res.available) {
      toast('ok', `Statement published to Worksuite (${res.document}).`)
      await load()
    }
  } catch (err) {
    statementError.value = errorMessage(err)
  } finally {
    statementBusy.value = false
  }
}

async function publishWithSession(): Promise<void> {
  if (!statementResult.value) return
  sessionPublishing.value = true
  sessionResult.value = null
  try {
    const res = await publishWorksuiteDocWithUserSession(props.ctx, {
      name: slugifyName(`statement-${props.name}-${Date.now().toString(36).slice(-4)}`),
      title: statementResult.value.title,
      markdown: statementResult.value.previewMarkdown,
      libraryName: statementResult.value.library || 'default',
    })
    if (res.ok) {
      sessionResult.value = {
        ok: true,
        message: `Published to Worksuite with your session (${res.documentRef || 'document created'}).`,
        documentRef: res.documentRef,
      }
      toast('ok', 'Statement published with your session.')
    } else {
      sessionResult.value = {
        ok: false,
        message: res.message || `Worksuite returned HTTP ${res.status}. You can still copy or download the Markdown below.`,
      }
    }
  } finally {
    sessionPublishing.value = false
  }
}

async function copyPreview(): Promise<void> {
  if (!statementResult.value?.previewMarkdown) return
  const ok = await copyText(statementResult.value.previewMarkdown)
  if (ok) {
    copied.value = true
    toast('ok', 'Statement Markdown copied.')
    setTimeout(() => { copied.value = false }, 2000)
  }
}

function downloadPreview(): void {
  if (!statementResult.value?.previewMarkdown) return
  triggerMarkdownDownload(`statement-${props.name}.md`, statementResult.value.previewMarkdown)
}

async function deleteInvoice(): Promise<void> {
  if (!detail.value) return
  const ok = await confirmDialog({
    title: `Delete ${detail.value.invoice.spec?.invoiceNumber || props.name}?`,
    message: 'This permanently deletes the invoice and removes its line items and payment ledger rows.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  busy.value = true
  try {
    await props.api.deleteInvoice(props.name, detail.value.invoice.metadata.uid)
    toast('ok', 'Invoice deleted.')
    props.go('invoices', undefined, { replace: true })
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function exportSingleCsv(): Promise<void> {
  try {
    const csv = await props.api.exportCsv(props.name)
    triggerCsvDownload(`${props.name}.csv`, csv)
  } catch (err) {
    toast('error', `Export failed: ${errorMessage(err)}`)
  }
}

function openCopilotForInvoice(): void {
  if (!detail.value) return
  emit('open-copilot', {
    title: detail.value.invoice.spec?.invoiceNumber || props.name,
    invoiceNumber: detail.value.invoice.spec?.invoiceNumber || props.name,
    customerName: customerDisplayName.value,
  })
}

function printDocument(): void {
  window.print()
}

onMounted(load)
</script>

<template>
  <div class="iv-header iv-no-print">
    <a class="k-btn k-btn--text" :href="href('invoices')" @click="go('invoices', $event)">
      <ArrowLeft :size="15" />
      Back to Invoices
    </a>
    <div v-if="detail" class="iv-header-actions">
      <button class="k-btn k-btn--ghost" type="button" @click="openCopilotForInvoice">
        <Sparkles :size="14" />
        Collections Copilot
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="openStatementModal">
        <FileText :size="14" />
        Publish Statement
      </button>
      <button
        v-if="isDraft"
        class="k-btn k-btn--primary"
        type="button"
        :disabled="busy || detail.lineItems.length === 0"
        @click="issueInvoice"
      >
        <Send :size="14" />
        Issue Invoice
      </button>
      <button
        v-if="isOpen"
        class="k-btn k-btn--primary"
        type="button"
        :disabled="busy"
        @click="openPaymentModal"
      >
        <CreditCard :size="14" />
        Record Payment
      </button>
      <button class="k-btn k-btn--ghost" type="button" @click="printDocument">
        <Printer :size="14" />
        Print
      </button>
      <button class="k-btn k-btn--ghost" type="button" @click="exportSingleCsv">
        <Download :size="14" />
        CSV
      </button>
      <button v-if="canVoid" class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="openVoidModal">
        <Ban :size="14" />
        Void
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="busy" @click="deleteInvoice">
        <Trash2 :size="14" />
        Delete
      </button>
    </div>
  </div>

  <div v-if="cited && cited.name === name" class="iv-notice iv-no-print">
    <span>Opened from assistant citation.</span>
    <button class="k-btn k-btn--text" type="button" aria-label="Dismiss" @click="emit('dismiss-cited')">
      <X :size="13" />
    </button>
  </div>

  <div v-if="error" class="iv-notice iv-notice--error iv-no-print" role="alert">
    <AlertTriangle :size="15" />
    <span>{{ error }}</span>
  </div>

  <div v-if="loading && !detail" class="iv-card">
    <div class="iv-empty"><p class="iv-empty-text">Loading invoice…</p></div>
  </div>

  <template v-else-if="detail">
    <section v-if="matchedCRM || matchedAgreements.length > 0 || existingStatementDoc" class="iv-context-grid iv-no-print">
      <div v-if="matchedCRM" class="iv-context-card">
        <div class="iv-context-card__head">
          <div class="iv-context-card__title">
            <Building2 :size="15" class="iv-context-card__icon" />
            <span>CRM Account</span>
          </div>
          <a
            v-if="externalHref('crm', `accounts/${matchedCRM.account.metadata.name}`)"
            class="iv-context-link"
            :href="externalHref('crm', `accounts/${matchedCRM.account.metadata.name}`)"
            @click="goExternal('crm', `accounts/${matchedCRM.account.metadata.name}`, $event)"
          >
            Open in CRM
            <ExternalLink :size="12" />
          </a>
        </div>
        <div class="iv-context-card__body">
          <div class="iv-context-name">{{ matchedCRM.account.spec?.displayName || matchedCRM.account.metadata.name }}</div>
          <div class="iv-context-meta">
            <span v-if="matchedCRM.account.spec?.tier" class="iv-pill iv-pill--sky">{{ matchedCRM.account.spec.tier }}</span>
            <span class="iv-tabular">ARR <strong>{{ formatArrDollars(matchedCRM.account.spec?.arrCents) }}</strong></span>
            <span v-if="matchedCRM.account.spec?.healthScore !== undefined" class="iv-tabular">
              Health {{ matchedCRM.account.spec.healthScore }}
            </span>
            <span v-if="matchedCRM.openPipelineCents > 0" class="iv-tabular">
              Pipeline {{ formatArrDollars(matchedCRM.openPipelineCents) }}
            </span>
          </div>
        </div>
      </div>

      <div v-if="matchedAgreements.length > 0" class="iv-context-card">
        <div class="iv-context-card__head">
          <div class="iv-context-card__title">
            <FileSignature :size="15" class="iv-context-card__icon" />
            <span>Active Agreements ({{ matchedAgreements.length }})</span>
          </div>
        </div>
        <div class="iv-agreement-list">
          <a
            v-for="ag in matchedAgreements.slice(0, 3)"
            :key="ag.metadata.name"
            class="iv-agreement-row"
            :href="externalHref('contracts', `agreements/${ag.metadata.name}`)"
            @click="goExternal('contracts', `agreements/${ag.metadata.name}`, $event)"
          >
            <div class="iv-agreement-info">
              <span class="iv-agreement-title">{{ ag.spec?.title || ag.metadata.name }}</span>
              <span class="iv-muted iv-tabular" style="font-size: 11px;">
                {{ ag.spec?.category || 'Agreement' }}
                <template v-if="ag.spec?.valueCents"> · {{ formatCents(ag.spec.valueCents, ag.spec.currency || 'USD') }}</template>
                <template v-if="ag.spec?.expiresAt"> · Exp {{ formatShortDate(ag.spec.expiresAt) }}</template>
              </span>
            </div>
            <span :class="contractBadgeClass(ag.spec?.state)">{{ contractStateLabel(ag.spec?.state) }}</span>
          </a>
        </div>
      </div>

      <div v-if="existingStatementDoc" class="iv-context-card">
        <div class="iv-context-card__head">
          <div class="iv-context-card__title">
            <CheckCircle2 :size="15" class="iv-context-card__icon--ok" />
            <span>Worksuite Statement</span>
          </div>
          <a
            v-if="worksuiteAvailable && externalHref('worksuite', `documents/${existingStatementDoc}`)"
            class="iv-context-link"
            :href="externalHref('worksuite', `documents/${existingStatementDoc}`)"
            @click="goExternal('worksuite', `documents/${existingStatementDoc}`, $event)"
          >
            Open Document
            <ExternalLink :size="12" />
          </a>
        </div>
        <div class="iv-context-card__body">
          <div class="iv-context-name">{{ existingStatementTitle }}</div>
          <div class="iv-muted" style="font-size: 12px; font-family: monospace;">{{ existingStatementDoc }}</div>
        </div>
      </div>
    </section>

    <article class="iv-doc-card">
      <header class="iv-doc-head">
        <div>
          <div class="iv-doc-block-label">Wholesale Invoice</div>
          <h1 class="iv-doc-number">{{ detail.invoice.spec?.invoiceNumber || detail.invoice.metadata.name }}</h1>
          <div v-if="detail.invoice.spec?.voidReason" class="iv-notice iv-notice--warning" style="margin-top: 8px;">
            <Ban :size="14" />
            <span>Voided: {{ detail.invoice.spec.voidReason }}</span>
          </div>
        </div>
        <div style="display: flex; align-items: center; gap: 8px;">
          <span v-if="detail.overdue" class="iv-pill iv-pill--danger">
            {{ detail.daysPastDue }}d overdue ({{ BUCKET_LABELS[detail.agingBucket] }})
          </span>
          <span :class="stateBadgeClass(state)">{{ STATE_LABELS[state] }}</span>
        </div>
      </header>

      <div class="iv-doc-meta">
        <div>
          <div class="iv-doc-block-label">Bill To</div>
          <div class="iv-doc-customer-name">{{ customerDisplayName }}</div>
          <div v-if="detail.customer?.spec?.companyAddress" class="iv-doc-lines">
            {{ detail.customer.spec.companyAddress }}
          </div>
          <div v-if="detail.customer?.spec?.billingEmail" class="iv-doc-lines">
            {{ detail.customer.spec.billingEmail }}
          </div>
          <div v-if="detail.customer?.spec?.taxId" class="iv-doc-lines">
            Tax ID: {{ detail.customer.spec.taxId }}
          </div>
        </div>

        <div>
          <div class="iv-doc-block-label">Invoice Details</div>
          <dl class="iv-facts">
            <dt>Issued Date</dt>
            <dd>{{ formatShortDate(detail.invoice.spec?.issuedAt) }}</dd>
            <dt>Due Date</dt>
            <dd>{{ formatShortDate(detail.invoice.spec?.dueAt) }}</dd>
            <dt>Payment Terms</dt>
            <dd>Net {{ detail.customer?.spec?.paymentTermsDays ?? 30 }} days</dd>
            <dt>Currency</dt>
            <dd>{{ currency }}</dd>
            <dt>Tax Rate</dt>
            <dd>{{ formatBps(detail.invoice.spec?.taxRateBps) }}</dd>
          </dl>
        </div>
      </div>

      <section class="iv-card">
        <div class="iv-card-header">
          <h2 class="iv-card-title">Line Items</h2>
          <span class="iv-muted" style="font-size: 12px;">
            {{ pluralize(detail.lineItems.length, 'item') }}
            <template v-if="!isDraft"> · Locked</template>
          </span>
        </div>

        <div class="iv-table-wrap">
          <table class="k-table">
            <colgroup>
              <col style="width: 48%" />
              <col style="width: 10%" />
              <col style="width: 16%" />
              <col style="width: 16%" />
              <col v-if="isDraft" style="width: 96px" />
            </colgroup>
            <thead>
              <tr>
                <th>Description</th>
                <th class="iv-num">Qty</th>
                <th class="iv-num">Unit Price</th>
                <th class="iv-num">Amount</th>
                <th v-if="isDraft" class="iv-num iv-no-print">Action</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="detail.lineItems.length === 0">
                <td :colspan="isDraft ? 5 : 4" class="iv-muted" style="text-align: center; padding: 20px;">
                  No line items yet. Add at least one line item before issuing this invoice.
                </td>
              </tr>
              <tr v-for="line in detail.lineItems" :key="line.id">
                <td>{{ line.description }}</td>
                <td class="iv-num">{{ line.quantity }}</td>
                <td class="iv-num">{{ formatCents(line.unitPriceCents, currency) }}</td>
                <td class="iv-num iv-strong">{{ formatCents(line.amountCents, currency) }}</td>
                <td v-if="isDraft" class="iv-actions-cell iv-no-print">
                  <button
                    class="k-btn k-btn--text"
                    type="button"
                    :disabled="busy"
                    aria-label="Remove line item"
                    @click="removeLine(line.id)"
                  >
                    <Trash2 :size="14" />
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-if="isDraft" class="iv-tinted-box iv-no-print" style="border-radius: 0; border-left: 0; border-right: 0; border-bottom: 0;">
          <div v-if="lineError" class="iv-notice iv-notice--error iv-mb-12" role="alert">
            <AlertTriangle :size="14" />
            <span>{{ lineError }}</span>
          </div>
          <form class="iv-add-line-form" @submit.prevent="addLine">
            <label class="iv-field">
              <span class="iv-field-label">Description</span>
              <input v-model="lineDesc" class="k-input" type="text" placeholder="Wholesale item or service…" required />
            </label>
            <label class="iv-field">
              <span class="iv-field-label">Qty</span>
              <input v-model="lineQty" class="k-input" type="number" min="1" step="1" required />
            </label>
            <label class="iv-field">
              <span class="iv-field-label">Unit Price ({{ currency }})</span>
              <input v-model="lineUnitPrice" class="k-input" type="text" inputmode="decimal" placeholder="125.00" required />
            </label>
            <button class="k-btn k-btn--primary" type="submit" :disabled="busy">
              <Plus :size="14" />
              Add Line
            </button>
          </form>
        </div>
      </section>

      <div class="iv-doc-footer">
        <div style="display: flex; flex-direction: column; gap: 14px;">
          <div v-if="detail.invoice.spec?.notes">
            <div class="iv-doc-block-label">Notes</div>
            <div class="iv-doc-lines">{{ detail.invoice.spec.notes }}</div>
          </div>
          <div v-if="detail.invoice.spec?.paymentInstructions">
            <div class="iv-doc-block-label">Payment Instructions</div>
            <div class="iv-doc-lines">{{ detail.invoice.spec.paymentInstructions }}</div>
          </div>
        </div>

        <div class="iv-totals">
          <div class="iv-total-row">
            <span>Subtotal</span>
            <span>{{ formatCents(detail.totals.subtotalCents, currency) }}</span>
          </div>
          <div class="iv-total-row">
            <span>Tax ({{ formatBps(detail.invoice.spec?.taxRateBps) }})</span>
            <span>{{ formatCents(detail.totals.taxCents, currency) }}</span>
          </div>
          <div class="iv-total-row iv-total-row--strong">
            <span>Total</span>
            <span>{{ formatCents(detail.totals.totalCents, currency) }}</span>
          </div>
          <div class="iv-total-row">
            <span>Paid</span>
            <span>{{ formatCents(detail.totals.paidCents, currency) }}</span>
          </div>
          <div class="iv-total-row iv-total-row--balance">
            <span>Balance Due</span>
            <span>{{ formatCents(detail.totals.balanceDueCents, currency) }}</span>
          </div>
        </div>
      </div>
    </article>

    <section class="iv-card iv-no-print">
      <div class="iv-card-header">
        <h2 class="iv-card-title">Payments History</h2>
        <span class="iv-muted" style="font-size: 12px;">{{ pluralize(detail.payments.length, 'payment') }}</span>
      </div>
      <div class="iv-table-wrap">
        <table class="k-table">
          <colgroup>
            <col style="width: 14%" />
            <col style="width: 12%" />
            <col style="width: 22%" />
            <col style="width: 26%" />
            <col style="width: 14%" />
            <col style="width: 12%" />
          </colgroup>
          <thead>
            <tr>
              <th>Paid Date</th>
              <th>Method</th>
              <th>Reference</th>
              <th>Note</th>
              <th>Recorded By</th>
              <th class="iv-num">Amount</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="detail.payments.length === 0">
              <td colspan="6" class="iv-muted" style="text-align: center; padding: 20px;">
                No payments recorded against this invoice yet.
              </td>
            </tr>
            <tr v-for="p in detail.payments" :key="p.id">
              <td class="iv-tabular">{{ formatShortDate(p.paidAt) }}</td>
              <td><span class="iv-pill iv-pill--neutral">{{ METHOD_LABELS[p.method] || p.method }}</span></td>
              <td class="iv-ellipsis">{{ p.reference || '—' }}</td>
              <td class="iv-ellipsis">{{ p.note || '—' }}</td>
              <td class="iv-ellipsis iv-muted">{{ p.recordedBy || '—' }}</td>
              <td class="iv-num iv-strong">{{ formatCents(p.amountCents, currency) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <ModalDialog
      :open="statementOpen"
      title="Publish Account Statement → Worksuite"
      description="Create a structured Markdown statement document inside Worksuite's document library."
      panel-class="iv-modal-panel"
      size="lg"
      :busy="statementBusy || sessionPublishing"
      @close="statementOpen = false"
    >
      <div v-if="statementError" class="iv-notice iv-notice--error iv-mb-12" role="alert">
        <AlertTriangle :size="14" />
        <span>{{ statementError }}</span>
      </div>

      <form v-if="!statementResult" @submit.prevent="submitStatement">
        <div class="iv-form-grid">
          <label class="iv-field iv-field--full">
            <span class="iv-field-label">Document Title</span>
            <input v-model="statementTitle" class="k-input" type="text" required />
          </label>
          <label class="iv-field iv-field--full">
            <span class="iv-field-label">Optional Account Note</span>
            <textarea v-model="statementNotes" class="k-input" rows="2" placeholder="Reminder or remittance note included at the top of the statement…" />
          </label>
          <label class="iv-field iv-field--full iv-checkbox-row">
            <input v-model="statementIncludeAll" type="checkbox" />
            <span class="iv-field-label">Include customer's full open invoice summary</span>
          </label>
        </div>
        <div class="iv-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="statementBusy" @click="statementOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="statementBusy">
            <FileText :size="14" />
            {{ statementBusy ? 'Publishing…' : 'Publish Statement' }}
          </button>
        </div>
      </form>

      <div v-else class="iv-statement-result">
        <div v-if="statementResult.available" class="iv-notice iv-notice--success">
          <CheckCircle2 :size="15" />
          <span>Published to Worksuite library <strong>{{ statementResult.library }}</strong> as <strong>{{ statementResult.document }}</strong>.</span>
        </div>

        <template v-else>
          <div v-if="!sessionResult?.ok" class="iv-notice iv-notice--warning">
            <AlertTriangle :size="15" />
            <span>Worksuite unavailable via add-on backend: {{ statementResult.reason || 'not bound in this workspace' }}</span>
          </div>

          <div v-if="sessionResult" class="iv-notice" :class="sessionResult.ok ? 'iv-notice--success' : 'iv-notice--error'">
            <CheckCircle2 v-if="sessionResult.ok" :size="15" />
            <AlertTriangle v-else :size="15" />
            <span>{{ sessionResult.message }}</span>
          </div>

          <div class="iv-fallback-actions">
            <button
              v-if="!sessionResult?.ok"
              class="k-btn k-btn--primary"
              type="button"
              :disabled="sessionPublishing"
              @click="publishWithSession"
            >
              <Send :size="14" />
              {{ sessionPublishing ? 'Publishing…' : 'Publish with your session' }}
            </button>
            <button class="k-btn k-btn--ghost" type="button" @click="copyPreview">
              <Check v-if="copied" :size="14" />
              <Copy v-else :size="14" />
              {{ copied ? 'Copied' : 'Copy Markdown' }}
            </button>
            <button class="k-btn k-btn--ghost" type="button" @click="downloadPreview">
              <Download :size="14" />
              Download .md
            </button>
          </div>
        </template>

        <div class="iv-md-preview-wrap">
          <div class="iv-md-preview-label">Statement Markdown Preview</div>
          <pre class="iv-md-preview">{{ statementResult.previewMarkdown }}</pre>
        </div>

        <div class="iv-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" @click="statementResult = null">Edit Options</button>
          <button class="k-btn k-btn--primary" type="button" @click="statementOpen = false">Done</button>
        </div>
      </div>
    </ModalDialog>

    <ModalDialog
      :open="paymentOpen"
      title="Record Payment"
      :description="`Balance due: ${formatCents(detail.totals.balanceDueCents, currency)}. Overpayments are rejected.`"
      panel-class="iv-modal-panel"
      :busy="busy"
      @close="paymentOpen = false"
    >
      <div v-if="paymentError" class="iv-notice iv-notice--error iv-mb-12" role="alert">
        <AlertTriangle :size="14" />
        <span>{{ paymentError }}</span>
      </div>
      <form @submit.prevent="submitPayment">
        <div class="iv-form-grid">
          <label class="iv-field">
            <span class="iv-field-label">Amount ({{ currency }})</span>
            <input v-model="paymentAmount" class="k-input" type="text" inputmode="decimal" required />
          </label>
          <div class="iv-field">
            <span class="iv-field-label">Method</span>
            <FormSelect v-model="paymentMethod" :options="methodOptions" />
          </div>
          <label class="iv-field">
            <span class="iv-field-label">Payment Date</span>
            <input v-model="paymentDate" class="k-input" type="date" />
          </label>
          <label class="iv-field">
            <span class="iv-field-label">Reference</span>
            <input v-model="paymentRef" class="k-input" type="text" placeholder="ACH-2026-..." />
          </label>
          <label class="iv-field iv-field--full">
            <span class="iv-field-label">Note</span>
            <input v-model="paymentNote" class="k-input" type="text" placeholder="Optional remittance note" />
          </label>
        </div>
        <div class="iv-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="paymentOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="busy">
            {{ busy ? 'Recording…' : 'Record Payment' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <ModalDialog
      :open="voidOpen"
      title="Void Invoice"
      description="Voiding permanently removes this invoice from open receivables."
      panel-class="iv-modal-panel"
      :busy="busy"
      danger
      @close="voidOpen = false"
    >
      <div v-if="voidError" class="iv-notice iv-notice--error iv-mb-12" role="alert">
        <AlertTriangle :size="14" />
        <span>{{ voidError }}</span>
      </div>
      <form @submit.prevent="submitVoid">
        <label class="iv-field">
          <span class="iv-field-label">Void Reason</span>
          <textarea v-model="voidReason" class="k-input" rows="3" placeholder="Explain why this invoice is being voided…" required />
        </label>
        <div class="iv-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="voidOpen = false">Cancel</button>
          <button class="k-btn k-btn--danger-solid" type="submit" :disabled="busy">
            {{ busy ? 'Voiding…' : 'Void Invoice' }}
          </button>
        </div>
      </form>
    </ModalDialog>
  </template>
</template>
