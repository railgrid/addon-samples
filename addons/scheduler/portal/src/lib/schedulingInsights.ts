import { formatDateTime, type AvailabilitySchedule, type Booking } from '../addon'

export type HostLoadLevel = 'light' | 'balanced' | 'heavy'

export interface HostLoadRow {
  scheduleName: string
  displayName: string
  hostEmail: string
  timezone: string
  weeklyHours: number
  weeklyCapacityMinutes: number
  upcomingBookings: number
  bookedMinutes: number
  loadPct: number
  level: HostLoadLevel
  nextBookingAt?: string
}

export interface TimezoneStripItem {
  role: 'Guest' | 'Host' | 'UTC'
  timezone: string
  label: string
  subLabel: string
  formatted: string
  sameDay: boolean
}

export const INTAKE_PROMPT_ANNOTATION = 'scheduler.samples.railgrid.ai/intake-prompt'

export function getIntakePrompt(annotations: Record<string, string> | undefined): string {
  const raw = annotations?.[INTAKE_PROMPT_ANNOTATION]
  return typeof raw === 'string' ? raw.trim() : ''
}

export interface InviteBlurbInput {
  title: string
  hostEmail: string
  durationMinutes: number
  locationLabel: string
  locationValue?: string
  timezone?: string
  nextSlotDisplay?: string
  url: string
  intakePrompt?: string
}

/**
 * Formats a concise, copy-ready calendar invite / email blurb for sharing an EventType.
 */
export function buildInviteBlurb(input: InviteBlurbInput): string {
  const lines = [
    `Let's schedule time for ${input.title} (${input.durationMinutes} min).`,
    `Host: ${input.hostEmail}${input.timezone ? ` (${input.timezone})` : ''}`,
    `Location: ${input.locationValue ? `${input.locationLabel} — ${input.locationValue}` : input.locationLabel}`,
  ]
  if (input.nextSlotDisplay) {
    lines.push(`Next open slot: ${input.nextSlotDisplay}`)
  }
  if (input.intakePrompt?.trim()) {
    lines.push(`Before we meet: ${input.intakePrompt.trim()}`)
  }
  lines.push(`Book a time: ${input.url}`)
  return lines.join('\n')
}

export interface FollowUpHint {
  eventTypeName: string
  guestName: string
  guestEmail: string
  guestTimezone?: string
  notes?: string
}

const FOLLOW_UP_STORAGE_KEY = 'scheduler:followup-hint'

/**
 * Computes weekly recurring minutes for an AvailabilitySchedule from its windows.
 */
export function scheduleWeeklyMinutes(schedule: AvailabilitySchedule): number {
  let total = 0
  for (const w of schedule.spec?.windows ?? []) {
    if (w.dayOfWeek >= 0 && w.dayOfWeek <= 6 && w.endMinute > w.startMinute) {
      total += w.endMinute - w.startMinute
    }
  }
  return total
}

/**
 * Rolls up upcoming non-cancelled bookings against each schedule's recurring
 * weekly capacity to compare host load for round-robin balancing.
 */
export function computeHostLoad(
  schedules: readonly AvailabilitySchedule[],
  bookings: readonly Booking[],
  now: Date = new Date(),
): HostLoadRow[] {
  const nowMs = now.getTime()
  const horizonMs = nowMs + 7 * 24 * 60 * 60 * 1000

  const upcomingByHost = new Map<string, Booking[]>()
  for (const b of bookings) {
    if (b.status === 'cancelled') continue
    const startMs = new Date(b.startsAt).getTime()
    const endMs = new Date(b.endsAt).getTime()
    if (Number.isNaN(endMs) || endMs < nowMs) continue
    if (!Number.isNaN(startMs) && startMs > horizonMs) continue
    const host = (b.hostEmail || '').trim().toLowerCase()
    if (!host) continue
    const list = upcomingByHost.get(host) ?? []
    list.push(b)
    upcomingByHost.set(host, list)
  }

  return schedules
    .map(sched => {
      const hostEmail = (sched.spec?.hostEmail || '').trim()
      const hostKey = hostEmail.toLowerCase()
      const hostBookings = upcomingByHost.get(hostKey) ?? []
      hostBookings.sort((a, b) => a.startsAt.localeCompare(b.startsAt))

      let bookedMinutes = 0
      for (const b of hostBookings) {
        const diff = Math.round((new Date(b.endsAt).getTime() - new Date(b.startsAt).getTime()) / 60000)
        if (diff > 0) bookedMinutes += diff
      }

      const capMinutes = scheduleWeeklyMinutes(sched)
      const weeklyHours = capMinutes > 0 ? Math.round((capMinutes / 60) * 10) / 10 : (sched.status?.weeklyHours ?? 0)
      const effectiveCap = capMinutes > 0 ? capMinutes : Math.max(0, weeklyHours * 60)
      const rawPct = effectiveCap > 0 ? (bookedMinutes * 100) / effectiveCap : 0
      const loadPct = Math.min(100, Math.round(rawPct * 10) / 10)

      let level: HostLoadLevel = 'light'
      if (loadPct >= 60) level = 'heavy'
      else if (loadPct >= 25) level = 'balanced'

      return {
        scheduleName: sched.metadata.name,
        displayName: sched.spec?.displayName || sched.metadata.name,
        hostEmail,
        timezone: sched.spec?.timezone || 'UTC',
        weeklyHours,
        weeklyCapacityMinutes: effectiveCap,
        upcomingBookings: hostBookings.length,
        bookedMinutes,
        loadPct,
        level,
        nextBookingAt: hostBookings[0]?.startsAt,
      }
    })
    .sort((a, b) => b.bookedMinutes - a.bookedMinutes || b.upcomingBookings - a.upcomingBookings || a.displayName.localeCompare(b.displayName))
}

function shortTzName(iso: string, timezone: string): string {
  try {
    const parts = new Intl.DateTimeFormat('en-US', {
      timeZone: timezone,
      timeZoneName: 'short',
    }).formatToParts(new Date(iso))
    return parts.find(p => p.type === 'timeZoneName')?.value || timezone
  } catch {
    return timezone
  }
}

function dayKeyInTz(iso: string, timezone: string): string {
  try {
    const parts = new Intl.DateTimeFormat('en-CA', {
      timeZone: timezone,
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    }).formatToParts(new Date(iso))
    const y = parts.find(p => p.type === 'year')?.value ?? ''
    const m = parts.find(p => p.type === 'month')?.value ?? ''
    const d = parts.find(p => p.type === 'day')?.value ?? ''
    return `${y}-${m}-${d}`
  } catch {
    return iso.slice(0, 10)
  }
}

/**
 * Formats a meeting timestamp simultaneously across Guest TZ, Host TZ, and UTC.
 * Distinct roles are always shown in order (`Guest`, `Host`, `UTC`), and if two
 * roles share the same IANA timezone they stay clearly labelled or collapsed
 * via `collapseDuplicates` (defaults to false so all 3 columns always align).
 */
export function formatMultiTimezoneStrip(
  iso: string,
  guestTimezone: string | undefined,
  hostTimezone: string | undefined,
  hour12 = true,
): TimezoneStripItem[] {
  const gTz = (guestTimezone || 'UTC').trim() || 'UTC'
  const hTz = (hostTimezone || 'UTC').trim() || 'UTC'
  const refDay = dayKeyInTz(iso, gTz)

  const entries: Array<{ role: 'Guest' | 'Host' | 'UTC'; timezone: string }> = [
    { role: 'Guest', timezone: gTz },
    { role: 'Host', timezone: hTz },
    { role: 'UTC', timezone: 'UTC' },
  ]

  return entries.map(e => {
    const label = shortTzName(iso, e.timezone)
    const subLabel = label.toUpperCase() === e.role.toUpperCase() ? '' : label
    return {
      role: e.role,
      timezone: e.timezone,
      label,
      subLabel,
      formatted: formatDateTime(iso, e.timezone, hour12),
      sameDay: dayKeyInTz(iso, e.timezone) === refDay,
    }
  })
}

export function saveFollowUpHint(hint: FollowUpHint): void {
  try {
    sessionStorage.setItem(FOLLOW_UP_STORAGE_KEY, JSON.stringify(hint))
  } catch {
    // Ignore storage quota or private-mode restrictions.
  }
}

export function consumeFollowUpHint(eventTypeName: string): FollowUpHint | null {
  try {
    const raw = sessionStorage.getItem(FOLLOW_UP_STORAGE_KEY)
    if (!raw) return null
    const parsed = JSON.parse(raw) as Partial<FollowUpHint>
    if (!parsed || parsed.eventTypeName !== eventTypeName) return null
    if (!parsed.guestName || !parsed.guestEmail) return null
    sessionStorage.removeItem(FOLLOW_UP_STORAGE_KEY)
    return {
      eventTypeName: parsed.eventTypeName,
      guestName: String(parsed.guestName),
      guestEmail: String(parsed.guestEmail),
      guestTimezone: parsed.guestTimezone ? String(parsed.guestTimezone) : undefined,
      notes: parsed.notes ? String(parsed.notes) : undefined,
    }
  } catch {
    return null
  }
}
