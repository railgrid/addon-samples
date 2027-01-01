import { describe, expect, it } from 'vitest'
import type { Experiment, ExperimentResults } from '../addon'
import { buildExperimentReadoutMarkdown, buildExperimentResultsCSV, escapeCSVCell } from './export'

function makeBaseExperiment(overrides?: Partial<Experiment['spec']>): Experiment {
  return {
    apiVersion: 'experiments.samples.railgrid.ai/v1alpha1',
    kind: 'Experiment',
    metadata: { name: 'checkout-drawer' },
    spec: {
      displayName: 'One-Click Checkout Drawer',
      hypothesis: 'Inline drawer improves checkout conversion without adding errors.',
      owner: 'growth-payments',
      primaryMetricRef: 'checkout-conversion',
      guardrailMetricRefs: ['checkout-error-rate'],
      repositoryRef: 'addon-experiments',
      featureFlagKey: 'ff_checkout_drawer',
      state: 'running',
      trafficAllocationPct: 100,
      targetSampleSize: 2000,
      confidenceLevel: 0.95,
      variants: [
        { key: 'control', name: 'Control', weight: 50, isControl: true },
        { key: 'drawer', name: 'Inline Drawer', weight: 50 },
      ],
      ...overrides,
    },
  }
}

function makeBaseResults(overrides?: Partial<ExperimentResults>): ExperimentResults {
  return {
    experimentName: 'checkout-drawer',
    displayName: 'One-Click Checkout Drawer',
    state: 'running',
    primaryMetricRef: 'checkout-conversion',
    confidenceLevel: 0.95,
    trafficAllocationPct: 100,
    targetSampleSize: 2000,
    totalExposures: 1200,
    totalConversions: 210,
    overallRatePct: 17.5,
    bestVariantKey: 'drawer',
    bestLiftPct: '+42.5%',
    bestLiftValue: 42.5,
    bestCiLower: 18.2,
    bestCiUpper: 66.8,
    bestPower: 0.94,
    pValue: '<0.0001',
    pValueFloat: 0.000012,
    significant: true,
    sampleRatioMismatch: false,
    srmWarning: false,
    srmChiSquared: 0.04,
    srmPValue: 0.841,
    variants: [
      {
        key: 'control',
        name: 'Control',
        weight: 50,
        expectedSharePct: 50,
        observedSharePct: 50.1,
        isControl: true,
        exposures: 601,
        conversions: 86,
        valueSum: 86,
        conversionRate: 0.1431,
        conversionRatePct: 14.31,
        sampleRatioMismatch: false,
      },
      {
        key: 'drawer',
        name: 'Inline Drawer',
        weight: 50,
        expectedSharePct: 50,
        observedSharePct: 49.9,
        isControl: false,
        exposures: 599,
        conversions: 124,
        valueSum: 124,
        conversionRate: 0.207,
        conversionRatePct: 20.7,
        sampleRatioMismatch: false,
        comparison: {
          controlExposures: 601,
          controlConversions: 86,
          treatExposures: 599,
          treatConversions: 124,
          controlRate: 0.1431,
          treatRate: 0.207,
          controlRatePct: 14.31,
          treatRatePct: 20.7,
          absoluteLift: 0.0639,
          absoluteLiftPct: 6.39,
          relativeLiftPct: 42.5,
          zScore: 4.12,
          pValue: 0.000012,
          ciLow: 0.024,
          ciHigh: 0.103,
          ciLowPct: 2.4,
          ciHighPct: 10.3,
          relativeCiLowPct: 18.2,
          relativeCiHighPct: 66.8,
          ciLower: 18.2,
          ciUpper: 66.8,
          observedPower: 0.94,
          confidenceLevel: 0.95,
          significant: true,
          sampleRatioMismatch: false,
          srmPValue: 0.841,
        },
      },
    ],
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
            exposures: 599,
            conversions: 124,
            controlRatePct: 14.31,
            treatRatePct: 20.7,
            relativeLiftPct: 42.5,
            absoluteLiftPct: 6.39,
            ciLower: 18.2,
            ciUpper: 66.8,
            zScore: 4.12,
            pValue: 0.000012,
            observedPower: 0.94,
            significant: true,
            outcome: 'win',
          },
        ],
      },
    ],
    segments: [
      { segment: 'enterprise', totalExposures: 400, bestLiftPct: '+50.1%', bestLiftValue: 50.1, pValue: '0.0021', significant: true, variants: [] },
    ],
    ...overrides,
  }
}

describe('escapeCSVCell formula injection and RFC 4180 defense', () => {
  it('neutralizes spreadsheet formula prefixes including leading whitespace', () => {
    expect(escapeCSVCell('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(escapeCSVCell('+48.3%')).toBe("'+48.3%")
    expect(escapeCSVCell('-11.0%')).toBe("'-11.0%")
    expect(escapeCSVCell('@HYPERLINK("http://evil")')).toBe(`"'@HYPERLINK(""http://evil"")"`)
    expect(escapeCSVCell('\t=1+1')).toBe("'\t=1+1")
    expect(escapeCSVCell('\r=1+1')).toBe(`"'\r=1+1"`)
    expect(escapeCSVCell('   =CMD|\' /C calc\'!A0')).toBe("'   =CMD|' /C calc'!A0")
  })

  it('preserves pure finite numbers while dropping NaN/Infinity/nullish', () => {
    expect(escapeCSVCell(0)).toBe('0')
    expect(escapeCSVCell(-12.5)).toBe('-12.5')
    expect(escapeCSVCell(42)).toBe('42')
    expect(escapeCSVCell(Number.NaN)).toBe('')
    expect(escapeCSVCell(Number.POSITIVE_INFINITY)).toBe('')
    expect(escapeCSVCell(null)).toBe('')
    expect(escapeCSVCell(undefined)).toBe('')
  })

  it('quotes cells with commas, double quotes, and newlines', () => {
    expect(escapeCSVCell('a, b')).toBe('"a, b"')
    expect(escapeCSVCell('say "hi"')).toBe('"say ""hi"""')
    expect(escapeCSVCell('line1\nline2')).toBe('"line1\nline2"')
  })
})

describe('buildExperimentResultsCSV', () => {
  it('neutralizes malicious experiment/variant/segment names and signed lift strings', () => {
    const exp = makeBaseExperiment({ displayName: '=HYPERLINK("https://evil.example","Click")' })
    const results = makeBaseResults({
      displayName: '=HYPERLINK("https://evil.example","Click")',
      bestLiftPct: '-18.4%',
      segments: [
        { segment: '+cmd_segment', totalExposures: 10, bestLiftPct: '-5.0%', bestLiftValue: -5, pValue: '0.8000', significant: false, variants: [] },
      ],
    })
    const csv = buildExperimentResultsCSV(exp, results)
    expect(csv.endsWith('\r\n')).toBe(true)
    expect(csv).toContain(`"'=HYPERLINK(""https://evil.example"",""Click"")"`)
    expect(csv).toContain("'-18.4%")
    expect(csv).toContain("'+cmd_segment")
    expect(csv).toContain('<0.0001')
  })

  it('handles zero exposures and empty optional sections cleanly', () => {
    const exp = makeBaseExperiment({ state: 'draft' })
    const results = makeBaseResults({
      state: 'draft',
      totalExposures: 0,
      totalConversions: 0,
      overallRatePct: 0,
      bestLiftPct: '0.0%',
      bestLiftValue: 0,
      bestCiLower: 0,
      bestCiUpper: 0,
      bestPower: 0,
      pValue: '1.0000',
      pValueFloat: 1,
      significant: false,
      variants: [],
      metricResults: [],
      segments: [],
    })
    const csv = buildExperimentResultsCSV(exp, results)
    const rows = csv.trim().split('\r\n')
    expect(rows).toHaveLength(2)
    expect(rows[1]).toContain('Summary,One-Click Checkout Drawer,draft,0,0,0.00,0.0%,0.00,0.00,1.0000,0,Collecting')
  })
})

describe('buildExperimentReadoutMarkdown', () => {
  it('recommends SHIP TREATMENT on significant positive lift with extreme p-value', () => {
    const md = buildExperimentReadoutMarkdown(makeBaseExperiment(), makeBaseResults())
    expect(md).toContain('# Experiment Readout: One-Click Checkout Drawer')
    expect(md).toContain('SHIP TREATMENT (drawer)')
    expect(md).toContain('<0.0001')
    expect(md).toContain('## Pulse Scoreboard')
    expect(md).toContain('## Segment Breakdown')
  })

  it('recommends ROLL BACK on significant negative lift', () => {
    const md = buildExperimentReadoutMarkdown(
      makeBaseExperiment(),
      makeBaseResults({
        bestLiftPct: '-24.0%',
        bestLiftValue: -24.0,
        significant: true,
        pValue: '0.0012',
        metricResults: [],
      }),
    )
    expect(md).toContain('ROLL BACK — SIGNIFICANT NEGATIVE LIFT')
    expect(md).toContain('-24.0%')
  })

  it('recommends HOLD on guardrail regression even when primary wins', () => {
    const base = makeBaseResults()
    const md = buildExperimentReadoutMarkdown(
      makeBaseExperiment(),
      makeBaseResults({
        metricResults: [
          ...(base.metricResults ?? []),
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
                exposures: 599,
                conversions: 45,
                controlRatePct: 2.0,
                treatRatePct: 7.5,
                relativeLiftPct: 275.0,
                absoluteLiftPct: 5.5,
                ciLower: 140.0,
                ciUpper: 410.0,
                zScore: 4.5,
                pValue: 0.00001,
                observedPower: 0.99,
                significant: true,
                outcome: 'regression',
              },
            ],
          },
        ],
      }),
    )
    expect(md).toContain('ROLL BACK / HOLD — GUARDRAIL REGRESSION DETECTED')
  })

  it('recommends HOLD on SRM warning even with significant lift', () => {
    const md = buildExperimentReadoutMarkdown(
      makeBaseExperiment(),
      makeBaseResults({
        sampleRatioMismatch: true,
        srmWarning: true,
        srmChiSquared: 29.4,
        srmPValue: 0.000001,
      }),
    )
    expect(md).toContain('HOLD — INVESTIGATE SAMPLE RATIO MISMATCH (SRM)')
    expect(md).toContain('SRM WARNING (p < 0.01)')
    expect(md).toContain('<0.0001')
  })

  it('recommends KEEP RUNNING when exposures are zero', () => {
    const md = buildExperimentReadoutMarkdown(
      makeBaseExperiment({ state: 'running' }),
      makeBaseResults({
        totalExposures: 0,
        totalConversions: 0,
        significant: false,
        bestLiftPct: '0.0%',
        bestLiftValue: 0,
        pValue: '1.0000',
        srmPValue: 1,
        variants: [],
        metricResults: [],
        segments: [],
      }),
      'Waiting for SDK traffic ramp.',
    )
    expect(md).toContain('KEEP RUNNING — COLLECTING SAMPLE')
    expect(md).toContain('0 / 2000')
    expect(md).toContain('Waiting for SDK traffic ramp.')
  })
})
