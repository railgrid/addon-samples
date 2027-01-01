import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'expenses.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const expensePolicies: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'expensepolicies' }
export const expenseReports: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'expensereports' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const itemsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'items' }
export const summaryEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'summary' }
export const exportEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'export' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const BUILD_NAME = 'expenses'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type ReportState = 'draft' | 'submitted' | 'approved' | 'rejected' | 'reimbursed'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface ExpensePolicy extends KubeObject {
  spec?: {
    displayName?: string
    description?: string
    categories?: string[]
    maxItemAmountCents?: number
    autoApproveUnderCents?: number
    receiptRequiredOverCents?: number
    monthlyBudgetCents?: number
    currency?: string
    approvers?: string[]
  }
  status?: {
    reportCount?: number
    pendingCount?: number
    approvedSpendCents?: number
    budgetUtilizationPct?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface ExpenseReport extends KubeObject {
  spec?: {
    title?: string
    employeeEmail?: string
    department?: string
    policyRef?: string
    state?: ReportState
    currency?: string
    notes?: string
    submittedAt?: string
    approvedBy?: string
    approvedAt?: string
    reimbursedAt?: string
    rejectionReason?: string
  }
  status?: {
    itemCount?: number
    totalCents?: number
    policyViolationCount?: number
    reimbursableCents?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface ExpenseItem {
  id: string
  reportUID: string
  reportName: string
  merchant: string
  category: string
  amountCents: number
  currency: string
  incurredOn: string
  receiptRef: string
  memo: string
  reimbursable: boolean
  policyViolation: string
  createdAt: string
}

export interface AuditEntry {
  id: string
  reportUID: string
  reportName: string
  actor: string
  action: string
  detail: string
  amountCents: number
  createdAt: string
}

export interface ReportTotals {
  itemCount: number
  totalCents: number
  policyViolationCount: number
  reimbursableCents: number
}

export interface CategorySpend {
  category: string
  totalCents: number
  itemCount: number
  violationCount?: number
  sharePct?: number
}

export interface ComplianceSummary {
  totalItems: number
  compliantItems: number
  violatingItems: number
  compliancePct: number
  missingReceiptCount: number
  overLimitCount: number
  disallowedCategoryCount: number
}

export interface IntegrationStatus {
  available: boolean
  count: number
  reason?: string
  items?: string[]
}

export interface IntegrationsResponse {
  worksuite: IntegrationStatus
  agents: IntegrationStatus
}

export interface AuditPacketInput {
  title?: string
  documentName?: string
  parentName?: string
}

export interface AuditPacketResult {
  available: boolean
  reason?: string
  title: string
  documentName: string
  document?: Record<string, unknown>
  previewMarkdown: string
}

export interface DepartmentSpend {
  department: string
  reportCount: number
  totalCents: number
  approvedSpendCents: number
}

export interface PolicyBudgetBar {
  name: string
  displayName: string
  currency: string
  monthlyBudgetCents: number
  approvedSpendCents: number
  budgetUtilizationPct: number
  reportCount: number
  pendingCount: number
}

export interface ReportSnapshot {
  name: string
  uid: string
  title: string
  employeeEmail: string
  department: string
  policyRef: string
  state: ReportState
  currency: string
  itemCount: number
  totalCents: number
  reimbursableCents: number
  policyViolationCount: number
  submittedAt?: string
  approvedAt?: string
  reimbursedAt?: string
}

export interface Overview {
  totalReports: number
  pendingApprovals: number
  totalSpendCents: number
  approvedSpendCents: number
  reimbursedSpendCents: number
  policyViolations: number
  compliance?: ComplianceSummary
  monthlyByCategory: CategorySpend[]
  policyBudgets: PolicyBudgetBar[]
  recentReports: ReportSnapshot[]
}

export interface SpendSummary {
  totalSpendCents: number
  approvedSpendCents: number
  reimbursedSpendCents: number
  compliance?: ComplianceSummary
  byDepartment: DepartmentSpend[]
  byCategory: CategorySpend[]
  auditTrail: AuditEntry[]
}

export const DEFAULT_CATEGORIES = [
  'Travel',
  'Meals',
  'Software',
  'Lodging',
  'Transport',
  'Office Supplies',
  'Equipment',
  'Conference',
]

export const CURRENCIES = ['USD', 'EUR', 'GBP', 'CAD', 'AUD', 'JPY']

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function slugifyName(input: string): string {
  const cleaned = input
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 56)
  return cleaned || `report-${Date.now().toString(36)}`
}

export function pluralize(count: number, singular: string, plural?: string): string {
  return `${count} ${count === 1 ? singular : (plural ?? `${singular}s`)}`
}

export function formatMoney(cents: number | undefined, currency = 'USD'): string {
  const safe = Number.isFinite(cents) ? Math.trunc(cents as number) : 0
  const neg = safe < 0
  const abs = Math.abs(safe)
  const whole = Math.floor(abs / 100)
  const frac = abs % 100
  const formattedWhole = whole.toLocaleString('en-US')
  const cur = (currency || 'USD').toUpperCase()
  const sym = currencySymbol(cur)
  return `${neg ? '-' : ''}${sym}${formattedWhole}.${String(frac).padStart(2, '0')}`
}

function currencySymbol(code: string): string {
  switch (code) {
    case 'USD':
    case 'CAD':
    case 'AUD':
      return '$'
    case 'EUR':
      return '€'
    case 'GBP':
      return '£'
    case 'JPY':
      return '¥'
    default:
      return `${code} `
  }
}

export function parseAmountToCents(raw: string): number | null {
  const trimmed = raw.trim().replace(/[$,\s]/g, '')
  if (!/^\d+(\.\d{1,2})?$/.test(trimmed)) return null
  const [whole, frac = ''] = trimmed.split('.')
  const cents = Number.parseInt(whole, 10) * 100 + Number.parseInt(frac.padEnd(2, '0'), 10)
  if (!Number.isSafeInteger(cents) || cents < 0) return null
  return cents
}

export function reportState(report: ExpenseReport): ReportState {
  const s = (report.spec?.state ?? 'draft').toLowerCase()
  if (s === 'submitted' || s === 'approved' || s === 'rejected' || s === 'reimbursed') return s
  return 'draft'
}

export function stateLabel(state: ReportState): string {
  switch (state) {
    case 'draft':
      return 'Draft'
    case 'submitted':
      return 'Submitted'
    case 'approved':
      return 'Approved'
    case 'rejected':
      return 'Rejected'
    case 'reimbursed':
      return 'Reimbursed'
  }
}

export function stateTone(state: ReportState): 'success' | 'warning' | 'danger' | 'muted' {
  switch (state) {
    case 'approved':
    case 'reimbursed':
      return 'success'
    case 'submitted':
      return 'warning'
    case 'rejected':
      return 'danger'
    default:
      return 'muted'
  }
}

export function auditActionLabel(action: string): string {
  switch (action) {
    case 'created':
      return 'Created'
    case 'item_added':
      return 'Line item added'
    case 'item_deleted':
      return 'Line item removed'
    case 'submitted':
      return 'Submitted'
    case 'auto_approved':
      return 'Auto-approved'
    case 'approved':
      return 'Approved'
    case 'rejected':
      return 'Rejected'
    case 'reimbursed':
      return 'Reimbursed'
    case 'audit_packet_published':
      return 'Audit packet published'
    default:
      return action
  }
}

export function csvSafeCell(raw: string | number | boolean | null | undefined): string {
  const s = raw == null ? '' : String(raw)
  if (!s) return ''
  const first = s[0]
  if (first === '=' || first === '+' || first === '-' || first === '@' || first === '\t' || first === '\r' || first === '\n') {
    return `'${s}`
  }
  const trimmed = s.replace(/^[ \t\r\n]+/, '')
  if (trimmed && trimmed !== s) {
    const tf = trimmed[0]
    if (tf === '=' || tf === '+' || tf === '-' || tf === '@') {
      return `'${s}`
    }
  }
  return s
}

export function formatShortDate(iso: string | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' })
}

export function formatDateTime(iso: string | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('en-US', {
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
  })
}

export function todayISO(): string {
  return new Date().toISOString().slice(0, 10)
}

export function newExpensePolicy(
  name: string,
  spec: NonNullable<ExpensePolicy['spec']>,
): ExpensePolicy {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ExpensePolicy',
    metadata: { name },
    spec: {
      ...spec,
      currency: (spec.currency || 'USD').toUpperCase(),
    },
  }
}

export function newExpenseReport(
  name: string,
  spec: NonNullable<ExpenseReport['spec']>,
): ExpenseReport {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ExpenseReport',
    metadata: { name },
    spec: {
      ...spec,
      state: spec.state ?? 'draft',
      currency: (spec.currency || 'USD').toUpperCase(),
    },
  }
}
