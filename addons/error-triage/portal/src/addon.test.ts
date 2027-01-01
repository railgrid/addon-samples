import { describe, expect, it } from 'vitest'
import {
  actionTone,
  demoMockIssues,
  effectiveLevel,
  effectivePhase,
  elementTag,
  levelTone,
  newErrorSource,
  phaseTone,
  sourceStatus,
  sourceStatusTone,
  type ErrorSource,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element when supplied by the console', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-error-triage-1234' }))).toBe('railgrid-addon-error-triage-1234')
  })
  it('falls back to BUILD_NAME when absent', () => {
    expect(elementTag(null)).toBe('railgrid-addon-error-triage')
    expect(elementTag(script({ 'data-railgrid-element': '  ' }))).toBe('railgrid-addon-error-triage')
  })
})

describe('status and tone helpers', () => {
  const src = (generation: number, observed: number, ready: string): ErrorSource => ({
    metadata: { name: 's', generation },
    status: { observedGeneration: observed, conditions: [{ type: 'Ready', status: ready }] },
  })
  it('computes ErrorSource status', () => {
    expect(sourceStatus(src(2, 2, 'True'))).toBe('Ready')
    expect(sourceStatus(src(2, 2, 'False'))).toBe('Error')
    expect(sourceStatus(src(3, 2, 'True'))).toBe('Pending')
    expect(sourceStatus({ metadata: { name: 's', deletionTimestamp: '2026-12-28T00:00:00Z' } })).toBe('Deleting')
  })
  it('maps tones consistently', () => {
    expect([sourceStatusTone('Ready'), sourceStatusTone('Error'), sourceStatusTone('Pending'), sourceStatusTone('Deleting')]).toEqual(['success', 'danger', 'warning', 'danger'])
    expect([levelTone('fatal'), levelTone('error'), levelTone('warning')]).toEqual(['danger', 'warning', 'muted'])
    expect([phaseTone('Unresolved'), phaseTone('Triaged'), phaseTone('Resolved'), phaseTone('Ignored')]).toEqual(['danger', 'warning', 'success', 'muted'])
    expect([actionTone('resolve'), actionTone('assign'), actionTone('reopen'), actionTone('ignore')]).toEqual(['success', 'warning', 'danger', 'muted'])
  })
  it('defaults phase and level cleanly', () => {
    expect(effectivePhase({ metadata: { name: 'i' } })).toBe('Unresolved')
    expect(effectiveLevel({ metadata: { name: 'i' } })).toBe('error')
  })
})

describe('builders', () => {
  it('creates an ErrorSource object with expected apiVersion and kind', () => {
    expect(newErrorSource({ name: 'demo', displayName: 'Demo', provider: 'mock' })).toEqual({
      apiVersion: 'errors.samples.railgrid.ai/v1alpha1',
      kind: 'ErrorSource',
      metadata: { name: 'demo' },
      spec: { displayName: 'Demo', provider: 'mock', pollIntervalMinutes: 5 },
    })
  })
  it('builds 5 realistic demo mock ErrorIssues', () => {
    const issues = demoMockIssues('demo-mock')
    expect(issues).toHaveLength(5)
    for (const iss of issues) {
      expect(iss.apiVersion).toBe('errors.samples.railgrid.ai/v1alpha1')
      expect(iss.kind).toBe('ErrorIssue')
      expect(iss.spec?.sourceRef).toBe('demo-mock')
      expect(iss.spec?.stackSummary).toBeTruthy()
      expect((iss.spec?.eventCount ?? 0) > 0).toBe(true)
      expect((iss.spec?.userCount ?? 0) > 0).toBe(true)
    }
  })
})
