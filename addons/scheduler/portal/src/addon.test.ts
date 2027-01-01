import { describe, expect, it } from 'vitest'
import { elementTag, formatMinutes, formatWindowSummary, parseTimeToMinutes, pluralize } from './addon'

describe('addon helpers', () => {
  it('resolves default and overridden element tags', () => {
    expect(elementTag(null)).toBe('railgrid-addon-scheduler')
    expect(elementTag({ getAttribute: () => 'custom-scheduler-el' })).toBe('custom-scheduler-el')
  })

  it('pluralizes counts properly', () => {
    expect(pluralize(0, 'booking')).toBe('0 bookings')
    expect(pluralize(1, 'booking')).toBe('1 booking')
    expect(pluralize(3, 'schedule')).toBe('3 schedules')
  })

  it('formats minutes and groups consecutive availability windows', () => {
    expect(formatMinutes(540)).toBe('09:00')
    expect(parseTimeToMinutes('17:30')).toBe(1050)
    const lines = formatWindowSummary([1, 2, 3, 4, 5].map(dayOfWeek => ({ dayOfWeek, startMinute: 540, endMinute: 1020 })))
    expect(lines).toEqual(['Mon–Fri 09:00–17:00'])
  })
})
