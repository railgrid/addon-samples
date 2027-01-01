import { describe, expect, it } from 'vitest'
import {
  elementTag,
  freezeIsActive,
  freezePhase,
  newDeployOverride,
  newFreezeWindow,
  overrideBucket,
  overrideIsActive,
  overridePhase,
  splitList,
  type DeployOverride,
  type FreezeWindow,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses the console attribute when present', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-release-gates-abc123' }))).toBe('railgrid-addon-release-gates-abc123')
  })
  it('falls back to the build name without one', () => {
    expect(elementTag(null)).toBe('railgrid-addon-release-gates')
    expect(elementTag(script({}))).toBe('railgrid-addon-release-gates')
    expect(elementTag(script({ 'data-railgrid-element': '  ' }))).toBe('railgrid-addon-release-gates')
  })
})

describe('freeze lifecycle helpers', () => {
  const base = Date.parse('2026-12-28T12:00:00Z')
  const fw = (overrides?: Partial<FreezeWindow>): FreezeWindow => ({
    metadata: { name: 'holiday' },
    spec: {
      environments: ['prod'],
      startsAt: '2026-12-28T12:00:00Z',
      endsAt: '2026-12-28T14:00:00Z',
    },
    ...overrides,
  })

  it('derives Scheduled, Active, Ended phases from timestamps', () => {
    expect(freezePhase(fw(), base - 1000)).toBe('Scheduled')
    expect(freezeIsActive(fw(), base - 1000)).toBe(false)
    expect(freezePhase(fw(), base)).toBe('Active')
    expect(freezeIsActive(fw(), base)).toBe(true)
    expect(freezePhase(fw(), base + 2 * 60 * 60 * 1000)).toBe('Ended')
    expect(freezeIsActive(fw(), base + 2 * 60 * 60 * 1000)).toBe(false)
  })

  it('prefers Deleting and InvalidWindow condition', () => {
    expect(freezePhase(fw({ metadata: { name: 'holiday', deletionTimestamp: '2026-12-28T12:00:00Z' } }))).toBe('Deleting')
    expect(freezePhase(fw({
      status: { conditions: [{ type: 'Ready', status: 'False', reason: 'InvalidWindow' }] },
    }))).toBe('Invalid')
  })
})

describe('override lifecycle helpers', () => {
  const now = Date.parse('2026-12-28T12:30:00Z')
  const ovr = (phase?: DeployOverride['status'], deletionTimestamp?: string): DeployOverride => ({
    metadata: { name: 'ovr-1', ...(deletionTimestamp ? { deletionTimestamp } : {}) },
    spec: { freezeRef: 'holiday', environment: 'prod', justification: 'hotfix' },
    status: phase,
  })

  it('buckets pending, active, and history overrides', () => {
    expect(overridePhase(ovr(undefined))).toBe('Pending')
    expect(overrideBucket(ovr({ phase: 'Pending' }), now)).toBe('pending')
    expect(overrideBucket(ovr({ phase: 'Approved', expiresAt: '2026-12-28T13:00:00Z' }), now)).toBe('active')
    expect(overrideIsActive(ovr({ phase: 'Approved', expiresAt: '2026-12-28T13:00:00Z' }), now)).toBe(true)
    expect(overrideBucket(ovr({ phase: 'Approved', expiresAt: '2026-12-28T12:00:00Z' }), now)).toBe('history')
    expect(overrideIsActive(ovr({ phase: 'Approved', expiresAt: '2026-12-28T12:00:00Z' }), now)).toBe(false)
    expect(overrideBucket(ovr({ phase: 'Denied' }), now)).toBe('history')
    expect(overrideBucket(ovr({ phase: 'Revoked' }), now)).toBe('history')
    expect(overrideBucket(ovr({ phase: 'Expired' }), now)).toBe('history')
    expect(overridePhase(ovr({ phase: 'Approved' }, '2026-12-28T12:30:00Z'))).toBe('Deleting')
  })
})

describe('builders', () => {
  it('builds a FreezeWindow object', () => {
    expect(newFreezeWindow({
      name: 'q4',
      displayName: 'Q4 Freeze',
      environments: ['prod', 'staging'],
      services: ['payments', ' '],
      startsAt: '2026-12-28T12:00:00Z',
      endsAt: '2026-12-28T14:00:00Z',
      reason: 'peak',
      owner: 'platform',
    })).toEqual({
      apiVersion: 'releases.samples.railgrid.ai/v1alpha1',
      kind: 'FreezeWindow',
      metadata: { name: 'q4' },
      spec: {
        displayName: 'Q4 Freeze',
        environments: ['prod', 'staging'],
        services: ['payments'],
        startsAt: '2026-12-28T12:00:00Z',
        endsAt: '2026-12-28T14:00:00Z',
        reason: 'peak',
        owner: 'platform',
      },
    })
  })

  it('builds a DeployOverride with default 60m duration', () => {
    expect(newDeployOverride({
      name: 'ovr-1',
      freezeRef: 'q4',
      environment: 'prod',
      justification: 'critical fix',
    })).toEqual({
      apiVersion: 'releases.samples.railgrid.ai/v1alpha1',
      kind: 'DeployOverride',
      metadata: { name: 'ovr-1' },
      spec: {
        freezeRef: 'q4',
        environment: 'prod',
        justification: 'critical fix',
        durationMinutes: 60,
      },
    })
  })

  it('splits comma-separated lists', () => {
    expect(splitList(' prod, staging , , ')).toEqual(['prod', 'staging'])
  })
})
