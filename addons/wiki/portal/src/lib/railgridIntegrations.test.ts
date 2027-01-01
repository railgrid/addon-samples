import { describe, expect, it, vi } from 'vitest'
import type { DocPage, Space } from '../addon'
import { extractHeadings } from '../markdown'
import {
  buildPagesCsv,
  correlateRunbooksForPage,
  csvCell,
  probeRunbooksDirectory,
  publishWikiViewState,
  publishWorksuiteDocWithSession,
  resetRunbooksCache,
} from './railgridIntegrations'

const samplePage: DocPage = {
  apiVersion: 'wiki.samples.railgrid.ai/v1alpha1',
  kind: 'DocPage',
  metadata: { name: 'postgres-ha', uid: 'u1' },
  spec: {
    title: 'PostgreSQL Replication & HA',
    spaceRef: 'engineering',
    summary: '=HYPERLINK("https://evil.example")',
    bodyMarkdown: '# Replication\n\nFailover checklist for postgres.',
    author: 'alice',
    state: 'published',
    tags: ['postgres', 'sre'],
    pinned: true,
  },
  status: { currentVersion: 2, viewCount: 7 },
}

const sampleSpace: Space = {
  apiVersion: 'wiki.samples.railgrid.ai/v1alpha1',
  kind: 'Space',
  metadata: { name: 'engineering' },
  spec: { displayName: 'Engineering' },
}

describe('csvCell formula neutralization', () => {
  it('prefixes spreadsheet formulas and leading whitespace formulas', () => {
    expect(csvCell('=1+1')).toBe("'=1+1")
    expect(csvCell('+SUM(A1:A2)')).toBe("'+SUM(A1:A2)")
    expect(csvCell('-cmd')).toBe("'-cmd")
    expect(csvCell('@foo')).toBe("'@foo")
    expect(csvCell('  =2*2')).toBe("'  =2*2")
    expect(csvCell('\t=bad')).toBe("'\t=bad")
    expect(csvCell('\r\n=bad')).toBe('"\'\r\n=bad"')
  })

  it('produces RFC 4180 CRLF rows with escaped quotes', () => {
    const csv = buildPagesCsv([samplePage], [sampleSpace])
    const lines = csv.trimEnd().split('\r\n')
    expect(lines).toHaveLength(2)
    expect(lines[1]).toContain('"\'=HYPERLINK(""https://evil.example"")"')
  })
})

describe('TOC extraction and heading IDs', () => {
  it('extracts headings outside fenced code blocks', () => {
    const md = '# Overview\n\n```bash\n# not a heading\n```\n\n## Core Principles\n\n### Core Principles'
    const headings = extractHeadings(md)
    expect(headings).toEqual([
      { id: 'wk-h-overview', level: 1, text: 'Overview' },
      { id: 'wk-h-core-principles', level: 2, text: 'Core Principles' },
      { id: 'wk-h-core-principles-1', level: 3, text: 'Core Principles' },
    ])
  })
})

describe('Runbooks companion probe and correlation', () => {
  it('degrades cleanly on 403/404 and correlates matching runbooks', async () => {
    resetRunbooksCache()
    const absent = await probeRunbooksDirectory(
      { cluster: 'c1', fetch: vi.fn().mockResolvedValue(new Response('', { status: 404 })) as unknown as typeof fetch },
      { force: true },
    )
    expect(absent.available).toBe(false)

    const live = await probeRunbooksDirectory(
      {
        cluster: 'c1',
        fetch: vi.fn().mockResolvedValue(
          new Response(
            JSON.stringify({
              items: [
                {
                  metadata: { name: 'pg-failover' },
                  spec: { title: 'Postgres Failover', service: 'postgres', tags: ['postgres', 'ha'], steps: [{ id: 's1' }] },
                },
                {
                  metadata: { name: 'cdn-purge' },
                  spec: { title: 'CDN Cache Purge', service: 'cdn', tags: ['edge'], steps: [{ id: 's1' }] },
                },
              ],
            }),
            { status: 200 },
          ),
        ) as unknown as typeof fetch,
      },
      { force: true },
    )
    expect(live.available).toBe(true)
    const matched = correlateRunbooksForPage(samplePage, live.runbooks)
    expect(matched.map(r => r.name)).toContain('pg-failover')
  })
})

describe('Worksuite session fallback & viewStateSkillTags gating', () => {
  it('calls virtual documentlibraries/default/create-document directly', async () => {
    const mockFetch = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ result: { document: { name: 'wiki-postgres-ha', title: 'Postgres HA' } } }), { status: 200 }),
    )
    const res = await publishWorksuiteDocWithSession(
      { cluster: 'team1', fetch: mockFetch as unknown as typeof fetch },
      { slug: 'wiki-postgres-ha', title: 'Postgres HA', markdown: '# Hello' },
    )
    expect(res.ok).toBe(true)
    expect(res.documentName).toBe('wiki-postgres-ha')
    expect(mockFetch).toHaveBeenCalledWith(
      '/clusters/team1/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document',
      expect.objectContaining({ method: 'POST' }),
    )
  })

  it('only publishes skillTags when viewStateSkillTags is true', () => {
    const pubOld = vi.fn()
    publishWikiViewState({ publishViewState: pubOld, viewStateSkillTags: false } as never, 'pages')
    expect(pubOld).toHaveBeenCalledWith({ mode: 'pages' })

    const pubNew = vi.fn()
    publishWikiViewState({ publishViewState: pubNew, viewStateSkillTags: true } as never, 'detail', { pageName: 'postgres-ha' })
    expect(pubNew).toHaveBeenCalledWith({
      mode: 'detail',
      selection: { page: 'postgres-ha' },
      skillTags: ['wiki', 'docs'],
    })
  })
})
