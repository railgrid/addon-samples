import { describe, expect, it } from 'vitest'
import type { Experiment, ExperimentResults, ExperimentSummary } from '../addon'
import {
  conflictPeers,
  conflictsForExperiment,
  detectExperimentOverlaps,
  rebalanceWeightsEvenly,
  shouldFocusSearchOnSlash,
  synthesizeShipDecision,
  validateRebalanceWeights,
  weightsChanged,
} from './analysis'

function makeSummary(overrides: Partial<ExperimentSummary> & { name: string }): ExperimentSummary {
  return {
    displayName: overrides.name,
    state: 'running',
    owner: 'growth',
    primaryMetricRef: 'checkout-conversion',
    trafficAllocationPct: 100,
    targetSampleSize: 2000,
    totalExposures: 500,
    totalConversions: 80,
    bestLiftPct: '+5.0%',
    bestLiftValue: 5.0,
    pValue: '0.4200',
    significant: false,
    sampleRatioMismatch: false,
    ...overrides,
  }
}

function makeResults(overrides?: Partial<ExperimentResults>): ExperimentResults {
  return {
    experimentName: 'one-click-checkout',
    displayName: 'One-Click Checkout Drawer',
    state: 'running',
    primaryMetricRef: 'checkout-conversion',
    confidenceLevel: 0.95,
    trafficAllocationPct: 100,
    targetSampleSize: 2000,
    totalExposures: 1739,
    totalConversions: 318,
    overallRatePct: 18.29,
    bestVariantKey: 'drawer',
    bestLiftPct: '+39.9%',
    bestLiftValue: 39.9,
    bestCiLower: 14.8,
    bestCiUpper: 65.0,
    bestPower: 0.91,
    pValue: '0.0010',
    pValueFloat: 0.001,
    significant: true,
    sampleRatioMismatch: false,
    srmWarning: false,
    srmChiSquared: 0.01,
    srmPValue: 0.905,
    variants: [],
    dailyTrend: [],
    metricResults: [
      {
        metricRef: 'checkout-conversion',
        displayName: 'Checkout Conversion Rate',
        role: 'primary',
        direction: 'higher_is_better',
        unit: 'percent',
        sourceType: 'native',
        variants: [
          {
            variantKey: 'drawer',
            variantName: 'Inline Drawer',
            exposures: 867,
            conversions: 185,
            controlRatePct: 15.25,
            treatRatePct: 21.34,
            relativeLiftPct: 39.9,
            absoluteLiftPct: 6.09,
            ciLower: 14.8,
            ciUpper: 65.0,
            zScore: 3.29,
            pValue: 0.001,
            observedPower: 0.91,
            significant: true,
            outcome: 'win',
          },
        ],
      },
      {
        metricRef: 'checkout-error-rate',
        displayName: 'Checkout API Error Rate',
        role: 'guardrail',
        direction: 'lower_is_better',
        unit: 'percent',
        sourceType: 'data-warehouse',
        variants: [
          {
            variantKey: 'drawer',
            variantName: 'Inline Drawer',
            exposures: 867,
            conversions: 20,
            controlRatePct: 2.5,
            treatRatePct: 2.31,
            relativeLiftPct: -7.6,
            absoluteLiftPct: -0.19,
            ciLower: -40.0,
            ciUpper: 24.8,
            zScore: -0.26,
            pValue: 0.79,
            observedPower: 0.06,
            significant: false,
            outcome: 'neutral',
          },
        ],
      },
    ],
    ...overrides,
  }
}

const baseExp: Experiment = {
  apiVersion: 'experiments.samples.railgrid.ai/v1alpha1',
  kind: 'Experiment',
  metadata: { name: 'one-click-checkout' },
  spec: {
    displayName: 'One-Click Checkout Drawer',
    primaryMetricRef: 'checkout-conversion',
    guardrailMetricRefs: ['checkout-error-rate'],
    state: 'running',
    trafficAllocationPct: 100,
    targetSampleSize: 2000,
    confidenceLevel: 0.95,
    variants: [
      { key: 'control', name: 'Control', weight: 50, isControl: true },
      { key: 'drawer', name: 'Inline Drawer', weight: 50 },
    ],
  },
}

describe('detectExperimentOverlaps', () => {
  it('detects high-severity featureFlagKey and medium-severity repositoryRef conflicts among running experiments only', () => {
    const list: ExperimentSummary[] = [
      makeSummary({ name: 'exp-a', displayName: 'Checkout Drawer', state: 'running', repositoryRef: 'storefront', featureFlagKey: 'ff_checkout_flow' }),
      makeSummary({ name: 'exp-b', displayName: 'Checkout Express', state: 'running', repositoryRef: 'STOREFRONT ', featureFlagKey: 'FF_CHECKOUT_FLOW' }),
      makeSummary({ name: 'exp-c', displayName: 'Paused Test', state: 'paused', repositoryRef: 'storefront', featureFlagKey: 'ff_checkout_flow' }),
      makeSummary({ name: 'exp-d', displayName: 'Draft Test', state: 'draft', repositoryRef: 'storefront', featureFlagKey: 'ff_checkout_flow' }),
      makeSummary({ name: 'exp-e', displayName: 'Concluded Test', state: 'concluded', repositoryRef: 'storefront', featureFlagKey: 'ff_checkout_flow' }),
      makeSummary({ name: 'exp-f', displayName: 'Standalone Running', state: 'running', repositoryRef: 'docs-site', featureFlagKey: 'ff_docs_nav' }),
    ]

    const res = detectExperimentOverlaps(list)
    expect(res.conflicts).toHaveLength(2)
    expect(res.conflicts[0]).toMatchObject({
      kind: 'featureFlagKey',
      value: 'ff_checkout_flow',
      severity: 'high',
    })
    expect(res.conflicts[0].experiments.map(e => e.name)).toEqual(['exp-a', 'exp-b'])
    expect(res.conflicts[1]).toMatchObject({
      kind: 'repositoryRef',
      value: 'storefront',
      severity: 'medium',
    })
    expect(res.affectedExperimentCount).toBe(2)
    expect(res.byExperiment['exp-a']).toHaveLength(2)
    expect(res.byExperiment['exp-c']).toBeUndefined()
    expect(res.byExperiment['exp-f']).toBeUndefined()

    const forA = conflictsForExperiment(list, 'exp-a')
    expect(forA).toHaveLength(2)
    expect(conflictPeers(forA[0], 'exp-a').map(p => p.name)).toEqual(['exp-b'])
  })

  it('ignores empty or whitespace-only refs and returns zero conflicts when running experiments are disjoint', () => {
    const list: ExperimentSummary[] = [
      makeSummary({ name: 'exp-1', state: 'running', repositoryRef: '  ', featureFlagKey: '' }),
      makeSummary({ name: 'exp-2', state: 'running', repositoryRef: '', featureFlagKey: undefined }),
      makeSummary({ name: 'exp-3', state: 'running', repositoryRef: 'repo-a', featureFlagKey: 'ff_a' }),
      makeSummary({ name: 'exp-4', state: 'running', repositoryRef: 'repo-b', featureFlagKey: 'ff_b' }),
    ]
    const res = detectExperimentOverlaps(list)
    expect(res.conflicts).toHaveLength(0)
    expect(res.affectedExperimentCount).toBe(0)
  })
})

describe('synthesizeShipDecision', () => {
  it('returns Ship Treatment on significant primary win with clean guardrails and balanced SRM', () => {
    const d = synthesizeShipDecision(baseExp, makeResults())
    expect(d.code).toBe('ship_treatment')
    expect(d.tone).toBe('success')
    expect(d.headline).toBe('Ship Treatment')
    expect(d.actionTab).toBe('rollout')
    expect(d.summary).toContain('drawer')
    expect(d.summary).toContain('+39.9%')
    expect(d.evidence).toHaveLength(4)
  })

  it('prioritizes Hold — SRM Detected over significant primary lift', () => {
    const d = synthesizeShipDecision(
      baseExp,
      makeResults({
        sampleRatioMismatch: true,
        srmWarning: true,
        srmChiSquared: 42.92,
        srmPValue: 0.000000000057,
      }),
    )
    expect(d.code).toBe('hold_srm')
    expect(d.tone).toBe('warning')
    expect(d.headline).toBe('Hold — SRM Detected')
    expect(d.actionTab).toBe('debugger')
    expect(d.summary).toContain('42.92')
    expect(d.summary).toContain('<0.0001')
    expect(d.evidence[0].tone).toBe('neutral')
    expect(d.evidence[1].tone).toBe('warning')
  })

  it('prioritizes Hold — Guardrail Regressed over primary win when SRM is balanced', () => {
    const base = makeResults()
    const d = synthesizeShipDecision(
      baseExp,
      makeResults({
        metricResults: [
          base.metricResults![0],
          {
            ...base.metricResults![1],
            variants: [
              {
                ...base.metricResults![1].variants[0],
                relativeLiftPct: 185.0,
                pValue: 0.0003,
                significant: true,
                outcome: 'regression',
              },
            ],
          },
        ],
      }),
    )
    expect(d.code).toBe('hold_guardrail')
    expect(d.tone).toBe('danger')
    expect(d.headline).toBe('Hold — Guardrail Regressed')
    expect(d.summary).toContain('Checkout API Error Rate')
  })

  it('returns Rollback — Regression on significant primary regression and honors lower_is_better direction', () => {
    const reg = synthesizeShipDecision(
      baseExp,
      makeResults({
        bestLiftPct: '-19.4%',
        bestLiftValue: -19.4,
        significant: true,
        pValue: '0.0021',
        metricResults: [],
      }),
      'higher_is_better',
    )
    expect(reg.code).toBe('rollback_regression')
    expect(reg.headline).toBe('Rollback — Regression')

    // For lower_is_better (e.g., error rate / latency), negative lift IS a win!
    const lowerBetterWin = synthesizeShipDecision(
      baseExp,
      makeResults({
        bestLiftPct: '-22.0%',
        bestLiftValue: -22.0,
        significant: true,
        pValue: '0.0015',
        metricResults: [],
      }),
      'lower_is_better',
    )
    expect(lowerBetterWin.code).toBe('ship_treatment')
    expect(lowerBetterWin.headline).toBe('Ship Treatment')

    // And positive lift on lower_is_better is a regression!
    const lowerBetterReg = synthesizeShipDecision(
      baseExp,
      makeResults({
        bestLiftPct: '+18.5%',
        bestLiftValue: 18.5,
        significant: true,
        pValue: '0.0040',
        metricResults: [],
      }),
      'lower_is_better',
    )
    expect(lowerBetterReg.code).toBe('rollback_regression')
  })

  it('returns Keep Collecting for inconclusive or zero-exposure experiments', () => {
    const zero = synthesizeShipDecision(
      baseExp,
      makeResults({
        totalExposures: 0,
        totalConversions: 0,
        bestLiftPct: '0.0%',
        bestLiftValue: 0,
        pValue: '1.0000',
        significant: false,
        srmPValue: 1,
        metricResults: [],
      }),
    )
    expect(zero.code).toBe('keep_collecting')
    expect(zero.headline).toBe('Keep Collecting')
    expect(zero.summary).toContain('No exposures recorded yet')

    const collecting = synthesizeShipDecision(
      baseExp,
      makeResults({
        totalExposures: 600,
        targetSampleSize: 2000,
        bestLiftPct: '+6.2%',
        bestLiftValue: 6.2,
        pValue: '0.4120',
        significant: false,
        metricResults: [],
      }),
    )
    expect(collecting.code).toBe('keep_collecting')
    expect(collecting.summary).toContain('1,400 exposures remaining')
  })
})

describe('shouldFocusSearchOnSlash', () => {
  it('activates on bare "/" outside form fields and ignores inputs/modifiers', () => {
    expect(shouldFocusSearchOnSlash({ key: '/', targetTagName: 'BODY' })).toBe(true)
    expect(shouldFocusSearchOnSlash({ key: '/', targetTagName: 'DIV' })).toBe(true)
    expect(shouldFocusSearchOnSlash({ key: '/', targetTagName: 'INPUT' })).toBe(false)
    expect(shouldFocusSearchOnSlash({ key: '/', targetTagName: 'TEXTAREA' })).toBe(false)
    expect(shouldFocusSearchOnSlash({ key: '/', targetTagName: 'SELECT' })).toBe(false)
    expect(shouldFocusSearchOnSlash({ key: '/', targetTagName: 'DIV', targetContentEditable: true })).toBe(false)
    expect(shouldFocusSearchOnSlash({ key: '/', ctrlKey: true, targetTagName: 'BODY' })).toBe(false)
    expect(shouldFocusSearchOnSlash({ key: '/', metaKey: true, targetTagName: 'BODY' })).toBe(false)
    expect(shouldFocusSearchOnSlash({ key: 'k', targetTagName: 'BODY' })).toBe(false)
  })
})

describe('traffic split rebalance validation & helpers', () => {
  it('accepts valid positive integer weights summing to exactly 100%', () => {
    expect(
      validateRebalanceWeights([
        { key: 'control', weight: 50 },
        { key: 'drawer', weight: 50 },
      ]),
    ).toEqual({ valid: true, total: 100 })

    expect(
      validateRebalanceWeights([
        { key: 'control', weight: 34 },
        { key: 'v1', weight: 33 },
        { key: 'v2', weight: 33 },
      ]),
    ).toEqual({ valid: true, total: 100 })
  })

  it('rejects negative numbers, zero, floats, NaN, <2 variants, and sums != 100', () => {
    expect(validateRebalanceWeights([{ key: 'only', weight: 100 }]).valid).toBe(false)

    const neg = validateRebalanceWeights([
      { key: 'control', weight: -10 },
      { key: 'drawer', weight: 110 },
    ])
    expect(neg.valid).toBe(false)
    expect(neg.error).toContain('cannot be negative')

    const zero = validateRebalanceWeights([
      { key: 'control', weight: 0 },
      { key: 'drawer', weight: 100 },
    ])
    expect(zero.valid).toBe(false)
    expect(zero.error).toContain('at least 1%')

    const floatVal = validateRebalanceWeights([
      { key: 'control', weight: 50.5 },
      { key: 'drawer', weight: 49.5 },
    ])
    expect(floatVal.valid).toBe(false)
    expect(floatVal.error).toContain('whole number')

    const nanVal = validateRebalanceWeights([
      { key: 'control', weight: Number.NaN },
      { key: 'drawer', weight: 100 },
    ])
    expect(nanVal.valid).toBe(false)

    const wrongSum = validateRebalanceWeights([
      { key: 'control', weight: 60 },
      { key: 'drawer', weight: 30 },
    ])
    expect(wrongSum.valid).toBe(false)
    expect(wrongSum.total).toBe(90)
    expect(wrongSum.error).toContain('100%')
  })

  it('distributes weights evenly to 100% and detects weight changes accurately', () => {
    const three = rebalanceWeightsEvenly([
      { key: 'control', weight: 80 },
      { key: 'v1', weight: 10 },
      { key: 'v2', weight: 10 },
    ])
    expect(three.map(v => v.weight)).toEqual([34, 33, 33])
    expect(validateRebalanceWeights(three).valid).toBe(true)

    expect(
      weightsChanged(
        [{ key: 'control', weight: 50 }, { key: 'drawer', weight: 50 }],
        [{ key: 'control', weight: 50 }, { key: 'drawer', weight: 50 }],
      ),
    ).toBe(false)
    expect(
      weightsChanged(
        [{ key: 'control', weight: 50 }, { key: 'drawer', weight: 50 }],
        [{ key: 'control', weight: 25 }, { key: 'drawer', weight: 75 }],
      ),
    ).toBe(true)
  })
})
