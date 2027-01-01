import { describe, expect, it } from 'vitest'
import {
  deltaTone,
  elementTag,
  insightStatus,
  newAnalyticsSource,
  newSavedInsight,
  parseEvents,
  sourceStatus,
  type AnalyticsSource,
  type SavedInsight,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses the console element attribute or falls back to analytics build name', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-analytics-1234' }))).toBe('railgrid-addon-analytics-1234')
    expect(elementTag(null)).toBe('railgrid-addon-analytics')
  })
})

describe('status helpers', () => {
  const src = (gen: number, obs: number, ready?: string): AnalyticsSource => ({
    metadata: { name: 's', generation: gen },
    status: { observedGeneration: obs, conditions: ready ? [{ type: 'Ready', status: ready }] : [] },
  })
  const ins = (gen: number, obs: number, ready?: string): SavedInsight => ({
    metadata: { name: 'i', generation: gen },
    status: { observedGeneration: obs, conditions: ready ? [{ type: 'Ready', status: ready }] : [] },
  })
  it('reports Ready, Pending, and Failed accurately', () => {
    expect(sourceStatus(src(2, 2, 'True'))).toBe('Ready')
    expect(sourceStatus(src(2, 1, 'True'))).toBe('Pending')
    expect(sourceStatus(src(1, 1, 'False'))).toBe('Failed')
    expect(insightStatus(ins(1, 1, 'True'))).toBe('Ready')
    expect(insightStatus(ins(1, 0))).toBe('Pending')
    expect(insightStatus(ins(1, 1, 'False'))).toBe('Failed')
  })
})

describe('deltaTone and builders', () => {
  it('classifies positive, negative, and neutral deltas', () => {
    expect(deltaTone('+12.4%')).toBe('positive')
    expect(deltaTone('-3.2%')).toBe('negative')
    expect(deltaTone('0.0%')).toBe('neutral')
    expect(deltaTone(undefined)).toBe('neutral')
  })

  it('parses unique comma and newline separated events', () => {
    expect(parseEvents('signup, login\ncheckout,, signup ')).toEqual(['signup', 'login', 'checkout'])
  })

  it('builds AnalyticsSource and SavedInsight objects', () => {
    expect(newAnalyticsSource('demo-saas', { provider: 'mock', projectId: 'acme' })).toEqual({
      apiVersion: 'analytics.samples.railgrid.ai/v1alpha1',
      kind: 'AnalyticsSource',
      metadata: { name: 'demo-saas' },
      spec: {
        displayName: 'demo-saas',
        provider: 'mock',
        projectId: 'acme',
        baseUrl: undefined,
        secretRef: undefined,
        pollIntervalMinutes: 30,
      },
    })
    expect(
      newSavedInsight('dau-trend', { sourceRef: 'demo-saas', insightType: 'trend', events: ['active_user'], rangeDays: 14 }),
    ).toEqual({
      apiVersion: 'analytics.samples.railgrid.ai/v1alpha1',
      kind: 'SavedInsight',
      metadata: { name: 'dau-trend' },
      spec: {
        sourceRef: 'demo-saas',
        displayName: 'dau-trend',
        insightType: 'trend',
        events: ['active_user'],
        rangeDays: 14,
        breakdownBy: undefined,
        featureFlagKey: undefined,
      },
    })
  })
})
