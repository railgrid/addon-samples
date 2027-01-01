import type { Booking, EventType } from '../addon'

/**
 * Escapes text per RFC 5545 §3.3.11 (TEXT value type).
 */
export function escapeIcsText(value: string | undefined): string {
  if (!value) return ''
  return value
    .replace(/\\/g, '\\\\')
    .replace(/;/g, '\\;')
    .replace(/,/g, '\\,')
    .replace(/\r\n|\r|\n/g, '\\n')
}

/**
 * Sanitizes a quoted RFC 5545 §3.2 property parameter value (e.g. `CN`).
 */
export function quoteIcsParam(value: string | undefined): string {
  const cleaned = (value ?? '').replace(/["\r\n]/g, ' ').replace(/\s+/g, ' ').trim()
  return `"${cleaned}"`
}

/**
 * Formats an ISO timestamp as an RFC 5545 UTC DATE-TIME (`YYYYMMDDTHHMMSSZ`).
 */
export function formatIcsDateUTC(iso: string): string {
  const dt = new Date(iso)
  if (Number.isNaN(dt.getTime())) {
    throw new Error(`Invalid timestamp for ICS export: ${iso}`)
  }
  const y = String(dt.getUTCFullYear()).padStart(4, '0')
  const m = String(dt.getUTCMonth() + 1).padStart(2, '0')
  const d = String(dt.getUTCDate()).padStart(2, '0')
  const hh = String(dt.getUTCHours()).padStart(2, '0')
  const mm = String(dt.getUTCMinutes()).padStart(2, '0')
  const ss = String(dt.getUTCSeconds()).padStart(2, '0')
  return `${y}${m}${d}T${hh}${mm}${ss}Z`
}

/**
 * Folds an RFC 5545 content line at 75 octets using CRLF + single space continuation.
 */
export function foldIcsLine(line: string): string {
  const encoder = new TextEncoder()
  if (encoder.encode(line).length <= 75) return line
  const parts: string[] = []
  let current = ''
  let currentBytes = 0
  for (const ch of line) {
    const byteLen = encoder.encode(ch).length
    const limit = parts.length === 0 ? 75 : 74
    if (currentBytes + byteLen > limit && current.length > 0) {
      parts.push(current)
      current = ch
      currentBytes = byteLen
    } else {
      current += ch
      currentBytes += byteLen
    }
  }
  if (current.length > 0) parts.push(current)
  return parts.join('\r\n ')
}

export interface BuildBookingIcsOptions {
  eventType?: Pick<EventType, 'spec'> | null
  eventTitle?: string
  locationValue?: string
  dtStampIso?: string
}

/**
 * Builds an RFC 5545 compliant `.ics` calendar invite with CRLF line endings.
 */
export function buildBookingIcs(booking: Booking, options: BuildBookingIcsOptions = {}): string {
  const summaryTitle =
    options.eventTitle || options.eventType?.spec?.title || booking.eventTypeName || 'Scheduled meeting'
  const location = options.locationValue ?? options.eventType?.spec?.locationValue ?? ''
  const dtStamp = formatIcsDateUTC(options.dtStampIso || booking.updatedAt || booking.createdAt || booking.startsAt)
  const dtStart = formatIcsDateUTC(booking.startsAt)
  const dtEnd = formatIcsDateUTC(booking.endsAt)
  const status = booking.status === 'cancelled' ? 'CANCELLED' : 'CONFIRMED'

  const descParts = [`Meeting: ${summaryTitle}`, `Booking ID: ${booking.id}`, `Guest Timezone: ${booking.guestTimezone}`]
  if (booking.notes) descParts.push(`Notes: ${booking.notes}`)
  if (booking.cancelReason) descParts.push(`Cancel Reason: ${booking.cancelReason}`)
  const description = descParts.join('\n')

  const lines = [
    'BEGIN:VCALENDAR',
    'VERSION:2.0',
    'PRODID:-//Railgrid//Scheduler Add-on//EN',
    'CALSCALE:GREGORIAN',
    'METHOD:PUBLISH',
    'BEGIN:VEVENT',
    `UID:${escapeIcsText(booking.id)}@scheduler.samples.railgrid.ai`,
    `DTSTAMP:${dtStamp}`,
    `DTSTART:${dtStart}`,
    `DTEND:${dtEnd}`,
    `SUMMARY:${escapeIcsText(`${summaryTitle} (${booking.guestName})`)}`,
    `DESCRIPTION:${escapeIcsText(description)}`,
    ...(location ? [`LOCATION:${escapeIcsText(location)}`] : []),
    `ORGANIZER:mailto:${booking.hostEmail.replace(/[\r\n]/g, '')}`,
    `ATTENDEE;CN=${quoteIcsParam(booking.guestName)};RSVP=TRUE:mailto:${booking.guestEmail.replace(/[\r\n]/g, '')}`,
    `STATUS:${status}`,
    'END:VEVENT',
    'END:VCALENDAR',
  ]

  return lines.map(foldIcsLine).join('\r\n') + '\r\n'
}

/**
 * Escapes a CSV cell and neutralizes spreadsheet formula injection
 * (`=`, `+`, `-`, `@`, `\t`, `\r`).
 */
export function csvEscapeCell(value: unknown): string {
  let str = value === null || value === undefined ? '' : String(value)
  if (/^\s*[=+\-@\t\r]/.test(str) || /^[=+\-@\t\r]/.test(str)) {
    str = "'" + str
  }
  if (/[",\r\n]/.test(str)) {
    return `"${str.replace(/"/g, '""')}"`
  }
  return str
}

/**
 * Builds a formula-safe RFC 4180 CSV export for bookings.
 */
export function buildBookingsCsv(bookings: readonly Booking[]): string {
  const header = [
    'ID',
    'Event Type',
    'Host Email',
    'Guest Name',
    'Guest Email',
    'Guest Timezone',
    'Starts At (UTC)',
    'Ends At (UTC)',
    'Status',
    'Notes',
    'Cancel Reason',
    'Created At (UTC)',
  ]
  const rows = bookings.map(b => [
    b.id,
    b.eventTypeName,
    b.hostEmail,
    b.guestName,
    b.guestEmail,
    b.guestTimezone,
    b.startsAt,
    b.endsAt,
    b.status,
    b.notes ?? '',
    b.cancelReason ?? '',
    b.createdAt,
  ])
  return [header, ...rows].map(row => row.map(csvEscapeCell).join(',')).join('\r\n') + '\r\n'
}

export function buildBookingEmbedSnippets(title: string, url: string): {
  directLink: string
  htmlIframe: string
  markdownLink: string
} {
  const safeTitle = title.replace(/"/g, '&quot;').replace(/[<>]/g, '')
  const safeUrl = url.replace(/"/g, '%22')
  return {
    directLink: url,
    htmlIframe: `<iframe src="${safeUrl}" title="Book ${safeTitle}" width="100%" height="680" style="border: 1px solid #e7e6f1; border-radius: 6px;" loading="lazy"></iframe>`,
    markdownLink: `[Book ${title.replace(/[\[\]]/g, '')}](${url})`,
  }
}

export function downloadTextFile(filename: string, content: string, mimeType: string): void {
  const blob = new Blob([content], { type: mimeType })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
}
