import { describe, expect, it } from 'vitest'
import type { Booking } from '../addon'
import {
  buildBookingEmbedSnippets,
  buildBookingIcs,
  buildBookingsCsv,
  csvEscapeCell,
  escapeIcsText,
  foldIcsLine,
  formatIcsDateUTC,
} from './exports'

const sampleBooking: Booking = {
  id: 'bk_test_1',
  eventTypeUid: 'et-1',
  eventTypeName: 'product-discovery-30',
  hostEmail: 'maya.chen@acme.io',
  guestName: 'Elena Alvarez, VP',
  guestEmail: 'elena@northstar.dev',
  guestTimezone: 'America/New_York',
  startsAt: '2027-01-04T17:00:00Z',
  endsAt: '2027-01-04T17:30:00Z',
  bufferBeforeMin: 5,
  bufferAfterMin: 10,
  status: 'confirmed',
  notes: 'Line 1; item, \\path\nLine 2',
  createdAt: '2027-01-01T12:00:00Z',
  updatedAt: '2027-01-02T12:00:00Z',
}

describe('RFC 5545 .ics export', () => {
  it('escapes backslash, semicolon, comma, and newlines properly (including literal \\n)', () => {
    expect(escapeIcsText('a\\b;c,d\ne\r\nf')).toBe('a\\\\b\\;c\\,d\\ne\\nf')
    expect(escapeIcsText('C:\\new\\notes')).toBe('C:\\\\new\\\\notes')
    expect(formatIcsDateUTC('2027-01-04T17:00:00Z')).toBe('20270104T170000Z')
  })

  it('folds lines exceeding 75 octets with CRLF + single space', () => {
    const longLine = 'DESCRIPTION:' + 'A'.repeat(120)
    const folded = foldIcsLine(longLine)
    const lines = folded.split('\r\n')
    expect(lines.length).toBeGreaterThan(1)
    expect(lines[0].length).toBeLessThanOrEqual(75)
    expect(lines[1].startsWith(' ')).toBe(true)
  })

  it('generates valid CRLF VCALENDAR with required fields and CANCELLED status', () => {
    const ics = buildBookingIcs(sampleBooking, {
      eventTitle: 'Product Discovery; Deep Dive',
      locationValue: 'https://meet.acme.io/discovery',
    })
    expect(ics.endsWith('\r\n')).toBe(true)
    const rawLines = ics.split('\r\n')
    expect(rawLines[0]).toBe('BEGIN:VCALENDAR')
    expect(rawLines).toContain('VERSION:2.0')
    expect(rawLines).toContain('UID:bk_test_1@scheduler.samples.railgrid.ai')
    expect(rawLines).toContain('DTSTAMP:20270102T120000Z')
    expect(rawLines).toContain('DTSTART:20270104T170000Z')
    expect(rawLines).toContain('DTEND:20270104T173000Z')
    expect(rawLines).toContain('STATUS:CONFIRMED')
    expect(rawLines).toContain('ORGANIZER:mailto:maya.chen@acme.io')
    const unfolded = ics.replace(/\r\n /g, '')
    expect(unfolded).toContain('SUMMARY:Product Discovery\\; Deep Dive (Elena Alvarez\\, VP)')
    expect(unfolded).toContain('ATTENDEE;CN="Elena Alvarez, VP";RSVP=TRUE:mailto:elena@northstar.dev')
    expect(unfolded).toContain('DESCRIPTION:Meeting: Product Discovery\\; Deep Dive\\nBooking ID: bk_test_1')
    expect(unfolded).toContain('Notes: Line 1\\; item\\, \\\\path\\nLine 2')

    const injectedName = buildBookingIcs({ ...sampleBooking, guestName: 'Jane "VP": Ops\r\nEvil' })
    const injectedUnfolded = injectedName.replace(/\r\n /g, '')
    expect(injectedUnfolded).toContain('ATTENDEE;CN="Jane VP : Ops Evil";RSVP=TRUE:mailto:elena@northstar.dev')
    expect(injectedUnfolded).not.toContain('Evil\r\n')

    const cancelled = buildBookingIcs({ ...sampleBooking, status: 'cancelled', cancelReason: 'Conflict' })
    expect(cancelled).toContain('STATUS:CANCELLED\r\n')
    expect(cancelled.replace(/\r\n /g, '')).toContain('Cancel Reason: Conflict')
  })
})

describe('formula-safe CSV export', () => {
  it('neutralizes spreadsheet formula injection prefixes and quotes special chars', () => {
    expect(csvEscapeCell('=CMD("calc")')).toBe(`"'=CMD(""calc"")"`)
    expect(csvEscapeCell('+1-555-0100')).toBe("'+1-555-0100")
    expect(csvEscapeCell('-100')).toBe("'-100")
    expect(csvEscapeCell('@SUM(A1)')).toBe("'@SUM(A1)")
    expect(csvEscapeCell('\tindented')).toBe("'\tindented")
    expect(csvEscapeCell('\rline')).toBe(`"'\rline"`)
    expect(csvEscapeCell(' =1+1')).toBe("' =1+1")
    expect(csvEscapeCell('   @SUM(A1)')).toBe("'   @SUM(A1)")
    expect(csvEscapeCell('normal, value')).toBe('"normal, value"')
    expect(csvEscapeCell('plain')).toBe('plain')
  })

  it('builds RFC 4180 CSV with CRLF rows and neutralized booking fields', () => {
    const csv = buildBookingsCsv([
      { ...sampleBooking, guestName: '=HYPERLINK("https://evil.example","Click")' },
    ])
    const lines = csv.trimEnd().split('\r\n')
    expect(lines).toHaveLength(2)
    expect(lines[0]).toContain('ID,Event Type,Host Email,Guest Name')
    expect(lines[1]).toContain(`"'=HYPERLINK(""https://evil.example"",""Click"")"`)
  })
})

describe('embed snippets', () => {
  it('builds direct link, iframe, and markdown snippets safely', () => {
    const s = buildBookingEmbedSnippets('Discovery <Call> [30m]', 'https://console.example/addons/scheduler/events/demo')
    expect(s.directLink).toBe('https://console.example/addons/scheduler/events/demo')
    expect(s.htmlIframe).toContain('<iframe src="https://console.example/addons/scheduler/events/demo"')
    expect(s.htmlIframe).not.toContain('<Call>')
    expect(s.markdownLink).toBe('[Book Discovery <Call> 30m](https://console.example/addons/scheduler/events/demo)')
  })
})
