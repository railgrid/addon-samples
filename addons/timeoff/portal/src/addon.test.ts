import { describe, expect, it } from 'vitest'
import {
  computeWorkingDays,
  elementTag,
  formatDateRange,
  formatHours,
  formatShortDate,
  formatSignedHours,
  leaveTypeLabel,
  parseHolidays,
  pluralize,
  slugifyName,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element or falls back to railgrid-addon-timeoff', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-custom-1234' }))).toBe('railgrid-addon-custom-1234')
    expect(elementTag(null)).toBe('railgrid-addon-timeoff')
  })
})

describe('formatting helpers', () => {
  it('pluralizes cleanly without (s)', () => {
    expect(pluralize(0, 'request')).toBe('0 requests')
    expect(pluralize(1, 'request')).toBe('1 request')
    expect(pluralize(3, 'request')).toBe('3 requests')
    expect(pluralize(1, 'policy', 'policies')).toBe('1 policy')
    expect(pluralize(2, 'policy', 'policies')).toBe('2 policies')
  })

  it('formats short dates without millisecond ISO timestamps', () => {
    expect(formatShortDate('2027-01-12')).toBe('Jan 12, 2027')
    expect(formatShortDate('2027-01-12T14:30:00.000Z')).toBe('Jan 12, 2027')
    expect(formatDateRange('2027-01-12', '2027-01-12')).toBe('Jan 12, 2027')
    expect(formatDateRange('2027-01-12', '2027-01-15')).toBe('Jan 12, 2027 – Jan 15, 2027')
  })

  it('formats exact integer hours', () => {
    expect(formatHours(40)).toBe('40h')
    expect(formatSignedHours(8)).toBe('+8h')
    expect(formatSignedHours(-16)).toBe('-16h')
    expect(leaveTypeLabel('pto')).toBe('PTO')
  })
})

describe('domain helpers', () => {
  it('computes working days excluding weekends and holidays', () => {
    expect(computeWorkingDays('2027-01-04', '2027-01-10', [])).toBe(5)
    expect(computeWorkingDays('2027-01-04', '2027-01-10', ['2027-01-06', '2027-01-09'])).toBe(4)
    expect(computeWorkingDays('2027-01-09', '2027-01-10', [])).toBe(0)
  })

  it('parses holidays and slugifies names', () => {
    expect(parseHolidays('2027-01-01, invalid\n2027-12-25, 2027-01-01')).toEqual(['2027-01-01', '2027-12-25'])
    expect(slugifyName('US Paid Time Off!')).toBe('us-paid-time-off')
  })
})
