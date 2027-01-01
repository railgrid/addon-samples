import { describe, expect, it } from 'vitest'
import {
  elementTag,
  formatBpsPct,
  formatShortDate,
  formatUSD,
  formatUSDWhole,
  parseDollarsToCents,
  slugifyName,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses console data-railgrid-element or falls back to railgrid-addon-assets', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-assets-abc123' }))).toBe('railgrid-addon-assets-abc123')
    expect(elementTag(null)).toBe('railgrid-addon-assets')
  })
})

describe('formatters', () => {
  it('formats USD cents and whole dollars', () => {
    expect(formatUSD(399900)).toBe('$3,999.00')
    expect(formatUSD(12505)).toBe('$125.05')
    expect(formatUSDWhole(105000)).toBe('$1,050')
  })

  it('formats bps utilization and short dates', () => {
    expect(formatBpsPct(9000)).toBe('90%')
    expect(formatBpsPct(7550)).toBe('75.5%')
    expect(formatShortDate('2026-12-29')).toBe('Dec 29, 2026')
    expect(formatShortDate('2026-12-29T08:19:25.123Z')).toContain('2026')
    expect(formatShortDate('')).toBe('—')
  })

  it('parses dollar strings to integer cents and slugifies names', () => {
    expect(parseDollarsToCents('$1,234.56')).toBe(123456)
    expect(parseDollarsToCents('499')).toBe(49900)
    expect(parseDollarsToCents('invalid')).toBe(-1)
    expect(slugifyName('MacBook Pro 16" M4 Max')).toBe('macbook-pro-16-m4-max')
  })
})
