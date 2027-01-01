import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'scheduler.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const eventTypesRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'eventtypes' }
export const schedulesRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'availabilityschedules' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const slotsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'slots' }
export const bookingsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'bookings' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const BUILD_NAME = 'scheduler'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface AvailabilityWindow {
  dayOfWeek: number
  startMinute: number
  endMinute: number
}

export interface AvailabilitySchedule extends KubeObject {
  spec?: {
    displayName?: string
    hostEmail?: string
    timezone?: string
    windows?: AvailabilityWindow[]
    blockedDates?: string[]
  }
  status?: {
    weeklyHours?: number
    eventTypeCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export type LocationType = 'video' | 'phone' | 'in_person' | 'custom'
export type ColorToken = 'accent' | 'success' | 'info' | 'warning'

export interface EventType extends KubeObject {
  spec?: {
    title?: string
    slug?: string
    description?: string
    scheduleRef?: string
    hostEmail?: string
    durationMinutes?: number
    bufferBeforeMinutes?: number
    bufferAfterMinutes?: number
    maxPerDay?: number
    locationType?: LocationType
    locationValue?: string
    active?: boolean
    colorToken?: ColorToken
  }
  status?: {
    upcomingBookings?: number
    totalBookings?: number
    cancelledCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface EventTypeSummary {
  name: string
  title: string
  slug: string
  description?: string
  scheduleRef: string
  hostEmail: string
  durationMinutes: number
  bufferBeforeMinutes: number
  bufferAfterMinutes: number
  maxPerDay: number
  locationType: LocationType
  locationValue?: string
  active: boolean
  colorToken: ColorToken
  upcomingBookings: number
  totalBookings: number
  cancelledCount: number
}

export type BookingStatus = 'confirmed' | 'rescheduled' | 'cancelled'

export interface Booking {
  id: string
  eventTypeUid: string
  eventTypeName: string
  hostEmail: string
  guestName: string
  guestEmail: string
  guestTimezone: string
  startsAt: string
  endsAt: string
  bufferBeforeMin: number
  bufferAfterMin: number
  status: BookingStatus
  notes?: string
  cancelReason?: string
  createdAt: string
  updatedAt: string
}

export interface Slot {
  startsAt: string
  endsAt: string
  displayStart: string
  displayEnd: string
  date: string
  timezone: string
}

export interface DailyUtilization {
  date: string
  label: string
  count: number
  cancelled: number
  bookedMinutes: number
}

export interface EventTypeUtilization {
  name: string
  title: string
  colorToken: ColorToken
  bookings: number
  upcoming: number
  bookedMinutes: number
  sharePct: number
}

export interface WeeklyUtilization {
  daily: DailyUtilization[]
  totalBookings: number
  totalBookedMinutes: number
  weeklyCapacityMinutes: number
  fillRatePct: number
  cancelRatePct: number
  topEventTypes: EventTypeUtilization[]
}

export interface OverviewResponse {
  activeEventTypes: number
  totalEventTypes: number
  upcomingBookings: number
  bookingsLast7d: number
  cancellationRate: number
  totalBookings: number
  cancelledCount: number
  schedulesCount: number
  eventTypes: EventTypeSummary[]
  nextBookings: Booking[]
  utilization?: WeeklyUtilization
}

export interface WorksuiteIntegrationStatus {
  available: boolean
  documentCount: number
  libraryCount: number
  libraries?: string[]
  defaultLibrary?: string
  reason?: string
}

export interface AgentsIntegrationStatus {
  available: boolean
  agentCount: number
  runCount: number
  agents?: string[]
  reason?: string
}

export interface IntegrationsResponse {
  worksuite: WorksuiteIntegrationStatus
  agents: AgentsIntegrationStatus
}

export interface MeetingDocResult {
  available: boolean
  library: string
  document?: Record<string, unknown>
  documentName?: string
  title: string
  previewMarkdown?: string
  reason?: string
}

export interface SlotsResponse {
  eventType: string
  hostTimezone: string
  timezone: string
  date: string
  days: number
  slots: Slot[]
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export const DAY_LABELS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'] as const

export const TIMEZONE_OPTIONS = [
  { value: 'UTC', label: 'UTC' },
  { value: 'America/Los_Angeles', label: 'America/Los_Angeles (PT)' },
  { value: 'America/Denver', label: 'America/Denver (MT)' },
  { value: 'America/Chicago', label: 'America/Chicago (CT)' },
  { value: 'America/New_York', label: 'America/New_York (ET)' },
  { value: 'Europe/London', label: 'Europe/London (GMT/BST)' },
  { value: 'Europe/Berlin', label: 'Europe/Berlin (CET)' },
  { value: 'Asia/Tokyo', label: 'Asia/Tokyo (JST)' },
  { value: 'Asia/Singapore', label: 'Asia/Singapore (SGT)' },
  { value: 'Australia/Sydney', label: 'Australia/Sydney (AEST)' },
] as const

export function pluralize(count: number, singular: string, plural = `${singular}s`): string {
  return `${count} ${count === 1 ? singular : plural}`
}

export function formatMinutes(mins: number): string {
  const clamped = Math.max(0, Math.min(1440, mins))
  const h = Math.floor(clamped / 60)
  const m = clamped % 60
  return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`
}

export function parseTimeToMinutes(hhmm: string): number {
  const [hStr, mStr] = hhmm.split(':')
  const h = Number(hStr)
  const m = Number(mStr)
  if (!Number.isFinite(h) || !Number.isFinite(m)) return 0
  return Math.max(0, Math.min(1440, h * 60 + m))
}

export function formatWindowSummary(windows: AvailabilityWindow[] | undefined): string[] {
  if (!windows?.length) return ['No recurring hours configured']
  const sorted = [...windows].sort((a, b) => a.dayOfWeek - b.dayOfWeek || a.startMinute - b.startMinute)
  const groups: Array<{ days: number[]; start: number; end: number }> = []
  for (const w of sorted) {
    const prev = groups[groups.length - 1]
    if (
      prev &&
      prev.start === w.startMinute &&
      prev.end === w.endMinute &&
      prev.days[prev.days.length - 1] === w.dayOfWeek - 1
    ) {
      prev.days.push(w.dayOfWeek)
    } else {
      groups.push({ days: [w.dayOfWeek], start: w.startMinute, end: w.endMinute })
    }
  }
  return groups.map(g => {
    const label =
      g.days.length > 1
        ? `${DAY_LABELS[g.days[0]]}–${DAY_LABELS[g.days[g.days.length - 1]]}`
        : DAY_LABELS[g.days[0]]
    return `${label} ${formatMinutes(g.start)}–${formatMinutes(g.end)}`
  })
}

export function locationLabel(type: string | undefined): string {
  switch (type) {
    case 'phone':
      return 'Phone'
    case 'in_person':
      return 'In person'
    case 'custom':
      return 'Custom'
    default:
      return 'Video'
  }
}

export function formatDateTime(iso: string, timezone?: string, hour12 = false): string {
  try {
    const dt = new Date(iso)
    return new Intl.DateTimeFormat('en-US', {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
      hour12,
      timeZone: timezone || undefined,
    }).format(dt)
  } catch {
    return iso
  }
}

export function formatSlotTime(iso: string, timezone?: string, hour12 = false): string {
  try {
    const dt = new Date(iso)
    return new Intl.DateTimeFormat('en-US', {
      hour: hour12 ? 'numeric' : '2-digit',
      minute: '2-digit',
      hour12,
      timeZone: timezone || undefined,
    }).format(dt)
  } catch {
    return iso.slice(11, 16)
  }
}

export function formatDateHeading(dateStr: string): string {
  try {
    const [y, m, d] = dateStr.split('-').map(Number)
    const dt = new Date(Date.UTC(y, (m || 1) - 1, d || 1, 12, 0, 0))
    return new Intl.DateTimeFormat('en-US', {
      weekday: 'long',
      month: 'short',
      day: 'numeric',
      timeZone: 'UTC',
    }).format(dt)
  } catch {
    return dateStr
  }
}

export function todayDateString(): string {
  const d = new Date()
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}
