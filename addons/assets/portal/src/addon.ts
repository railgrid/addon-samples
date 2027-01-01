// What this add-on is, for its pages: API group/version, resource refs,
// TypeScript types, currency/date formatters, and custom element tag helper.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'assets.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const assetsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'assets' }
export const categoriesRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'assetcategories' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const assetDetailEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'asset-detail' }
export const licensesEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'licenses' }
export const exportEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'export' }

export const BUILD_NAME = 'assets'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type AssetKind = 'hardware' | 'saas_license' | 'cloud_device' | 'peripheral'
export type AssetState = 'in_stock' | 'assigned' | 'maintenance' | 'retired'
export type MaintenanceKind = 'repair' | 'inspection' | 'firmware' | 'renewal' | 'incident'
export type LicenseAlert = 'healthy' | 'underutilized' | 'near_full' | 'full' | 'oversubscribed'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface AssetCategory extends KubeObject {
  spec?: {
    displayName?: string
    kind?: AssetKind
    depreciationMonths?: number
    maintenanceIntervalDays?: number
    notes?: string
  }
  status?: {
    observedGeneration?: number
    assetCount?: number
    assignedCount?: number
    totalValueCents?: number
    monthlyCostCents?: number
    conditions?: Condition[]
  }
}

export interface Asset extends KubeObject {
  spec?: {
    assetTag?: string
    displayName?: string
    categoryRef?: string
    assetType?: AssetKind
    state?: AssetState
    serialNumber?: string
    vendor?: string
    location?: string
    purchaseDate?: string
    warrantyExpiresAt?: string
    purchasePriceCents?: number
    monthlyCostCents?: number
    totalSeats?: number
    assignedTo?: string
    notes?: string
  }
  status?: {
    observedGeneration?: number
    seatsUsed?: number
    assignmentCount?: number
    maintenanceCount?: number
    warrantyExpiringSoon?: boolean
    warrantyExpired?: boolean
    bookValueCents?: number
    conditions?: Condition[]
  }
}

export interface AssetSummary {
  name: string
  assetTag: string
  displayName: string
  categoryRef: string
  categoryName: string
  assetType: AssetKind
  state: AssetState
  serialNumber: string
  vendor: string
  location: string
  purchaseDate: string
  warrantyExpiresAt: string
  purchasePriceCents: number
  bookValueCents: number
  monthlyCostCents: number
  annualRunRateCents: number
  totalSeats: number
  seatsUsed: number
  seatUtilizationBps: number
  assignedTo: string
  assignmentCount: number
  maintenanceCount: number
  warrantyExpiringSoon: boolean
  warrantyExpired: boolean
  daysUntilWarranty: number
  hasWarrantyDate: boolean
  licenseAlert?: LicenseAlert
  monthlyDepreciationCents: number
  depreciationMonths: number
  notes: string
}

export interface CategoryBreakdown {
  name: string
  displayName: string
  kind: AssetKind
  assetCount: number
  assignedCount: number
  bookValueCents: number
  monthlyCostCents: number
}

export interface AttentionItem {
  severity: 'info' | 'warning' | 'danger'
  kind: string
  asset: string
  assetTag: string
  title: string
  message: string
}

export interface OverviewKPIs {
  totalAssets: number
  assignedCount: number
  inStockCount: number
  maintenanceCount: number
  retiredCount: number
  totalPurchaseCents: number
  totalBookValueCents: number
  monthlySaaSCostCents: number
  annualSaaSRunRateCents: number
  warrantiesExpiringSoon: number
  warrantiesExpired: number
  totalSeats: number
  seatsUsed: number
  seatUtilizationBps: number
}

export interface OverviewResponse {
  kpis: OverviewKPIs
  categoryBreakdown: CategoryBreakdown[]
  assets: AssetSummary[]
  attention: AttentionItem[]
}

export interface Assignment {
  id: string
  assetUid: string
  assetName: string
  assigneeName: string
  assigneeEmail: string
  department: string
  seatCount: number
  status: 'active' | 'returned'
  checkedOutAt: string
  dueReturnAt?: string
  returnedAt?: string
  note: string
  recordedBy: string
}

export interface MaintenanceEvent {
  id: string
  assetUid: string
  assetName: string
  kind: MaintenanceKind
  summary: string
  costCents: number
  performedBy: string
  performedAt: string
  nextDueAt?: string
}

export interface AssetDetailResponse {
  asset: Asset
  category: AssetCategory | null
  summary: AssetSummary
  assignments: Assignment[]
  maintenance: MaintenanceEvent[]
}

export interface LicenseRow extends AssetSummary {
  costPerSeatCents: number
  costPerUsedSeatCents: number
}

export interface LicensesResponse {
  summary: {
    poolCount: number
    alertCount: number
    totalSeats: number
    seatsUsed: number
    seatUtilizationBps: number
    monthlySaaSCostCents: number
    annualSaaSRunRateCents: number
    renewalsSoonCount: number
  }
  licenses: LicenseRow[]
  upcomingRenewals: AssetSummary[]
  upcomingMaintenance: MaintenanceEvent[]
  categories: AssetCategory[]
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function formatUSD(cents: number | undefined | null): string {
  const value = typeof cents === 'number' && Number.isFinite(cents) ? cents : 0
  const neg = value < 0
  const abs = Math.abs(Math.round(value))
  const dollars = Math.floor(abs / 100)
  const rem = String(abs % 100).padStart(2, '0')
  const formatted = dollars.toLocaleString('en-US')
  return `${neg ? '-' : ''}$${formatted}.${rem}`
}

export function formatUSDWhole(cents: number | undefined | null): string {
  const value = typeof cents === 'number' && Number.isFinite(cents) ? cents : 0
  const neg = value < 0
  const dollars = Math.round(Math.abs(value) / 100)
  return `${neg ? '-' : ''}$${dollars.toLocaleString('en-US')}`
}

export function formatBpsPct(bps: number | undefined | null): string {
  const value = typeof bps === 'number' && Number.isFinite(bps) ? Math.round(bps) : 0
  return `${(value / 100).toFixed(value % 100 === 0 ? 0 : 1)}%`
}

export function formatShortDate(raw: string | undefined | null): string {
  if (!raw) return '—'
  const datePart = raw.match(/^(\d{4})-(\d{2})-(\d{2})$/)
  if (datePart) {
    const dt = new Date(Date.UTC(Number(datePart[1]), Number(datePart[2]) - 1, Number(datePart[3])))
    return dt.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' })
  }
  const dt = new Date(raw)
  if (Number.isNaN(dt.getTime())) return raw
  return dt.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' })
}

export function assetTypeLabel(kind: string | undefined): string {
  switch (kind) {
    case 'hardware':
      return 'Hardware'
    case 'saas_license':
      return 'SaaS License'
    case 'cloud_device':
      return 'Cloud Device'
    case 'peripheral':
      return 'Peripheral'
    default:
      return kind || '—'
  }
}

export function stateLabel(state: string | undefined): string {
  switch (state) {
    case 'in_stock':
      return 'In Stock'
    case 'assigned':
      return 'Assigned'
    case 'maintenance':
      return 'Maintenance'
    case 'retired':
      return 'Retired'
    default:
      return state || 'In Stock'
  }
}

export function stateTone(state: string | undefined): 'success' | 'info' | 'warning' | 'neutral' {
  switch (state) {
    case 'assigned':
      return 'info'
    case 'in_stock':
      return 'success'
    case 'maintenance':
      return 'warning'
    default:
      return 'neutral'
  }
}

export function licenseAlertLabel(alert: string | undefined): string {
  switch (alert) {
    case 'oversubscribed':
      return 'Oversubscribed'
    case 'full':
      return 'Full'
    case 'near_full':
      return 'Near Full'
    case 'underutilized':
      return 'Underutilized'
    case 'healthy':
      return 'Healthy'
    default:
      return '—'
  }
}

export function slugifyName(input: string): string {
  return input
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
}

export function parseDollarsToCents(input: string): number {
  const cleaned = input.replace(/[$,\s]/g, '').trim()
  if (!cleaned) return 0
  const m = cleaned.match(/^(\d+)(?:\.(\d{0,2}))?$/)
  if (!m) return -1
  const whole = Number(m[1])
  const frac = (m[2] ?? '').padEnd(2, '0')
  return whole * 100 + Number(frac)
}
