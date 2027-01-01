// API constants, wire types, and exact integer-cents helpers for addon-invoicing.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'invoicing.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const customerAccounts: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'customeraccounts' }
export const invoices: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'invoices' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const agingEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'aging' }
export const invoiceDetailEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'invoice-detail' }
export const exportEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'export' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const STATEMENT_DOC_ANNOTATION = 'invoicing.samples.railgrid.ai/statement-doc'
export const STATEMENT_DOC_TITLE_ANNOTATION = 'invoicing.samples.railgrid.ai/statement-doc-title'
export const STATEMENT_DOC_LIBRARY_ANNOTATION = 'invoicing.samples.railgrid.ai/statement-doc-library'

export const BUILD_NAME = 'invoicing'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type InvoiceState = 'draft' | 'issued' | 'partially_paid' | 'paid' | 'voided'
export type PaymentMethod = 'ach' | 'wire' | 'card' | 'check' | 'credit'
export type AgingBucket = 'current' | '1_30' | '31_60' | '61_90' | '90_plus'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface CustomerAccount extends KubeObject {
  spec?: {
    displayName?: string
    billingEmail?: string
    companyAddress?: string
    taxId?: string
    paymentTermsDays?: number
    currency?: string
    notes?: string
  }
  status?: {
    invoiceCount?: number
    openBalanceCents?: number
    totalPaidCents?: number
    overdueCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Invoice extends KubeObject {
  spec?: {
    invoiceNumber?: string
    customerRef?: string
    currency?: string
    state?: InvoiceState
    taxRateBps?: number
    issuedAt?: string
    dueAt?: string
    notes?: string
    paymentInstructions?: string
    voidReason?: string
  }
  status?: {
    lineItemCount?: number
    subtotalCents?: number
    taxCents?: number
    totalCents?: number
    paidCents?: number
    balanceDueCents?: number
    overdue?: boolean
    daysPastDue?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface LineItem {
  id: string
  invoiceUid: string
  invoiceName: string
  description: string
  quantity: number
  unitPriceCents: number
  amountCents: number
  sortOrder: number
  createdAt: string
}

export interface Payment {
  id: string
  invoiceUid: string
  invoiceName: string
  amountCents: number
  method: PaymentMethod
  reference: string
  note: string
  recordedBy: string
  paidAt: string
}

export interface InvoiceTotals {
  lineItemCount: number
  subtotalCents: number
  taxCents: number
  totalCents: number
  paidCents: number
  balanceDueCents: number
}

export interface InvoiceDetail {
  invoice: Invoice
  customer?: CustomerAccount
  lineItems: LineItem[]
  payments: Payment[]
  totals: InvoiceTotals
  agingBucket: AgingBucket
  daysPastDue: number
  overdue: boolean
}

export interface OverviewInvoiceRow {
  name: string
  invoiceNumber: string
  customerRef: string
  customerName: string
  currency: string
  state: InvoiceState
  issuedAt: string
  dueAt: string
  lineItemCount: number
  subtotalCents: number
  taxCents: number
  totalCents: number
  paidCents: number
  balanceDueCents: number
  overdue: boolean
  daysPastDue: number
  agingBucket: AgingBucket
}

export interface CustomerSummary {
  name: string
  displayName: string
  billingEmail: string
  currency: string
  paymentTermsDays: number
  invoiceCount: number
  openBalanceCents: number
  totalPaidCents: number
  overdueCount: number
}

export interface OverviewResponse {
  asOf: string
  kpis: {
    openReceivablesCents: number
    overdueCents: number
    collected30dCents: number
    draftTotalCents: number
    openInvoiceCount: number
    overdueInvoiceCount: number
    draftInvoiceCount: number
    paidInvoiceCount: number
    voidedInvoiceCount: number
    customerCount: number
  }
  recentInvoices: OverviewInvoiceRow[]
  customers: CustomerSummary[]
}

export interface AgingBucketSummary {
  bucket: AgingBucket
  label: string
  invoiceCount: number
  amountCents: number
}

export interface CustomerAgingRow {
  name: string
  displayName: string
  billingEmail: string
  currency: string
  paymentTermsDays: number
  invoiceCount: number
  overdueCount: number
  currentCents: number
  bucket1To30Cents: number
  bucket31To60Cents: number
  bucket61To90Cents: number
  bucket90PlusCents: number
  openBalanceCents: number
  totalPaidCents: number
}

export interface AgingInvoiceRow {
  name: string
  invoiceNumber: string
  customerRef: string
  customerName: string
  currency: string
  state: InvoiceState
  issuedAt: string
  dueAt: string
  daysPastDue: number
  bucket: AgingBucket
  totalCents: number
  paidCents: number
  balanceDueCents: number
}

export interface MonthlyCollectionPoint {
  month: string
  label: string
  collectedCents: number
  invoicedCents: number
  paymentCount: number
}

export interface AgingResponse {
  asOf: string
  totalOpenCents: number
  totalOverdueCents: number
  totalCollectedCents?: number
  collected30dCents?: number
  collected90dCents?: number
  collectionRateBps?: number
  averageDaysToPay?: number
  bucket0To30Cents?: number
  openInvoiceCount: number
  buckets: AgingBucketSummary[]
  monthlyCollections?: MonthlyCollectionPoint[]
  customers: CustomerAgingRow[]
  invoices: AgingInvoiceRow[]
}

export interface WorksuiteIntegrationStatus {
  available: boolean
  reason?: string
  libraryCount: number
  documentCount: number
  libraries: Array<{ name: string; title?: string }>
  documents: Array<{ name: string; title?: string }>
}

export interface AgentsIntegrationStatus {
  available: boolean
  reason?: string
  agentCount: number
  runCount: number
  agents: Array<{ name: string; displayName?: string; description?: string }>
}

export interface IntegrationsResponse {
  worksuite: WorksuiteIntegrationStatus
  agents: AgentsIntegrationStatus
}

export interface PublishStatementDocInput {
  library?: string
  title?: string
  notes?: string
  includeCustomerInvoices?: boolean
}

export interface PublishStatementDocResult {
  available: boolean
  reason?: string
  document?: string
  title: string
  library: string
  previewMarkdown: string
  invoice?: Invoice
}

export const STATE_LABELS: Record<InvoiceState, string> = {
  draft: 'Draft',
  issued: 'Issued',
  partially_paid: 'Partial',
  paid: 'Paid',
  voided: 'Voided',
}

export const METHOD_LABELS: Record<PaymentMethod, string> = {
  ach: 'ACH',
  wire: 'Wire',
  card: 'Card',
  check: 'Check',
  credit: 'Credit',
}

export const BUCKET_LABELS: Record<AgingBucket, string> = {
  current: 'Current',
  '1_30': '1–30d',
  '31_60': '31–60d',
  '61_90': '61–90d',
  '90_plus': '90d+',
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function pluralize(count: number, singular: string, plural?: string): string {
  return `${count} ${count === 1 ? singular : (plural ?? `${singular}s`)}`
}

export function slugifyName(input: string): string {
  const s = input
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 60)
  return s || 'item'
}

// formatCents formats integer cents cleanly using pure integer math (zero floats).
export function formatCents(cents: number | undefined | null, currency = 'USD'): string {
  const value = Math.trunc(cents ?? 0)
  const neg = value < 0
  const abs = Math.abs(value)
  const whole = Math.floor(abs / 100)
  const frac = String(abs % 100).padStart(2, '0')
  const grouped = String(whole).replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  const symbol = currencySymbol(currency)
  const prefix = neg ? '-' : ''
  if (symbol) return `${prefix}${symbol}${grouped}.${frac}`
  return `${prefix}${grouped}.${frac} ${currency}`
}

function currencySymbol(currency: string): string {
  switch ((currency || 'USD').toUpperCase()) {
    case 'USD':
      return '$'
    case 'EUR':
      return '€'
    case 'GBP':
      return '£'
    case 'CAD':
      return 'CA$'
    case 'AUD':
      return 'A$'
    default:
      return ''
  }
}

// parseMoneyToCents parses a decimal string like "123.45" into exact integer
// cents without floating-point arithmetic. Returns null if invalid.
export function parseMoneyToCents(raw: string): number | null {
  const cleaned = raw.trim().replace(/[$,\s]/g, '')
  if (!cleaned) return null
  const match = /^(\d+)(?:\.(\d{1,2}))?$/.exec(cleaned)
  if (!match) return null
  const whole = Number(match[1])
  const frac = (match[2] ?? '').padEnd(2, '0')
  const cents = whole * 100 + Number(frac)
  if (!Number.isSafeInteger(cents)) return null
  return cents
}

// formatBps formats basis points (e.g. 825 -> "8.25%") with integer math.
export function formatBps(bps: number | undefined | null): string {
  const v = Math.trunc(bps ?? 0)
  const whole = Math.floor(v / 100)
  const frac = String(Math.abs(v % 100)).padStart(2, '0')
  return `${whole}.${frac}%`
}

// parsePercentToBps parses a percentage string like "8.25" into basis points (825)
// without floating-point multiplication.
export function parsePercentToBps(raw: string): number | null {
  const cleaned = raw.trim().replace(/[%\s]/g, '')
  if (!cleaned) return 0
  const match = /^(\d{1,3})(?:\.(\d{1,2}))?$/.exec(cleaned)
  if (!match) return null
  const bps = Number(match[1]) * 100 + Number((match[2] ?? '').padEnd(2, '0'))
  if (bps < 0 || bps > 10000) return null
  return bps
}

export function formatShortDate(raw: string | undefined): string {
  if (!raw) return '—'
  return raw.slice(0, 10)
}

export function stateBadgeClass(state: InvoiceState | undefined): string {
  switch (state) {
    case 'paid':
      return 'iv-pill iv-pill--success'
    case 'issued':
      return 'iv-pill iv-pill--accent'
    case 'partially_paid':
      return 'iv-pill iv-pill--warning'
    case 'voided':
      return 'iv-pill iv-pill--muted'
    default:
      return 'iv-pill iv-pill--neutral'
  }
}

export function newCustomerAccount(spec: NonNullable<CustomerAccount['spec']>, name?: string): CustomerAccount {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'CustomerAccount',
    metadata: { name: name || slugifyName(spec.displayName || 'customer') },
    spec: {
      displayName: spec.displayName?.trim(),
      billingEmail: spec.billingEmail?.trim() || undefined,
      companyAddress: spec.companyAddress?.trim() || undefined,
      taxId: spec.taxId?.trim() || undefined,
      paymentTermsDays: spec.paymentTermsDays ?? 30,
      currency: (spec.currency || 'USD').toUpperCase(),
      notes: spec.notes?.trim() || undefined,
    },
  }
}

export function newInvoice(spec: NonNullable<Invoice['spec']>, name?: string): Invoice {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Invoice',
    metadata: { name: name || slugifyName(spec.invoiceNumber || 'invoice') },
    spec: {
      invoiceNumber: spec.invoiceNumber?.trim(),
      customerRef: spec.customerRef?.trim(),
      currency: (spec.currency || 'USD').toUpperCase(),
      state: spec.state || 'draft',
      taxRateBps: spec.taxRateBps ?? 0,
      issuedAt: spec.issuedAt || undefined,
      dueAt: spec.dueAt || undefined,
      notes: spec.notes?.trim() || undefined,
      paymentInstructions: spec.paymentInstructions?.trim() || undefined,
    },
  }
}
