import { describe, expect, it } from 'vitest'
import { buildDigestMarkdown, buildEngagementCSV, buildReleaseMarkdown, buildReleasesCSV, escapeCSVCell } from './export'
import type { EngagementResponse, FeedEntry, ReleaseNote } from '../addon'

describe('escapeCSVCell', () => {
  it('neutralizes formula injection prefixes including after leading whitespace', () => {
    expect(escapeCSVCell('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(escapeCSVCell('+cmd|"/C calc"!A0')).toBe(`"'+cmd|""/C calc""!A0"`)
    expect(escapeCSVCell('-2+3')).toBe("'-2+3")
    expect(escapeCSVCell('@HYPERLINK("http://evil")')).toBe(`"'@HYPERLINK(""http://evil"")"`)
    expect(escapeCSVCell('  =1+1')).toBe("'  =1+1")
    expect(escapeCSVCell('\t=1+1')).toBe("'\t=1+1")
    expect(escapeCSVCell('\r\n=1+1')).toBe(`"'\r\n=1+1"`)
  })

  it('preserves pure finite numbers and RFC 4180 quotes strings with commas/quotes/newlines', () => {
    expect(escapeCSVCell(-42)).toBe('-42')
    expect(escapeCSVCell(12.5)).toBe('12.5')
    expect(escapeCSVCell(Number.NaN)).toBe('')
    expect(escapeCSVCell('hello, "world"')).toBe('"hello, ""world"""')
    expect(escapeCSVCell(null)).toBe('')
    expect(escapeCSVCell(undefined)).toBe('')
  })
})

describe('CSV and Markdown builders', () => {
  const sampleEntry: FeedEntry = {
    name: 'v2-6-0',
    uid: 'u1',
    title: '=Injected Title, "Quoted"',
    summary: 'Big release',
    bodyMarkdown: '### Details\n- Fast!',
    category: 'new',
    version: 'v2.6.0',
    productAreaRef: 'core',
    areaDisplayName: 'Core Platform',
    areaColorToken: 'accent',
    author: 'Maya',
    state: 'published',
    publishedAt: '2026-12-28T00:00:00Z',
    pinned: true,
    audience: 'public',
    tags: ['rss', 'api'],
    viewCount: 10,
    reactionCount: 4,
    reactions: [],
  }

  it('builds formula-safe releases CSV', () => {
    const csv = buildReleasesCSV([sampleEntry])
    expect(csv).toContain('Name,Version,Title,Category')
    expect(csv).toContain(`"'=Injected Title, ""Quoted"""`)
    expect(csv).toContain(',10,4,40,')
    expect(csv.endsWith('\r\n')).toBe(true)
  })

  it('builds engagement CSV', () => {
    const eng: EngagementResponse = {
      days: 14,
      dailySeries: [{ date: '2026-12-28', views: 10, reactions: 2 }],
      topReleases: [{
        releaseUid: 'u1',
        releaseName: 'v2-6-0',
        title: 'Launch',
        version: 'v2.6.0',
        productAreaRef: 'core',
        state: 'published',
        category: 'new',
        viewCount: 10,
        reactionCount: 2,
        engagementRate: 20,
        reactions: [],
      }],
      subscribers: [],
      subscriberCount: 1,
      wildcardSubscribers: 0,
      subscribersByArea: {},
      totalViews: 10,
      totalReactions: 2,
      avgEngagementRate: 20,
      reactionTotals: {},
    }
    const csv = buildEngagementCSV(eng)
    expect(csv).toContain('daily,2026-12-28,,,10,2,20')
    expect(csv).toContain('top-release,Launch,v2.6.0,published,10,2,20')
  })

  it('builds release and digest Markdown', () => {
    const rn: ReleaseNote = {
      apiVersion: 'changelog.samples.railgrid.ai/v1alpha1',
      kind: 'ReleaseNote',
      metadata: { name: 'v2-6-0' },
      spec: { title: 'Smart Digests', version: 'v2.6.0', summary: 'RSS feeds', bodyMarkdown: '- Item 1', category: 'new', state: 'published' },
    }
    const md = buildReleaseMarkdown(rn, { areaName: 'AI Workflows', viewCount: 5, reactionCount: 2 })
    expect(md).toContain('# v2.6.0 — Smart Digests')
    expect(md).toContain('AI Workflows')
    expect(md).toContain('Views: 5 | Reactions: 2')

    const digest = buildDigestMarkdown([sampleEntry])
    expect(digest).toContain('# Product Changelog Digest')
    expect(digest).toContain('v2.6.0 — =Injected Title')
  })
})
