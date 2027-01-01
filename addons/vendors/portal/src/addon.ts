import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'vendors.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const vendorsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'vendors' }
export const securityReviewsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'securityreviews' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const vendorDetailEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'vendor-detail' }
export const reviewDetailEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'review-detail' }
export const exportEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'export' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const BUILD_NAME = 'vendors'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type VendorCategory = 'infrastructure' | 'security' | 'data' | 'productivity' | 'finance' | 'devtools' | 'other'
export type VendorLifecycle = 'active' | 'under_review' | 'deprecated' | 'blocked'
export type RiskTier = 'critical' | 'high' | 'medium' | 'low'
export type DataClassification = 'restricted' | 'confidential' | 'internal' | 'public'
export type ReviewType = 'onboarding' | 'annual' | 'incident' | 'renewal'
export type ReviewStatus = 'pending' | 'in_progress' | 'approved' | 'conditional' | 'rejected'
export type AssessmentDomain = 'access' | 'encryption' | 'compliance' | 'privacy' | 'availability' | 'incident_response'
export type AssessmentResult = 'pending' | 'pass' | 'fail' | 'na'
export type RemediationStatus = 'none' | 'open' | 'mitigated' | 'accepted'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface VendorSpec {
  displayName: string
  slug?: string
  domain?: string
  category?: VendorCategory
  ownerEmail?: string
  department?: string
  status?: VendorLifecycle
  riskTier?: RiskTier
  dataClassification?: DataClassification
  annualSpendCents?: number
  contractStartDate?: string
  renewalDate?: string
  autoRenew?: boolean
  soc2ExpiresAt?: string
  dpaSigned?: boolean
  dpaExpiresAt?: string
  ssoEnabled?: boolean
  subprocessor?: boolean
  notes?: string
}

export interface VendorStatus {
  riskScore?: number
  reviewCount?: number
  openFindingsCount?: number
  soc2ExpiringSoon?: boolean
  soc2Expired?: boolean
  renewalSoon?: boolean
  observedGeneration?: number
  conditions?: Condition[]
}

export interface Vendor extends KubeObject {
  spec?: VendorSpec
  status?: VendorStatus
}

export interface SecurityReviewSpec {
  vendorRef: string
  title: string
  reviewType?: ReviewType
  reviewerEmail?: string
  status?: ReviewStatus
  targetDate?: string
  completedAt?: string
  summary?: string
  conditionsNote?: string
}

export interface SecurityReviewStatus {
  assessmentCount?: number
  passedCount?: number
  failedCount?: number
  naCount?: number
  openFindingsCount?: number
  complianceBps?: number
  observedGeneration?: number
  conditions?: Condition[]
}

export interface SecurityReview extends KubeObject {
  spec?: SecurityReviewSpec
  status?: SecurityReviewStatus
}

export interface Assessment {
  id: string
  reviewUid: string
  reviewName: string
  vendorUid: string
  vendorName: string
  controlCode: string
  domain: AssessmentDomain
  question: string
  result: AssessmentResult
  severity: RiskTier
  findingNote: string
  remediationDue: string
  remediationStatus: RemediationStatus
  assessedBy: string
  assessedAt?: string
}

export interface ReviewSummary {
  assessmentCount: number
  passedCount: number
  failedCount: number
  naCount: number
  pendingCount: number
  openFindingsCount: number
  openCriticalFailedCount: number
  complianceBps: number
}

export interface RiskFactor {
  key: string
  label: string
  points: number
  severity: string
  detail: string
}

export interface RiskBreakdown {
  total: number
  raw: number
  tier: RiskTier
  factors: RiskFactor[]
}

export interface ExpiryStatus {
  soc2Missing: boolean
  soc2Expired: boolean
  soc2ExpiringSoon: boolean
  soc2DaysLeft: number
  hasSoc2Date: boolean
  dpaMissing: boolean
  dpaExpired: boolean
  dpaExpiringSoon: boolean
  dpaDaysLeft: number
  hasDpaDate: boolean
  renewalExpired: boolean
  renewalSoon: boolean
  renewalDays: number
  hasRenewalDate: boolean
}

export interface WatchlistItem {
  vendorName: string
  displayName: string
  kind: 'soc2' | 'dpa' | 'renewal'
  date: string
  daysLeft: number
  expired: boolean
  riskTier: RiskTier
  autoRenew?: boolean
}

export interface SpendBucket {
  key: string
  vendorCount: number
  annualSpendCents: number
  monthlySpendCents: number
  shareBps: number
}

export interface SpendSummary {
  totalVendors: number
  totalAnnualSpendCents: number
  totalMonthlySpendCents: number
  byCategory: SpendBucket[]
  byDepartment: SpendBucket[]
  byRiskTier: SpendBucket[]
}

export interface VendorOverviewRow {
  vendor: Vendor
  riskScore: number
  computedTier: RiskTier
  reviewCount: number
  openFindingsCount: number
  expiry: ExpiryStatus
  riskBreakdown: RiskBreakdown
}

export interface IntegrationResource {
  name: string
  displayName?: string
  kind?: string
  subtitle?: string
  status?: string
  url?: string
  meta?: Record<string, string>
}

export interface IntegrationStatus {
  addon: string
  group: string
  available: boolean
  count: number
  secondaryCount?: number
  reason?: string
  items: IntegrationResource[]
  secondary?: IntegrationResource[]
}

export interface IntegrationsResponse {
  order: string[]
  integrations: Record<string, IntegrationStatus>
}

export interface CreatedDocRef {
  name: string
  title: string
  uid?: string
}

export interface WorksuiteRiskMemoResult {
  available: boolean
  created: boolean
  library: string
  title: string
  docName: string
  document?: CreatedDocRef
  previewMarkdown: string
  reason?: string
  message: string
}

export interface CompliancePosture {
  totalActive: number
  soc2Valid: number
  soc2ExpiringSoon: number
  soc2Expired: number
  soc2Missing: number
  dpaSigned: number
  dpaExpiringSoon: number
  dpaExpired: number
  dpaMissing: number
  ssoEnabled: number
  ssoMissing: number
  subprocessors: number
}

export interface OverviewResponse {
  kpis: {
    totalVendors: number
    totalAnnualSpendCents: number
    totalMonthlySpendCents: number
    criticalRiskCount: number
    highRiskCount: number
    expiringComplianceCount: number
    expiredComplianceCount: number
    openFindingsCount: number
    openCriticalFindingsCount: number
    averageRiskScore: number
    reviewCount: number
  }
  spend: SpendSummary
  compliancePosture?: CompliancePosture
  vendors: VendorOverviewRow[]
  watchlist: WatchlistItem[]
  reviews: SecurityReview[]
}

export interface VendorReviewRow {
  review: SecurityReview
  summary: ReviewSummary
}

export interface VendorDetailResponse {
  vendor: Vendor
  riskBreakdown: RiskBreakdown
  expiry: ExpiryStatus
  reviews: VendorReviewRow[]
  openFindings: Assessment[]
  findingsCount: number
}

export interface ReviewDetailResponse {
  review: SecurityReview
  vendor: Vendor | null
  assessments: Assessment[]
  summary: ReviewSummary
  riskBreakdown: RiskBreakdown | null
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function newVendorObject(name: string, spec: VendorSpec): Vendor {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Vendor',
    metadata: { name },
    spec,
  }
}

export function pluralize(count: number, singular: string, plural?: string): string {
  return `${count} ${count === 1 ? singular : plural ?? `${singular}s`}`
}

export function formatCurrencyCents(cents: number | undefined | null): string {
  const safe = Number.isFinite(cents) ? Math.trunc(cents as number) : 0
  const neg = safe < 0
  const abs = Math.abs(safe)
  const dollars = Math.floor(abs / 100)
  const rem = abs % 100
  const formattedDollars = dollars.toLocaleString('en-US')
  const suffix = rem === 0 ? '' : `.${String(rem).padStart(2, '0')}`
  return `${neg ? '-' : ''}$${formattedDollars}${suffix}`
}

export function formatBpsPercent(bps: number | undefined | null): string {
  const safe = Number.isFinite(bps) ? Math.trunc(bps as number) : 0
  const whole = Math.floor(safe / 100)
  const frac = Math.abs(safe % 100)
  if (frac === 0) return `${whole}%`
  return `${whole}.${String(frac).padStart(2, '0')}%`
}

export function formatShortDate(value: string | undefined | null): string {
  if (!value) return '—'
  const trimmed = value.trim()
  if (!trimmed) return '—'
  const datePart = trimmed.slice(0, 10)
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(datePart)
  if (!match) return trimmed
  const d = new Date(Date.UTC(Number(match[1]), Number(match[2]) - 1, Number(match[3])))
  if (Number.isNaN(d.getTime())) return trimmed
  return d.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' })
}

export function labelCase(value: string | undefined | null): string {
  if (!value) return '—'
  return value
    .replace(/[_-]+/g, ' ')
    .replace(/\b\w/g, ch => ch.toUpperCase())
}

export function riskTone(tierOrScore: string | number | undefined): 'danger' | 'warning' | 'success' | 'muted' {
  if (typeof tierOrScore === 'number') {
    if (tierOrScore >= 70) return 'danger'
    if (tierOrScore >= 45) return 'warning'
    if (tierOrScore >= 20) return 'muted'
    return 'success'
  }
  switch ((tierOrScore ?? '').toLowerCase()) {
    case 'critical':
    case 'rejected':
    case 'blocked':
      return 'danger'
    case 'high':
    case 'conditional':
    case 'under_review':
    case 'in_progress':
    case 'pending':
      return 'warning'
    case 'low':
    case 'approved':
    case 'active':
    case 'pass':
    case 'mitigated':
      return 'success'
    default:
      return 'muted'
  }
}

export function statusTone(status: string | undefined): 'danger' | 'warning' | 'success' | 'muted' {
  switch ((status ?? '').toLowerCase()) {
    case 'active':
    case 'approved':
    case 'pass':
    case 'mitigated':
      return 'success'
    case 'under_review':
    case 'in_progress':
    case 'pending':
    case 'conditional':
    case 'accepted':
      return 'warning'
    case 'blocked':
    case 'rejected':
    case 'fail':
    case 'open':
      return 'danger'
    default:
      return 'muted'
  }
}

export function parseUsdToCents(raw: string): number {
  const cleaned = raw.replace(/[$,\s]/g, '').trim()
  if (!cleaned) return 0
  if (!/^\d+(\.\d{1,2})?$/.test(cleaned)) {
    throw new Error('Enter a valid non-negative USD amount (up to 2 decimal places).')
  }
  const [dollarsPart, centsPart = ''] = cleaned.split('.')
  return Number(dollarsPart) * 100 + Number(centsPart.padEnd(2, '0'))
}

export const CATEGORY_OPTIONS = [
  { value: 'infrastructure', label: 'Infrastructure' },
  { value: 'security', label: 'Security' },
  { value: 'data', label: 'Data & Analytics' },
  { value: 'productivity', label: 'Productivity' },
  { value: 'finance', label: 'Finance' },
  { value: 'devtools', label: 'Developer Tools' },
  { value: 'other', label: 'Other' },
] as const

export const RISK_TIER_OPTIONS = [
  { value: 'critical', label: 'Critical' },
  { value: 'high', label: 'High' },
  { value: 'medium', label: 'Medium' },
  { value: 'low', label: 'Low' },
] as const

export const STATUS_OPTIONS = [
  { value: 'active', label: 'Active' },
  { value: 'under_review', label: 'Under Review' },
  { value: 'deprecated', label: 'Deprecated' },
  { value: 'blocked', label: 'Blocked' },
] as const

export const DATA_CLASS_OPTIONS = [
  { value: 'restricted', label: 'Restricted' },
  { value: 'confidential', label: 'Confidential' },
  { value: 'internal', label: 'Internal' },
  { value: 'public', label: 'Public' },
] as const

export const REVIEW_TYPE_OPTIONS = [
  { value: 'onboarding', label: 'Onboarding' },
  { value: 'annual', label: 'Annual' },
  { value: 'incident', label: 'Incident' },
  { value: 'renewal', label: 'Renewal' },
] as const

export const SEVERITY_OPTIONS = [
  { value: 'critical', label: 'Critical' },
  { value: 'high', label: 'High' },
  { value: 'medium', label: 'Medium' },
  { value: 'low', label: 'Low' },
] as const

export const REMEDIATION_OPTIONS = [
  { value: 'open', label: 'Open' },
  { value: 'mitigated', label: 'Mitigated' },
  { value: 'accepted', label: 'Accepted' },
] as const
