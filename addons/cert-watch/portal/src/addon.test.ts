import { describe, expect, it } from 'vitest'
import {
  DEMO_ENDPOINTS,
  daysRemainingLabel,
  elementTag,
  endpointHealth,
  healthTone,
  newWatchedEndpoint,
  type WatchedEndpoint,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses the console-provided tag', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-cert-watch-1234' }))).toBe('railgrid-addon-cert-watch-1234')
  })
  it('falls back to cert-watch build name', () => {
    expect(elementTag(null)).toBe('railgrid-addon-cert-watch')
    expect(elementTag(script({ 'data-railgrid-element': '  ' }))).toBe('railgrid-addon-cert-watch')
  })
})

describe('endpointHealth & daysRemainingLabel', () => {
  it('maps health values and tones', () => {
    const ep: WatchedEndpoint = {
      metadata: { name: 'api' },
      status: { health: 'Warning', daysRemaining: 18, lastCheckedAt: '2026-06-01T12:00:00Z' },
    }
    expect(endpointHealth(ep)).toBe('Warning')
    expect(healthTone('Warning')).toBe('warning')
    expect(daysRemainingLabel(ep)).toBe('18d')
  })

  it('handles expired, unchecked, and deleting states', () => {
    expect(endpointHealth({ metadata: { name: 'new' } })).toBe('Pending')
    expect(daysRemainingLabel({ metadata: { name: 'new' } })).toBe('—')
    expect(endpointHealth({ metadata: { name: 'old', deletionTimestamp: '2026-06-01T00:00:00Z' } })).toBe('Deleting')
    expect(daysRemainingLabel({
      metadata: { name: 'exp' },
      status: { health: 'Critical', daysRemaining: -2, lastCheckedAt: '2026-06-01T12:00:00Z' },
    })).toBe('Expired (-2d)')
  })
})

it('newWatchedEndpoint builds a complete API object', () => {
  const ep = newWatchedEndpoint('demo-api', { host: 'api.example.com', probeMode: 'mock', path: '/healthz' })
  expect(ep).toEqual({
    apiVersion: 'certs.samples.railgrid.ai/v1alpha1',
    kind: 'WatchedEndpoint',
    metadata: { name: 'demo-api' },
    spec: {
      host: 'api.example.com',
      port: 443,
      probeMode: 'mock',
      path: '/healthz',
      warnDaysBeforeExpiry: 30,
      criticalDaysBeforeExpiry: 7,
      checkIntervalMinutes: 60,
    },
  })
  expect(DEMO_ENDPOINTS).toHaveLength(3)
})
