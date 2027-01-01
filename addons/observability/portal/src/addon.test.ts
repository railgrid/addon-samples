import { describe, expect, it } from 'vitest'
import { elementTag, newDemoTelemetrySource, newSilenceRequest, silencePhase, sourceStatus, type TelemetrySource } from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element or falls back to observability build name', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-obs-1234' }))).toBe('railgrid-addon-obs-1234')
    expect(elementTag(null)).toBe('railgrid-addon-observability')
  })
})

describe('sourceStatus', () => {
  const source = (generation: number, observed: number, ready?: string): TelemetrySource => ({
    metadata: { name: 'demo', generation },
    status: { observedGeneration: observed, conditions: ready ? [{ type: 'Ready', status: ready }] : [] },
  })
  it('computes Ready, Pending, and Failed accurately', () => {
    expect(sourceStatus(source(2, 2, 'True'))).toBe('Ready')
    expect(sourceStatus(source(3, 2, 'True'))).toBe('Pending')
    expect(sourceStatus(source(1, 1, 'False'))).toBe('Failed')
  })
})

describe('builders', () => {
  it('builds a demo mock TelemetrySource', () => {
    const src = newDemoTelemetrySource('demo-1')
    expect(src.apiVersion).toBe('observability.samples.railgrid.ai/v1alpha1')
    expect(src.kind).toBe('TelemetrySource')
    expect(src.spec?.provider).toBe('mock')
    expect(src.spec?.pollIntervalMinutes).toBe(5)
  })
  it('builds a SilenceRequest and defaults phase to PendingApproval', () => {
    const sr = newSilenceRequest({ name: 's1', sourceRef: 'demo', monitorID: 'm1', reason: 'deploy' })
    expect(sr.kind).toBe('SilenceRequest')
    expect(silencePhase(sr)).toBe('PendingApproval')
  })
})
