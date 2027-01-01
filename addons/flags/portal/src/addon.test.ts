import { describe, expect, it } from 'vitest'
import {
  activeEnvironmentCount,
  elementTag,
  environmentRuleFor,
  flagStatus,
  formatReason,
  knownEnvironments,
  newFlag,
  parseSubjectList,
  type Flag,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element when supplied', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-flags-0123456789ab' }))).toBe('railgrid-addon-flags-0123456789ab')
  })
  it('falls back to BUILD_NAME', () => {
    expect(elementTag(null)).toBe('railgrid-addon-flags')
    expect(elementTag(script({}))).toBe('railgrid-addon-flags')
    expect(elementTag(script({ 'data-railgrid-element': '   ' }))).toBe('railgrid-addon-flags')
  })
})

describe('flagStatus', () => {
  const flag = (generation: number, observed: number, ready: string, killSwitch = false): Flag => ({
    metadata: { name: 'f', generation },
    spec: { key: 'f', killSwitch },
    status: { observedGeneration: observed, conditions: [{ type: 'Ready', status: ready }] },
  })
  it('returns Ready once reconciled for current generation', () => {
    expect(flagStatus(flag(2, 2, 'True'))).toBe('Ready')
  })
  it('returns Kill Switch when killSwitch is active', () => {
    expect(flagStatus(flag(2, 2, 'True', true))).toBe('Kill Switch')
  })
  it('returns Pending while reconciler catches up', () => {
    expect(flagStatus(flag(3, 2, 'True'))).toBe('Pending')
    expect(flagStatus(flag(1, 1, 'False'))).toBe('Pending')
    expect(flagStatus({ metadata: { name: 'f' } })).toBe('Pending')
  })
  it('returns Deleting when deletionTimestamp is present', () => {
    expect(flagStatus({ metadata: { name: 'f', deletionTimestamp: '2026-12-28T00:00:00Z' } })).toBe('Deleting')
  })
})

describe('environment helpers', () => {
  const sample: Flag = {
    metadata: { name: 'checkout-v2' },
    spec: {
      key: 'checkout_v2',
      environments: [
        { name: 'production', enabled: true, rolloutPercent: 50 },
        { name: 'canary', enabled: true, rolloutPercent: 10 },
        { name: 'staging', enabled: false, rolloutPercent: 0 },
      ],
    },
  }

  it('counts active environments and zeroes them under killSwitch', () => {
    expect(activeEnvironmentCount(sample)).toBe(2)
    expect(activeEnvironmentCount({ ...sample, spec: { ...sample.spec, killSwitch: true } })).toBe(0)
  })

  it('matches environments case-insensitively', () => {
    expect(environmentRuleFor(sample, 'PRODUCTION')?.rolloutPercent).toBe(50)
    expect(environmentRuleFor(sample, 'missing')).toBeUndefined()
  })

  it('collects default and custom environments without duplicates', () => {
    expect(knownEnvironments([sample])).toEqual(['production', 'staging', 'development', 'canary'])
  })

  it('parses comma/newline subject lists uniquely', () => {
    expect(parseSubjectList('alice, bob\nalice\n  charlie  ')).toEqual(['alice', 'bob', 'charlie'])
  })

  it('formats evaluation reasons clearly', () => {
    expect(formatReason('kill_switch')).toBe('Kill switch')
    expect(formatReason('deny_list')).toBe('Deny list')
    expect(formatReason('allow_list')).toBe('Allow list')
    expect(formatReason('rollout_in')).toBe('Rollout (in)')
    expect(formatReason('rollout_out')).toBe('Rollout (out)')
  })
})

it('newFlag creates a valid Flag object', () => {
  expect(newFlag({
    name: 'dark-mode',
    key: 'dark_mode',
    displayName: 'Dark Mode',
    defaultValue: false,
    tags: ['ui'],
    environments: [{ name: 'production', enabled: true, rolloutPercent: 25 }],
  })).toEqual({
    apiVersion: 'flags.samples.railgrid.ai/v1alpha1',
    kind: 'Flag',
    metadata: { name: 'dark-mode' },
    spec: {
      key: 'dark_mode',
      displayName: 'Dark Mode',
      defaultValue: false,
      killSwitch: false,
      tags: ['ui'],
      environments: [{ name: 'production', enabled: true, rolloutPercent: 25 }],
    },
  })
})
