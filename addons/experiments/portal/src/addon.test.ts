import { describe, expect, it } from 'vitest'
import {
  directionLabel,
  elementTag,
  estimateSampleSizeLocal,
  formatPValue,
  formatPct,
  formatSignedPct,
  pluralize,
  sourceTypeLabel,
  stateLabel,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses the console attribute or falls back to railgrid-addon-experiments', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-exp-1234' }))).toBe('railgrid-addon-exp-1234')
    expect(elementTag(null)).toBe('railgrid-addon-experiments')
  })
})

describe('formatting helpers', () => {
  it('pluralizes singular and plural counts correctly', () => {
    expect(pluralize(0, 'experiment')).toBe('experiments')
    expect(pluralize(1, 'experiment')).toBe('experiment')
    expect(pluralize(2, 'experiment')).toBe('experiments')
    expect(pluralize(1, 'exposure')).toBe('exposure')
    expect(pluralize(4, 'exposure')).toBe('exposures')
  })

  it('formats percentage, signed lift, and p-value edge cases cleanly', () => {
    expect(formatPct(14.234, 1)).toBe('14.2%')
    expect(formatPct(0, 2)).toBe('0.00%')
    expect(formatPct(Number.NaN, 1)).toBe('0.0%')
    expect(formatPct(Number.POSITIVE_INFINITY, 1)).toBe('0.0%')

    expect(formatSignedPct(48.34, 1)).toBe('+48.3%')
    expect(formatSignedPct(-11.04, 1)).toBe('-11.0%')
    expect(formatSignedPct(0, 1)).toBe('0.0%')
    expect(formatSignedPct(Number.NaN, 1)).toBe('0.0%')

    expect(formatPValue(0)).toBe('<0.0001')
    expect(formatPValue(0.00001)).toBe('<0.0001')
    expect(formatPValue(0.0001)).toBe('0.0001')
    expect(formatPValue(0.04996)).toBe('0.0500')
    expect(formatPValue(1)).toBe('1.0000')
    expect(formatPValue(Number.NaN)).toBe('1.0000')
  })

  it('labels experiment states, metric directions, and metric sources', () => {
    expect(stateLabel('running')).toBe('Running')
    expect(stateLabel('paused')).toBe('Paused')
    expect(stateLabel('concluded')).toBe('Concluded')
    expect(stateLabel('draft')).toBe('Draft')
    expect(stateLabel(undefined)).toBe('Draft')
    expect(directionLabel('lower_is_better')).toBe('Lower is better')
    expect(directionLabel('higher_is_better')).toBe('Higher is better')
    expect(directionLabel(undefined)).toBe('Higher is better')
    expect(sourceTypeLabel('semantic-ai')).toBe('Semantic AI')
    expect(sourceTypeLabel('data-warehouse')).toBe('Data Warehouse')
    expect(sourceTypeLabel('native')).toBe('Native SDK')
  })
})

describe('estimateSampleSizeLocal', () => {
  it('matches frequentist two-proportion textbook sample size', () => {
    const est = estimateSampleSizeLocal({
      baselineRatePct: 10,
      mdeRelativePct: 10,
      confidenceLevel: 0.95,
      power: 0.8,
      numVariants: 2,
      dailyTraffic: 5000,
      allocationPct: 100,
    })
    expect(est.requiredPerVariant).toBeGreaterThan(14000)
    expect(est.requiredPerVariant).toBeLessThan(15500)
    expect(est.totalRequired).toBe(est.requiredPerVariant * 2)
    expect(est.estimatedDays).toBe(6)
  })

  it('handles zero daily traffic, multi-variant splits, and low allocation safely', () => {
    const noTraffic = estimateSampleSizeLocal({
      baselineRatePct: 5,
      mdeRelativePct: 20,
      confidenceLevel: 0.99,
      power: 0.9,
      numVariants: 4,
      dailyTraffic: 0,
      allocationPct: 25,
    })
    expect(noTraffic.estimatedDays).toBeUndefined()
    expect(noTraffic.numVariants).toBe(4)
    expect(noTraffic.totalRequired).toBe(noTraffic.requiredPerVariant * 4)

    const partialAlloc = estimateSampleSizeLocal({
      baselineRatePct: 10,
      mdeRelativePct: 10,
      confidenceLevel: 0.95,
      power: 0.8,
      numVariants: 2,
      dailyTraffic: 5000,
      allocationPct: 25,
    })
    expect(partialAlloc.estimatedDays).toBeGreaterThanOrEqual(24)

    const clamped = estimateSampleSizeLocal({
      baselineRatePct: 0,
      mdeRelativePct: 0,
      confidenceLevel: 2,
      power: -1,
      numVariants: 1,
      allocationPct: 250,
    })
    expect(clamped.baselineRatePct).toBeCloseTo(0.01, 4)
    expect(clamped.confidenceLevel).toBe(0.95)
    expect(clamped.power).toBe(0.8)
    expect(clamped.numVariants).toBe(2)
    expect(clamped.allocationPct).toBe(100)
    expect(clamped.requiredPerVariant).toBeGreaterThan(0)
  })
})
