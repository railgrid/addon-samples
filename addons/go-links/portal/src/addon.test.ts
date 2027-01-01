import { describe, expect, it } from 'vitest'
import { elementTag, isSafeHttpUrl, linkStatus, newLinkCollection, newShortLink, normalizeSlug } from './addon'
import { pluralize, truncateUrl } from './format'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses console attribute when present or falls back to railgrid-addon-go-links', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-custom-123' }))).toBe('railgrid-addon-custom-123')
    expect(elementTag(null)).toBe('railgrid-addon-go-links')
  })
})

describe('normalizeSlug & URL safety', () => {
  it('normalizes go/ prefix, casing, spaces, and underscores', () => {
    expect(normalizeSlug('go/On_Call Docs ')).toBe('on-call-docs')
    expect(normalizeSlug('/Handbook--')).toBe('handbook')
  })

  it('allows only http and https URLs', () => {
    expect(isSafeHttpUrl('https://docs.example.com/handbook')).toBe(true)
    expect(isSafeHttpUrl('http://intranet.local:8080')).toBe(true)
    expect(isSafeHttpUrl('javascript:alert(1)')).toBe(false)
    expect(isSafeHttpUrl('data:text/html,<h1>x</h1>')).toBe(false)
    expect(isSafeHttpUrl('file:///etc/passwd')).toBe(false)
    expect(isSafeHttpUrl('/relative')).toBe(false)
  })
})

describe('linkStatus & builders', () => {
  it('computes active, archived, and expired states', () => {
    const now = new Date('2026-12-29T12:00:00Z')
    expect(linkStatus({ metadata: { name: 'a' }, spec: {} }, now)).toBe('active')
    expect(linkStatus({ metadata: { name: 'b' }, spec: { archived: true } }, now)).toBe('archived')
    expect(linkStatus({ metadata: { name: 'c' }, spec: { expiresAt: '2026-12-28T00:00:00Z' } }, now)).toBe('expired')
  })

  it('builds ShortLink and LinkCollection objects for golinks.samples.railgrid.ai/v1alpha1', () => {
    expect(newShortLink({ slug: 'go/Handbook', targetURL: 'https://example.com', pinned: true })).toEqual({
      apiVersion: 'golinks.samples.railgrid.ai/v1alpha1',
      kind: 'ShortLink',
      metadata: { name: 'handbook' },
      spec: { slug: 'handbook', targetURL: 'https://example.com', pinned: true },
    })
    expect(newLinkCollection({ name: 'eng', displayName: 'Engineering' })).toEqual({
      apiVersion: 'golinks.samples.railgrid.ai/v1alpha1',
      kind: 'LinkCollection',
      metadata: { name: 'eng' },
      spec: { displayName: 'Engineering' },
    })
  })
})

describe('format helpers', () => {
  it('pluralizes counts cleanly', () => {
    expect(pluralize(1, 'click')).toBe('1 click')
    expect(pluralize(2, 'click')).toBe('2 clicks')
    expect(pluralize(0, 'link')).toBe('0 links')
  })

  it('truncates URLs cleanly', () => {
    expect(truncateUrl('https://docs.example.com/short', 40)).toBe('docs.example.com/short')
    expect(truncateUrl('https://docs.example.com/very/long/path/to/a/resource', 24).length).toBe(24)
  })
})
