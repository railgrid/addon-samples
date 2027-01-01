import { describe, expect, it } from 'vitest'
import {
  elementTag,
  formatTTL,
  grantPhase,
  newGrant,
  newPolicy,
  policyScopeLabel,
  policyStatus,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element from the console script tag', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-k8s-access-abc123' }))).toBe(
      'railgrid-addon-k8s-access-abc123',
    )
  })
  it('falls back to k8s-access build name', () => {
    expect(elementTag(null)).toBe('railgrid-addon-k8s-access')
    expect(elementTag(script({}))).toBe('railgrid-addon-k8s-access')
    expect(elementTag(script({ 'data-railgrid-element': '  ' }))).toBe('railgrid-addon-k8s-access')
  })
})

describe('policy helpers', () => {
  it('formats scope label for namespaced and cluster-wide policies', () => {
    expect(policyScopeLabel({ metadata: { name: 'p1' }, spec: { namespace: 'staging' } })).toBe('staging')
    expect(policyScopeLabel({ metadata: { name: 'p2' }, spec: {} })).toBe('Cluster-wide')
  })
  it('computes policy status from Ready condition and reachability', () => {
    expect(policyStatus({ metadata: { name: 'p' } })).toBe('Pending')
    expect(
      policyStatus({
        metadata: { name: 'p' },
        status: { clusterReachable: true, conditions: [{ type: 'Ready', status: 'True' }] },
      }),
    ).toBe('Reachable')
    expect(
      policyStatus({
        metadata: { name: 'p' },
        status: { clusterReachable: false, conditions: [{ type: 'Ready', status: 'False' }] },
      }),
    ).toBe('Unreachable')
    expect(policyStatus({ metadata: { name: 'p', deletionTimestamp: '2026-12-28T00:00:00Z' } })).toBe('Deleting')
  })
  it('builds valid AccessPolicy objects', () => {
    expect(
      newPolicy({
        name: 'prod-view',
        displayName: 'Prod View',
        clusterRef: 'edge-prod',
        roleName: 'view',
        maxDurationMinutes: 60,
        riskLevel: 'high',
      }),
    ).toEqual({
      apiVersion: 'access.samples.railgrid.ai/v1alpha1',
      kind: 'AccessPolicy',
      metadata: { name: 'prod-view' },
      spec: {
        displayName: 'Prod View',
        clusterRef: 'edge-prod',
        roleName: 'view',
        maxDurationMinutes: 60,
        riskLevel: 'high',
      },
    })
  })
})

describe('grant helpers', () => {
  it('defaults empty phase to Pending and detects Deleting', () => {
    expect(grantPhase({ metadata: { name: 'g' } })).toBe('Pending')
    expect(grantPhase({ metadata: { name: 'g' }, status: { phase: 'Active' } })).toBe('Active')
    expect(grantPhase({ metadata: { name: 'g', deletionTimestamp: '2026-12-28T00:00:00Z' } })).toBe('Deleting')
  })
  it('formats live TTL countdowns', () => {
    const base = Date.parse('2026-12-28T12:00:00Z')
    expect(formatTTL('2026-12-28T12:05:30Z', base)).toBe('5m 30s')
    expect(formatTTL('2026-12-28T13:02:05Z', base)).toBe('1h 02m 05s')
    expect(formatTTL('2026-12-28T11:59:59Z', base)).toBe('Expired')
    expect(formatTTL(undefined, base)).toBe('—')
  })
  it('builds valid AccessGrant objects', () => {
    expect(
      newGrant({
        name: 'req-1',
        policyRef: 'prod-view',
        subject: 'alice@example.com',
        durationMinutes: 30,
        justification: 'Incident 123',
      }),
    ).toEqual({
      apiVersion: 'access.samples.railgrid.ai/v1alpha1',
      kind: 'AccessGrant',
      metadata: { name: 'req-1' },
      spec: {
        policyRef: 'prod-view',
        subject: 'alice@example.com',
        durationMinutes: 30,
        justification: 'Incident 123',
      },
    })
  })
})
