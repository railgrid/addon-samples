import { describe, expect, it } from 'vitest'
import {
  elementTag,
  formatBpsPercent,
  formatCurrencyCents,
  formatShortDate,
  newVendorObject,
  parseUsdToCents,
  pluralize,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element or falls back to railgrid-addon-vendors', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-custom-123' }))).toBe('railgrid-addon-custom-123')
    expect(elementTag(null)).toBe('railgrid-addon-vendors')
  })
})

describe('formatting helpers', () => {
  it('formats currency cents exactly', () => {
    expect(formatCurrencyCents(0)).toBe('$0')
    expect(formatCurrencyCents(12500000)).toBe('$125,000')
    expect(formatCurrencyCents(123456)).toBe('$1,234.56')
    expect(formatCurrencyCents(-5050)).toBe('-$50.50')
  })

  it('formats basis points as percentages', () => {
    expect(formatBpsPercent(0)).toBe('0%')
    expect(formatBpsPercent(10000)).toBe('100%')
    expect(formatBpsPercent(8571)).toBe('85.71%')
  })

  it('formats short dates without raw millisecond timestamps', () => {
    expect(formatShortDate('2027-01-15')).toBe('Jan 15, 2027')
    expect(formatShortDate('2026-12-29T08:47:59.123Z')).toBe('Dec 29, 2026')
    expect(formatShortDate('')).toBe('—')
  })

  it('pluralizes cleanly', () => {
    expect(pluralize(0, 'vendor')).toBe('0 vendors')
    expect(pluralize(1, 'vendor')).toBe('1 vendor')
    expect(pluralize(3, 'vendor')).toBe('3 vendors')
    expect(pluralize(2, 'category', 'categories')).toBe('2 categories')
  })

  it('parses USD inputs to exact integer cents', () => {
    expect(parseUsdToCents('')).toBe(0)
    expect(parseUsdToCents('$48,000')).toBe(4800000)
    expect(parseUsdToCents('1250.95')).toBe(125095)
    expect(() => parseUsdToCents('-10')).toThrow()
    expect(() => parseUsdToCents('12.345')).toThrow()
  })

  it('builds a Vendor object with exact group/version/kind', () => {
    const v = newVendorObject('datadog', { displayName: 'Datadog', category: 'infrastructure', annualSpendCents: 4800000 })
    expect(v).toEqual({
      apiVersion: 'vendors.samples.railgrid.ai/v1alpha1',
      kind: 'Vendor',
      metadata: { name: 'datadog' },
      spec: { displayName: 'Datadog', category: 'infrastructure', annualSpendCents: 4800000 },
    })
  })
})
