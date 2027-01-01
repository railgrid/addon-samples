import { describe, expect, it } from 'vitest'
import { computeLocalProgress, elementTag, formatMetric, pluralize, slugify } from './addon'

describe('addon helpers', () => {
  it('derives elementTag from data attribute or BUILD_NAME', () => {
    expect(elementTag(null)).toBe('railgrid-addon-okrs')
    expect(elementTag({ getAttribute: () => 'custom-okrs-el' })).toBe('custom-okrs-el')
  })

  it('pluralizes cleanly', () => {
    expect(pluralize(1, 'KR')).toBe('KR')
    expect(pluralize(0, 'KR')).toBe('KRs')
    expect(pluralize(3, 'check-in')).toBe('check-ins')
  })

  it('slugifies titles safely', () => {
    expect(slugify('Q1 2027 Enterprise!')).toBe('q1-2027-enterprise')
  })

  it('formats metrics accurately', () => {
    expect(formatMetric('currency_cents', 148000000)).toBe('$1,480,000.00')
    expect(formatMetric('percent', 65)).toBe('65%')
    expect(formatMetric('boolean', 1)).toBe('Done')
    expect(formatMetric('boolean', 0)).toBe('Open')
    expect(formatMetric('number', 210)).toBe('210')
  })

  it('computes increasing and decreasing local progress previews', () => {
    expect(computeLocalProgress('number', 0, 100, 50)).toBe(50)
    expect(computeLocalProgress('number', 500, 100, 300)).toBe(50)
    expect(computeLocalProgress('number', 500, 100, 50)).toBe(100)
    expect(computeLocalProgress('boolean', 0, 1, 1)).toBe(100)
  })
})
