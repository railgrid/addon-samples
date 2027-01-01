// What this add-on is, for its pages: API coordinates, TypeScript types,
// element naming, and pure integer-hour formatting helpers.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'timeoff.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const leavePolicies: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'leavepolicies' }
export const employeeBalances: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'employeebalances' }

// Backend endpoints (backend.go).
export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const employeeDetailEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'employee-detail' }
export const calendarEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'calendar' }
export const exportEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'export' }

export const BUILD_NAME = 'timeoff'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type LeaveType = 'pto' | 'sick' | 'parental' | 'bereavement' | 'unpaid' | 'sabbatical'
export type LeaveStatus = 'pending' | 'approved' | 'denied' | 'cancelled'
export type LedgerKind = 'accrual' | 'usage' | 'refund' | 'adjustment' | 'carryover'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface LeavePolicy extends KubeObject {
  spec?: {
    displayName: string
    slug: string
    leaveType: LeaveType
    annualAccrualHours: number
    carryoverCapHours?: number
    maxNegativeHours?: number
    requiresApproval: boolean
    minNoticeDays?: number
    holidays?: string[]
    active: boolean
    notes?: string
  }
  status?: {
    employeeCount?: number
    pendingCount?: number
    approvedHoursYTD?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface EmployeeBalance extends KubeObject {
  spec?: {
    employeeName: string
    employeeEmail: string
    department: string
    managerEmail?: string
    policyRef: string
    startingHours: number
    accruedHours: number
    notes?: string
  }
  status?: {
    usedHours?: number
    pendingHours?: number
    adjustedHours?: number
    availableHours?: number
    pendingRequestCount?: number
    upcomingRequestCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface BalanceSummary {
  startingHours: number
  accruedHours: number
  adjustedHours: number
  usedHours: number
  pendingHours: number
  availableHours: number
  pendingRequestCount: number
  upcomingRequestCount: number
}

export interface PolicySummary {
  name: string
  displayName: string
  slug: string
  leaveType: LeaveType
  annualAccrualHours: number
  carryoverCapHours: number
  maxNegativeHours: number
  requiresApproval: boolean
  minNoticeDays: number
  holidays: string[]
  active: boolean
  notes: string
  employeeCount: number
  pendingCount: number
  approvedHoursYTD: number
}

export interface EmployeeSummary {
  name: string
  uid: string
  employeeName: string
  employeeEmail: string
  department: string
  managerEmail: string
  policyRef: string
  leaveType: LeaveType | string
  notes: string
  balance: BalanceSummary
}

export interface LeaveRequest {
  id: string
  employeeUid: string
  employeeName: string
  employeeEmail: string
  department: string
  policyName: string
  leaveType: LeaveType | string
  startDate: string
  endDate: string
  hours: number
  status: LeaveStatus
  reason: string
  decisionNote: string
  decidedBy: string
  decidedAt?: string
  createdAt: string
  objectName?: string
}

export interface LedgerEntry {
  id: string
  employeeUid: string
  employeeName: string
  requestId?: string
  kind: LedgerKind
  deltaHours: number
  note: string
  recordedBy: string
  createdAt: string
}

export interface OverviewResponse {
  today: string
  kpis: {
    employeesTracked: number
    pendingApprovals: number
    currentlyOOOToday: number
    totalAvailableHours: number
    approvedHoursYTD: number
    activePolicies: number
  }
  policies: PolicySummary[]
  employees: EmployeeSummary[]
  pendingQueue: LeaveRequest[]
  upcomingOOO: LeaveRequest[]
}

export interface EmployeeDetailResponse {
  employee: EmployeeBalance
  policy: LeavePolicy | null
  balance: BalanceSummary
  requests: LeaveRequest[]
  ledger: LedgerEntry[]
}

export interface CalendarEntry {
  id: string
  employeeUid: string
  employeeName: string
  objectName?: string
  department: string
  policyName: string
  leaveType: LeaveType | string
  startDate: string
  endDate: string
  hours: number
  status: LeaveStatus
}

export interface ConflictDay {
  date: string
  count: number
  employees: string[]
}

export interface DepartmentConflict {
  department: string
  maxConcurrent: number
  peakDate?: string
  conflictDays: ConflictDay[]
  hasConflict: boolean
}

export interface CalendarResponse {
  from: string
  to: string
  today: string
  department: string
  departments: string[]
  holidays: string[]
  entries: CalendarEntry[]
  departmentConflicts: DepartmentConflict[]
  policies: PolicySummary[]
}

export function pluralize(count: number, singular: string, plural = `${singular}s`): string {
  return `${count} ${count === 1 ? singular : plural}`
}

const SHORT_MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

// formatShortDate renders YYYY-MM-DD or RFC 3339 timestamps cleanly (e.g. "Jan 12, 2027").
export function formatShortDate(value: string | undefined | null): string {
  if (!value) return '—'
  const isoDate = /^(\d{4})-(\d{2})-(\d{2})/.exec(value.trim())
  if (isoDate) {
    const year = Number(isoDate[1])
    const month = Number(isoDate[2]) - 1
    const day = Number(isoDate[3])
    if (month >= 0 && month < 12 && day >= 1 && day <= 31) {
      return `${SHORT_MONTHS[month]} ${day}, ${year}`
    }
  }
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) return value
  return `${SHORT_MONTHS[parsed.getUTCMonth()]} ${parsed.getUTCDate()}, ${parsed.getUTCFullYear()}`
}

export function formatHours(hours: number): string {
  const rounded = Math.trunc(hours)
  return `${rounded}h`
}

export function formatSignedHours(hours: number): string {
  const rounded = Math.trunc(hours)
  return rounded > 0 ? `+${rounded}h` : `${rounded}h`
}

export function formatDateRange(startDate: string, endDate: string): string {
  if (startDate === endDate) return formatShortDate(startDate)
  return `${formatShortDate(startDate)} – ${formatShortDate(endDate)}`
}

export function leaveTypeLabel(leaveType: string): string {
  const labels: Record<string, string> = {
    pto: 'PTO',
    sick: 'Sick',
    parental: 'Parental',
    bereavement: 'Bereavement',
    unpaid: 'Unpaid',
    sabbatical: 'Sabbatical',
  }
  return labels[leaveType] ?? leaveType
}

export function statusTone(status: string): 'success' | 'warning' | 'danger' | 'muted' {
  switch (status) {
    case 'approved':
    case 'Ready':
      return 'success'
    case 'pending':
    case 'Pending':
      return 'warning'
    case 'denied':
    case 'Failed':
      return 'danger'
    case 'cancelled':
    case 'Deleting':
    default:
      return 'muted'
  }
}

export function ledgerTone(kind: LedgerKind): 'success' | 'warning' | 'danger' | 'muted' {
  switch (kind) {
    case 'refund':
      return 'success'
    case 'usage':
      return 'warning'
    case 'accrual':
    case 'carryover':
    case 'adjustment':
    default:
      return 'muted'
  }
}

// computeWorkingDays mirrors the Go backend's exact integer Mon-Fri working-day calculation.
export function computeWorkingDays(startDate: string, endDate: string, holidays: readonly string[] = []): number {
  const s = /^(\d{4})-(\d{2})-(\d{2})$/.exec(startDate)
  const e = /^(\d{4})-(\d{2})-(\d{2})$/.exec(endDate)
  if (!s || !e) return 0
  const start = new Date(Date.UTC(Number(s[1]), Number(s[2]) - 1, Number(s[3])))
  const end = new Date(Date.UTC(Number(e[1]), Number(e[2]) - 1, Number(e[3])))
  if (end < start) return 0
  const holidaySet = new Set(holidays)
  let days = 0
  for (let d = new Date(start); d <= end; d.setUTCDate(d.getUTCDate() + 1)) {
    const wd = d.getUTCDay()
    if (wd === 0 || wd === 6) continue
    const key = d.toISOString().slice(0, 10)
    if (holidaySet.has(key)) continue
    days++
  }
  return days
}

export function addDaysISO(dateISO: string, days: number): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dateISO)
  const d = m ? new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]))) : new Date()
  d.setUTCDate(d.getUTCDate() + days)
  return d.toISOString().slice(0, 10)
}

export function parseHolidays(text: string): string[] {
  return [...new Set(text.split(/[\n,]/).map(s => s.trim()).filter(s => /^\d{4}-\d{2}-\d{2}$/.test(s)))]
}

export function slugifyName(text: string): string {
  return text
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
}

export function newLeavePolicy(name: string, spec: NonNullable<LeavePolicy['spec']>): LeavePolicy {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'LeavePolicy',
    metadata: { name },
    spec,
  }
}

export function newEmployeeBalance(name: string, spec: NonNullable<EmployeeBalance['spec']>): EmployeeBalance {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'EmployeeBalance',
    metadata: { name },
    spec,
  }
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
