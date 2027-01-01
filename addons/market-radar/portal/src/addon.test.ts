import { describe, expect, it } from 'vitest'
import { DEMO_SOURCES, elementTag, newWatchSource, parseTags, watchSourceStatus, type WatchSource } from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element or falls back to market-radar build name', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-custom-123' }))).toBe('railgrid-addon-custom-123')
    expect(elementTag(null)).toBe('railgrid-addon-market-radar')
  })
})

describe('watchSourceStatus', () => {
  const source = (generation: number, observed: number, ready?: string, lastError?: string): WatchSource => ({
    metadata: { name: 's', generation },
    status: {
      observedGeneration: observed,
      lastError,
      conditions: ready ? [{ type: 'Ready', status: ready }] : [],
    },
  })

  it('reports Ready, Pending, Failed, and Deleting accurately', () => {
    expect(watchSourceStatus(source(2, 2, 'True'))).toBe('Ready')
    expect(watchSourceStatus(source(3, 2, 'True'))).toBe('Pending')
    expect(watchSourceStatus(source(1, 0))).toBe('Pending')
    expect(watchSourceStatus(source(1, 1, 'False', 'HTTP 500'))).toBe('Failed')
    expect(watchSourceStatus({ metadata: { name: 's', deletionTimestamp: '2026-12-28T00:00:00Z' } })).toBe('Deleting')
  })
})

describe('WatchSource helpers', () => {
  it('parses unique tags from commas and newlines', () => {
    expect(parseTags('pricing, rbac\nchangelog,, pricing ')).toEqual(['pricing', 'rbac', 'changelog'])
  })

  it('builds a WatchSource manifest with optional url and tags', () => {
    expect(
      newWatchSource('acme-blog', {
        displayName: 'Acme Blog',
        category: 'competitor',
        sourceType: 'rss',
        url: 'https://acme.example/rss',
        pollIntervalMinutes: 30,
        tags: ['blog'],
      }),
    ).toEqual({
      apiVersion: 'radar.samples.railgrid.ai/v1alpha1',
      kind: 'WatchSource',
      metadata: { name: 'acme-blog' },
      spec: {
        displayName: 'Acme Blog',
        category: 'competitor',
        sourceType: 'rss',
        url: 'https://acme.example/rss',
        pollIntervalMinutes: 30,
        tags: ['blog'],
      },
    })
  })

  it('ships four deterministic mock demo sources covering all categories', () => {
    expect(DEMO_SOURCES.length).toBe(4)
    expect(DEMO_SOURCES.every(s => s.spec?.sourceType === 'mock')).toBe(true)
    expect(new Set(DEMO_SOURCES.map(s => s.spec?.category))).toEqual(
      new Set(['competitor', 'ecosystem', 'release', 'industry']),
    )
  })
})
