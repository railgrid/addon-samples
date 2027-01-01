import { describe, expect, it } from 'vitest'
import {
  elementTag,
  newProductArea,
  newReleaseNote,
  parseTags,
  pluralize,
  slugify,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses console-provided element name or falls back to changelog build name', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-cl-abc123' }))).toBe('railgrid-addon-cl-abc123')
    expect(elementTag(null)).toBe('railgrid-addon-changelog')
  })
})

describe('helpers', () => {
  it('pluralizes counts accurately', () => {
    expect(pluralize(0, 'release')).toBe('0 releases')
    expect(pluralize(1, 'release')).toBe('1 release')
    expect(pluralize(3, 'release')).toBe('3 releases')
  })

  it('slugifies and parses tags', () => {
    expect(slugify('v2.6.0 Smart Release Digests!')).toBe('v2-6-0-smart-release-digests')
    expect(parseTags('rss, atom\nlaunch,, rss ')).toEqual(['rss', 'atom', 'launch'])
  })

  it('constructs ReleaseNote and ProductArea CR objects', () => {
    expect(newReleaseNote('v1-0', { title: 'Launch', state: 'published' })).toEqual({
      apiVersion: 'changelog.samples.railgrid.ai/v1alpha1',
      kind: 'ReleaseNote',
      metadata: { name: 'v1-0' },
      spec: { title: 'Launch', state: 'published' },
    })
    expect(newProductArea('core', { displayName: 'Core', colorToken: 'accent' })).toEqual({
      apiVersion: 'changelog.samples.railgrid.ai/v1alpha1',
      kind: 'ProductArea',
      metadata: { name: 'core' },
      spec: { displayName: 'Core', colorToken: 'accent' },
    })
  })
})
