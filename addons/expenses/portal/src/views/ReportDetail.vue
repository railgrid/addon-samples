<script setup lang="ts">
import { confirmDialog } from '@portal/portalkit/confirm'
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { useToast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import {
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  CheckSquare,
  Download,
  ExternalLink,
  FileText,
  Plus,
  Send,
  ShieldAlert,
  Trash2,
  Wallet,
  XCircle,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  DEFAULT_CATEGORIES,
  auditActionLabel,
  formatDateTime,
  formatMoney,
  formatShortDate,
  parseAmountToCents,
  pluralize,
  reportState,
  stateLabel,
  stateTone,
  todayISO,
  type AuditEntry,
  type AuditPacketResult,
  type ExpenseItem,
  type ExpensePolicy,
  type ExpenseReport,
  type IntegrationsResponse,
  type ReportState,
} from '../addon'
import { errorMessage, type ExpensesAPI } from '../api'
import AuditPacketModal from '../components/AuditPacketModal.vue'
import type { AssistantEvent, ExpensesContext } from '../context'
import {
  matchApprovalsForReport,
  matchVendorForMerchant,
  matchVendorsForItems,
  vendorRiskTone,
  type CompanionApproval,
  type CompanionResult,
  type CompanionVendor,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: ExpensesAPI
  ctx: ExpensesContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
  integrations: IntegrationsResponse | null
  approvals: CompanionResult<CompanionApproval> | null
  vendors: CompanionResult<CompanionVendor> | null
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()
const { toast } = useToast({ source: 'expenses' })

const loading = ref(true)
const error = ref('')
const busy = ref(false)

const report = ref<ExpenseReport | null>(null)
const policy = ref<ExpensePolicy | null>(null)
const items = ref<ExpenseItem[]>([])
const audit = ref<AuditEntry[]>([])

// Add line item form
const merchant = ref('')
const category = ref('Travel')
const amountText = ref('')
const incurredOn = ref(todayISO())
const receiptRef = ref('')
const memo = ref('')
const reimbursable = ref(true)
const itemError = ref('')
const addingItem = ref(false)

// Reject modal
const rejectOpen = ref(false)
const rejectReason = ref('')
const rejectError = ref('')

// Worksuite Audit Packet modal
const auditModalOpen = ref(false)
const auditPacketBusy = ref(false)
const auditPacketError = ref('')
const auditPacketResult = ref<AuditPacketResult | null>(null)

const linkedApprovals = computed(() => {
  if (!report.value || !props.approvals?.available) return []
  return matchApprovalsForReport(props.approvals.items, report.value, totalCents.value)
})

const linkedVendors = computed(() => {
  if (!props.vendors?.available) return []
  return matchVendorsForItems(props.vendors.items, items.value)
})

function merchantVendor(merchantName: string): CompanionVendor | null {
  if (!props.vendors?.available) return null
  return matchVendorForMerchant(props.vendors.items, merchantName)
}

function companionHref(addon: string, path: string): string | undefined {
  return addonTargetHref(props.ctx, { addon, path })
}

function openCompanion(addon: string, path: string, event: MouseEvent): void {
  if (!isPlainClick(event)) return
  if (typeof props.ctx.navigateTo === 'function') {
    event.preventDefault()
    props.ctx.navigateTo({ addon, path })
  }
}

async function onPublishAuditPacket(): Promise<void> {
  auditModalOpen.value = true
  auditPacketBusy.value = true
  auditPacketError.value = ''
  auditPacketResult.value = null
  try {
    auditPacketResult.value = await props.api.publishAuditPacket(props.name, {})
    if (auditPacketResult.value.available) {
      toast('ok', `Audit packet published: ${auditPacketResult.value.documentName}`)
      await load()
    }
  } catch (err) {
    auditPacketError.value = errorMessage(err)
  } finally {
    auditPacketBusy.value = false
  }
}

async function onSessionAuditPublished(docName: string): Promise<void> {
  toast('ok', `Audit packet published to Worksuite: ${docName}`)
  await load()
}

const state = computed<ReportState>(() => (report.value ? reportState(report.value) : 'draft'))
const canEditItems = computed(() => state.value === 'draft' || state.value === 'rejected')
const canSubmit = computed(() => (state.value === 'draft' || state.value === 'rejected') && items.value.length > 0)
const canApprove = computed(() => state.value === 'submitted')
const canReject = computed(() => state.value === 'submitted')
const canReimburse = computed(() => state.value === 'approved')

const categoryOptions = computed<FormSelectOption[]>(() => {
  const fromPolicy = policy.value?.spec?.categories?.length ? policy.value.spec.categories : []
  const merged = [...new Set([...fromPolicy, ...DEFAULT_CATEGORIES])]
  return merged.map(c => ({ value: c, label: c }))
})

const totalCents = computed(() =>
  items.value.length > 0
    ? items.value.reduce((acc, it) => acc + it.amountCents, 0)
    : (report.value?.status?.totalCents ?? 0),
)

const reimbursableCents = computed(() =>
  items.value.length > 0
    ? items.value.filter(it => it.reimbursable).reduce((acc, it) => acc + it.amountCents, 0)
    : (report.value?.status?.reimbursableCents ?? 0),
)

const violationCount = computed(() =>
  items.value.length > 0
    ? items.value.filter(it => !!it.policyViolation).length
    : (report.value?.status?.policyViolationCount ?? 0),
)

const stepperSteps: Array<{ key: ReportState; label: string }> = [
  { key: 'draft', label: 'Draft' },
  { key: 'submitted', label: 'Submitted' },
  { key: 'approved', label: 'Approved' },
  { key: 'reimbursed', label: 'Reimbursed' },
]

function stepClass(stepKey: ReportState): string {
  const order: ReportState[] = ['draft', 'submitted', 'approved', 'reimbursed']
  if (state.value === 'rejected') {
    if (stepKey === 'draft') return 'ex-step--done'
    if (stepKey === 'submitted') return 'ex-step--rejected'
    return ''
  }
  const curIdx = order.indexOf(state.value)
  const stepIdx = order.indexOf(stepKey)
  if (stepIdx < curIdx || state.value === 'reimbursed') return 'ex-step--done'
  if (stepIdx === curIdx) return 'ex-step--active'
  return ''
}

async function load(): Promise<void> {
  error.value = ''
  try {
    const rep = await props.api.getReport(props.name)
    report.value = rep
    const uid = rep.metadata.uid ?? ''
    const [itemsRes, sumRes, pol] = await Promise.all([
      uid ? props.api.items({ reportUID: uid, limit: 500 }) : Promise.resolve({ items: [] }),
      uid ? props.api.summary(uid).catch(() => null) : Promise.resolve(null),
      rep.spec?.policyRef ? props.api.getPolicy(rep.spec.policyRef).catch(() => null) : Promise.resolve(null),
    ])
    items.value = itemsRes.items
    audit.value = sumRes?.auditTrail ?? []
    policy.value = pol
    if (pol?.spec?.categories?.length && !pol.spec.categories.includes(category.value)) {
      category.value = pol.spec.categories[0]
    }
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)
useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.watchReports(props.name)] }),
  () => { void load() },
)

async function addLineItem(): Promise<void> {
  if (!report.value) return
  itemError.value = ''
  const cents = parseAmountToCents(amountText.value)
  if (!merchant.value.trim()) {
    itemError.value = 'Merchant is required.'
    return
  }
  if (cents === null || cents <= 0) {
    itemError.value = 'Enter a positive amount (e.g. 42.50).'
    return
  }
  addingItem.value = true
  try {
    const res = await props.api.addItem(props.name, {
      merchant: merchant.value.trim(),
      category: category.value,
      amountCents: cents,
      currency: report.value.spec?.currency || 'USD',
      incurredOn: incurredOn.value,
      receiptRef: receiptRef.value.trim(),
      memo: memo.value.trim(),
      reimbursable: reimbursable.value,
    })
    merchant.value = ''
    amountText.value = ''
    receiptRef.value = ''
    memo.value = ''
    reimbursable.value = true
    if (res.item.policyViolation) {
      toast('warning', `Item added with policy flag: ${res.item.policyViolation}`)
    } else {
      toast('ok', `Line item added: ${res.item.merchant} (${formatMoney(res.item.amountCents, res.item.currency)})`)
    }
    await load()
  } catch (err) {
    itemError.value = errorMessage(err)
  } finally {
    addingItem.value = false
  }
}

async function removeLineItem(item: ExpenseItem): Promise<void> {
  const ok = await confirmDialog({
    title: 'Remove line item?',
    message: `Remove ${item.merchant} (${formatMoney(item.amountCents, item.currency)}) from this report?`,
    confirmLabel: 'Remove',
    danger: true,
  })
  if (!ok) return
  busy.value = true
  try {
    await props.api.deleteItem(props.name, item.id)
    toast('ok', `Line item removed: ${item.merchant}`)
    await load()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function onSubmit(): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    const res = await props.api.submitReport(props.name, 'Submitted from console')
    toast(
      'ok',
      res.autoApproved
        ? 'Report auto-approved under policy limit with zero violations.'
        : 'Report submitted for approver review.',
    )
    await load()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function onApprove(): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    await props.api.approveReport(props.name, 'Approved in console')
    toast('ok', `Report approved: ${report.value?.spec?.title || props.name}`)
    await load()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function onConfirmReject(): Promise<void> {
  if (!rejectReason.value.trim()) {
    rejectError.value = 'Provide a rejection reason.'
    return
  }
  busy.value = true
  rejectError.value = ''
  try {
    await props.api.rejectReport(props.name, rejectReason.value.trim())
    rejectOpen.value = false
    rejectReason.value = ''
    toast('warning', 'Report rejected and returned for edits.')
    await load()
  } catch (err) {
    rejectError.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function onReimburse(): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    await props.api.reimburseReport(props.name, 'Reimbursed from console')
    toast('ok', `Report reimbursed: ${formatMoney(reimbursableCents.value, report.value?.spec?.currency)} marked settled.`)
    await load()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function onExportCSV(): Promise<void> {
  if (!report.value?.metadata.uid) return
  try {
    const csv = await props.api.exportCSV(report.value.metadata.uid)
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${props.name}-ledger.csv`
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
    toast('ok', `CSV exported: ${props.name}-ledger.csv`)
  } catch (err) {
    error.value = errorMessage(err)
  }
}

async function onDeleteReport(): Promise<void> {
  if (!report.value) return
  const ok = await confirmDialog({
    title: 'Delete expense report?',
    message: `Delete "${report.value.spec?.title || props.name}" and all associated line items and audit history?`,
    confirmLabel: 'Delete Report',
    danger: true,
  })
  if (!ok) return
  busy.value = true
  try {
    await props.api.deleteReport(props.name, report.value.metadata.uid)
    toast('ok', `Report deleted: ${props.name}`)
    props.go('reports', undefined, { replace: true })
  } catch (err) {
    error.value = errorMessage(err)
    busy.value = false
  }
}

function dotClass(action: string): string {
  if (action === 'approved' || action === 'auto_approved' || action === 'reimbursed') return 'ex-timeline__dot--success'
  if (action === 'rejected' || action === 'item_deleted') return 'ex-timeline__dot--danger'
  return ''
}
</script>

<template>
  <div>
    <a class="ex-back-link" :href="href('reports')" @click="go('reports', $event)">
      <ArrowLeft :size="14" aria-hidden="true" />
      Back to Reports
    </a>
  </div>

  <div v-if="cited && cited.name === name" class="ex-card ex-card--tinted" role="status">
    <div class="ex-header">
      <span class="ex-subtitle">Opened from assistant reference: <strong>{{ cited.name }}</strong></span>
      <button type="button" class="k-btn k-btn--text" @click="emit('dismiss-cited')">Dismiss</button>
    </div>
  </div>

  <div v-if="error" class="ex-error" role="alert">{{ error }}</div>

  <div v-if="loading" class="ex-card ex-empty">
    <p class="ex-subtitle">Loading expense report…</p>
  </div>

  <template v-else-if="report">
    <header class="ex-header">
      <div class="ex-header__title-group">
        <div style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap">
          <h1 class="ex-title">{{ report.spec?.title || report.metadata.name }}</h1>
          <StatusBadge :status="stateLabel(state)" :tone="stateTone(state)" />
          <span v-if="violationCount > 0" class="ex-badge-flag">
            <AlertTriangle :size="12" aria-hidden="true" />
            {{ pluralize(violationCount, 'violation') }}
          </span>
        </div>
        <p class="ex-subtitle">
          {{ report.spec?.employeeEmail }} · {{ report.spec?.department || 'Unassigned' }} ·
          {{ pluralize(items.length, 'item') }} ·
          Total <strong>{{ formatMoney(totalCents, report.spec?.currency) }}</strong>
        </p>
      </div>

      <div class="ex-actions">
        <button type="button" class="k-btn k-btn--ghost" :disabled="busy" @click="onPublishAuditPacket">
          <FileText :size="14" aria-hidden="true" />
          Audit Packet
        </button>
        <button type="button" class="k-btn k-btn--ghost" :disabled="busy" @click="onExportCSV">
          <Download :size="14" aria-hidden="true" />
          Export CSV
        </button>
        <button
          v-if="canSubmit"
          type="button"
          class="k-btn k-btn--primary"
          :disabled="busy"
          @click="onSubmit"
        >
          <Send :size="14" aria-hidden="true" />
          Submit
        </button>
        <button
          v-if="canApprove"
          type="button"
          class="k-btn k-btn--primary"
          :disabled="busy"
          @click="onApprove"
        >
          <CheckCircle2 :size="14" aria-hidden="true" />
          Approve
        </button>
        <button
          v-if="canReject"
          type="button"
          class="k-btn k-btn--danger"
          :disabled="busy"
          @click="rejectOpen = true; rejectReason = ''; rejectError = ''"
        >
          <XCircle :size="14" aria-hidden="true" />
          Reject
        </button>
        <button
          v-if="canReimburse"
          type="button"
          class="k-btn k-btn--primary"
          :disabled="busy"
          @click="onReimburse"
        >
          <Wallet :size="14" aria-hidden="true" />
          Mark Reimbursed
        </button>
        <button type="button" class="k-btn k-btn--ghost" :disabled="busy" @click="onDeleteReport">
          <Trash2 :size="14" aria-hidden="true" />
          Delete
        </button>
      </div>
    </header>

    <section class="ex-stepper" aria-label="Approval workflow status">
      <div v-for="(s, idx) in stepperSteps" :key="s.key" class="ex-step" :class="stepClass(s.key)">
        <span class="ex-step__dot">{{ idx + 1 }}</span>
        <span>{{ state === 'rejected' && s.key === 'submitted' ? 'Rejected' : s.label }}</span>
      </div>
    </section>

    <div v-if="state === 'rejected' && report.spec?.rejectionReason" class="ex-error" role="alert">
      <strong>Rejection reason:</strong> {{ report.spec.rejectionReason }}
    </div>

    <section class="ex-card ex-card--padded">
      <dl class="ex-facts">
        <div>
          <dt>Total Amount</dt>
          <dd><strong>{{ formatMoney(totalCents, report.spec?.currency) }}</strong></dd>
        </div>
        <div>
          <dt>Reimbursable</dt>
          <dd>{{ formatMoney(reimbursableCents, report.spec?.currency) }}</dd>
        </div>
        <div>
          <dt>Policy</dt>
          <dd>{{ policy?.spec?.displayName || report.spec?.policyRef || 'None' }}</dd>
        </div>
        <div>
          <dt>Approved By</dt>
          <dd>{{ report.spec?.approvedBy || '—' }}</dd>
        </div>
        <div>
          <dt>Submitted</dt>
          <dd>{{ formatShortDate(report.spec?.submittedAt) }}</dd>
        </div>
        <div>
          <dt>Approved</dt>
          <dd>{{ formatShortDate(report.spec?.approvedAt) }}</dd>
        </div>
        <div>
          <dt>Reimbursed</dt>
          <dd>{{ formatShortDate(report.spec?.reimbursedAt) }}</dd>
        </div>
        <div>
          <dt>Currency</dt>
          <dd>{{ report.spec?.currency || 'USD' }}</dd>
        </div>
      </dl>
      <p v-if="report.spec?.notes" class="ex-subtitle" style="margin-top: 12px">{{ report.spec.notes }}</p>
    </section>

    <div class="ex-two-col">
      <div style="display: flex; flex-direction: column; gap: 16px">
        <section v-if="canEditItems" class="ex-card--tinted">
          <h2 class="ex-card__title" style="margin-bottom: 12px">Add Line Item</h2>
          <div v-if="itemError" class="ex-error" role="alert" style="margin-bottom: 10px">{{ itemError }}</div>
          <form class="ex-form-grid--3" @submit.prevent="addLineItem">
            <label class="ex-field">
              <span class="ex-label">Merchant</span>
              <input v-model="merchant" type="text" class="k-input" placeholder="Delta Air Lines" required />
            </label>
            <div class="ex-field">
              <span class="ex-label">Category</span>
              <FormSelect v-model="category" :options="categoryOptions" aria-label="Expense category" />
            </div>
            <label class="ex-field">
              <span class="ex-label">Amount ({{ report.spec?.currency || 'USD' }})</span>
              <input v-model="amountText" type="text" class="k-input" placeholder="142.50" required />
            </label>
            <label class="ex-field">
              <span class="ex-label">Incurred Date</span>
              <input v-model="incurredOn" type="date" class="k-input" />
            </label>
            <label class="ex-field">
              <span class="ex-label">Receipt Reference</span>
              <input v-model="receiptRef" type="text" class="k-input" placeholder="RCPT-1042" />
            </label>
            <label class="ex-field">
              <span class="ex-label">Memo</span>
              <input v-model="memo" type="text" class="k-input" placeholder="Short description" />
            </label>
            <div class="ex-field--full" style="display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px">
              <label class="ex-checkbox-row">
                <input v-model="reimbursable" type="checkbox" />
                Reimbursable expense
              </label>
              <button type="submit" class="k-btn k-btn--primary" :disabled="addingItem">
                <Plus :size="14" aria-hidden="true" />
                {{ addingItem ? 'Adding…' : 'Add Item' }}
              </button>
            </div>
          </form>
        </section>

        <section class="ex-card">
          <div class="ex-card__header">
            <h2 class="ex-card__title">Line Items Ledger</h2>
            <span class="ex-muted">{{ pluralize(items.length, 'item') }}</span>
          </div>
          <div v-if="items.length === 0" class="ex-empty">
            <p class="ex-subtitle">No line items recorded yet.</p>
          </div>
          <div v-else class="ex-table-wrap">
            <table class="k-table">
              <thead>
                <tr>
                  <th>Date</th>
                  <th>Merchant</th>
                  <th>Category</th>
                  <th>Receipt</th>
                  <th class="ex-num">Amount</th>
                  <th v-if="canEditItems" class="ex-num">Action</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="it in items" :key="it.id">
                  <td style="white-space: nowrap">{{ it.incurredOn }}</td>
                  <td>
                    <div class="ex-merchant-row">
                      <strong>{{ it.merchant }}</strong>
                      <span
                        v-if="merchantVendor(it.merchant)"
                        class="ex-vendor-chip"
                        :class="`ex-vendor-chip--${vendorRiskTone(merchantVendor(it.merchant)!.riskTier)}`"
                        :title="`Vendor risk score ${merchantVendor(it.merchant)!.riskScore}/100`"
                      >
                        {{ merchantVendor(it.merchant)!.riskTier.toUpperCase() }} RISK
                      </span>
                    </div>
                    <div v-if="it.memo" class="ex-muted">{{ it.memo }}</div>
                    <div v-if="!it.reimbursable" class="ex-muted">Non-reimbursable</div>
                    <div v-if="it.policyViolation" class="ex-violation-note">
                      <AlertTriangle :size="11" style="vertical-align: -1px" aria-hidden="true" />
                      {{ it.policyViolation }}
                    </div>
                  </td>
                  <td><span class="ex-tag">{{ it.category }}</span></td>
                  <td>
                    <span v-if="it.receiptRef" class="ex-muted">{{ it.receiptRef }}</span>
                    <span v-else class="ex-muted">Missing</span>
                  </td>
                  <td class="ex-num">
                    <strong>{{ formatMoney(it.amountCents, it.currency) }}</strong>
                  </td>
                  <td v-if="canEditItems" class="ex-num">
                    <button
                      type="button"
                      class="k-btn k-btn--text"
                      :disabled="busy"
                      @click="removeLineItem(it)"
                    >
                      Remove
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>

      <div class="ex-detail-aside">
        <section class="ex-card">
          <div class="ex-card__header">
            <h2 class="ex-card__title ex-title-icon">
              <CheckSquare :size="14" aria-hidden="true" />
              Linked Approvals
            </h2>
            <span class="ex-muted">{{ approvals?.available ? pluralize(linkedApprovals.length, 'match', 'matches') : 'Optional' }}</span>
          </div>
          <div v-if="!approvals?.available" class="ex-aside-empty">
            <p class="ex-muted">Connect the <strong>Approvals</strong> companion add-on to correlate governance sign-offs.</p>
          </div>
          <div v-else-if="linkedApprovals.length === 0" class="ex-aside-empty">
            <p class="ex-muted">No matching approval requests linked to this report.</p>
          </div>
          <ul v-else class="ex-link-list">
            <li v-for="ap in linkedApprovals" :key="ap.name" class="ex-link-item">
              <div class="ex-link-item__top">
                <a
                  class="ex-link"
                  :href="companionHref('approvals', `requests/${encodeURIComponent(ap.name)}`)"
                  @click="openCompanion('approvals', `requests/${encodeURIComponent(ap.name)}`, $event)"
                >
                  {{ ap.title }}
                  <ExternalLink :size="11" aria-hidden="true" />
                </a>
                <StatusBadge
                  :status="ap.state"
                  :tone="ap.state === 'approved' ? 'success' : ap.state === 'rejected' ? 'danger' : 'warning'"
                />
              </div>
              <div class="ex-muted">
                Stage {{ ap.currentStageIndex + 1 }}/{{ ap.stageCount }} · {{ ap.category }}
                <span v-if="ap.amountCents > 0"> · {{ formatMoney(ap.amountCents, ap.currency) }}</span>
                <span v-if="ap.slaBreached" class="ex-sla-flag"> · SLA breached</span>
              </div>
            </li>
          </ul>
        </section>

        <section class="ex-card">
          <div class="ex-card__header">
            <h2 class="ex-card__title ex-title-icon">
              <ShieldAlert :size="14" aria-hidden="true" />
              Linked Vendors
            </h2>
            <span class="ex-muted">{{ vendors?.available ? pluralize(linkedVendors.length, 'vendor') : 'Optional' }}</span>
          </div>
          <div v-if="!vendors?.available" class="ex-aside-empty">
            <p class="ex-muted">Connect the <strong>Vendors</strong> companion add-on for merchant risk tier and SOC 2 badges.</p>
          </div>
          <div v-else-if="linkedVendors.length === 0" class="ex-aside-empty">
            <p class="ex-muted">No line item merchants matched the workspace vendor registry.</p>
          </div>
          <ul v-else class="ex-link-list">
            <li v-for="v in linkedVendors" :key="v.name" class="ex-link-item">
              <div class="ex-link-item__top">
                <a
                  class="ex-link"
                  :href="companionHref('vendors', `vendors/${encodeURIComponent(v.name)}`)"
                  @click="openCompanion('vendors', `vendors/${encodeURIComponent(v.name)}`, $event)"
                >
                  {{ v.displayName }}
                  <ExternalLink :size="11" aria-hidden="true" />
                </a>
                <span class="ex-vendor-chip" :class="`ex-vendor-chip--${vendorRiskTone(v.riskTier)}`">
                  {{ v.riskTier.toUpperCase() }} ({{ v.riskScore }})
                </span>
              </div>
              <div class="ex-policy-tags" style="margin-top: 4px">
                <span class="ex-tag">{{ v.soc2Expired ? 'SOC2 Expired' : v.soc2ExpiringSoon ? 'SOC2 Soon' : 'SOC2 OK' }}</span>
                <span class="ex-tag">{{ v.dpaSigned ? 'DPA Signed' : 'No DPA' }}</span>
                <span class="ex-tag">{{ v.ssoEnabled ? 'SSO On' : 'No SSO' }}</span>
              </div>
            </li>
          </ul>
        </section>

        <section class="ex-card">
          <div class="ex-card__header">
            <h2 class="ex-card__title">Immutable Audit Log</h2>
            <span class="ex-muted">{{ pluralize(audit.length, 'event') }}</span>
          </div>
          <div v-if="audit.length === 0" class="ex-empty">
            <p class="ex-subtitle">No audit events recorded yet.</p>
          </div>
          <ul v-else class="ex-timeline">
            <li v-for="ev in audit" :key="ev.id" class="ex-timeline__item">
              <span class="ex-timeline__dot" :class="dotClass(ev.action)" aria-hidden="true" />
              <div>
                <div class="ex-timeline__top">
                  <strong>{{ auditActionLabel(ev.action) }}</strong>
                  <span class="ex-muted">{{ formatDateTime(ev.createdAt) }}</span>
                </div>
                <div class="ex-timeline__detail">{{ ev.detail }}</div>
                <div class="ex-muted">{{ ev.actor }}</div>
              </div>
            </li>
          </ul>
        </section>
      </div>
    </div>
  </template>

  <AuditPacketModal
    :open="auditModalOpen"
    :ctx="ctx"
    :result="auditPacketResult"
    :busy="auditPacketBusy"
    :error="auditPacketError"
    :report-name="name"
    @update:open="auditModalOpen = $event"
    @close="auditModalOpen = false"
    @published="onSessionAuditPublished"
  />

  <ModalDialog
    :open="rejectOpen"
    panel-class="ex-modal-panel"
    title="Reject Expense Report"
    description="Explain why this report is being returned. The submitter can revise line items and resubmit."
    size="sm"
    :busy="busy"
    danger
    @update:open="rejectOpen = $event"
    @close="rejectOpen = false"
  >
    <div class="ex-modal-body">
      <div v-if="rejectError" class="ex-error" role="alert">{{ rejectError }}</div>
      <label class="ex-field">
        <span class="ex-label">Reason</span>
        <textarea
          v-model="rejectReason"
          class="k-input"
          rows="3"
          placeholder="Missing itemized receipt for client dinner."
          required
        />
      </label>
    </div>
    <template #footer>
      <button type="button" class="k-btn k-btn--ghost" :disabled="busy" @click="rejectOpen = false">
        Cancel
      </button>
      <button type="button" class="k-btn k-btn--danger" :disabled="busy" @click="onConfirmReject">
        Reject Report
      </button>
    </template>
  </ModalDialog>
</template>
