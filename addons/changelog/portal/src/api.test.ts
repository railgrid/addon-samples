import { describe, expect, it } from 'vitest'
import { changelogAPI, endpointResult } from './api'

function fakeFetch(answer: (url: string, init?: RequestInit) => Response) {
  const calls: Array<{ url: string; init?: RequestInit }> = []
  const fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    calls.push({ url, init })
    return answer(url, init)
  }
  return { fetch, calls }
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

const apiPrefix = '/clusters/team1/apis/changelog.samples.railgrid.ai/v1alpha1'

describe('changelogAPI endpoints and kube CRUD', () => {
  it('lists release notes and product areas via ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(url =>
      url.includes('productareas')
        ? json({ kind: 'ProductAreaList', metadata: {}, items: [{ metadata: { name: 'core' } }] })
        : json({ kind: 'ReleaseNoteList', metadata: {}, items: [{ metadata: { name: 'v1' } }] }),
    )
    const client = changelogAPI({ fetch, cluster: 'team1' })
    expect((await client.listReleases()).map(r => r.metadata.name)).toEqual(['v1'])
    expect((await client.listAreas()).map(a => a.metadata.name)).toEqual(['core'])
    expect(calls[0].url.startsWith(`${apiPrefix}/releasenotes`)).toBe(true)
    expect(calls[1].url.startsWith(`${apiPrefix}/productareas`)).toBe(true)
  })

  it('calls GET on overview, feed, and engagement endpoints', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = changelogAPI({ fetch, cluster: 'team1' })
    await client.overview()
    await client.feed({ state: 'published', category: 'new', area: 'core', q: 'rss' })
    await client.engagement({ days: 14, limit: 10, area: 'core' })

    expect(calls.map(c => c.init?.method)).toEqual(['GET', 'GET', 'GET'])
    expect(calls[0].url).toBe(`${apiPrefix}/overview`)
    expect(calls[1].url).toBe(`${apiPrefix}/feed?state=published&category=new&area=core&q=rss`)
    expect(calls[2].url).toBe(`${apiPrefix}/engagement?days=14&limit=10&area=core`)
  })

  it('wraps ALL 5 verb POST bodies in {"input": ...} envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = changelogAPI({ fetch, cluster: 'team1' })

    await client.publish('v2-6', '2026-12-29T00:00:00Z')
    await client.unpublish('v2-6')
    await client.react('v2-6', 'rocket', 'toggle', 'alice')
    await client.recordView('v2-6', 'console', 'alice')
    await client.subscribe('core', 'alice@example.com', { allAreas: true, active: true })

    expect(calls).toHaveLength(5)
    for (const c of calls) {
      expect(c.init?.method).toBe('POST')
      const parsed = JSON.parse(String(c.init?.body))
      expect(parsed).toHaveProperty('input')
      expect(typeof parsed.input).toBe('object')
    }

    expect(calls[0].url).toBe(`${apiPrefix}/releasenotes/v2-6/publish`)
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { publishedAt: '2026-12-29T00:00:00Z' } })

    expect(calls[1].url).toBe(`${apiPrefix}/releasenotes/v2-6/unpublish`)
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: {} })

    expect(calls[2].url).toBe(`${apiPrefix}/releasenotes/v2-6/react`)
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({ input: { emoji: 'rocket', mode: 'toggle', actor: 'alice' } })

    expect(calls[3].url).toBe(`${apiPrefix}/releasenotes/v2-6/record-view`)
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({ input: { source: 'console', viewer: 'alice' } })

    expect(calls[4].url).toBe(`${apiPrefix}/productareas/core/subscribe`)
    expect(JSON.parse(String(calls[4].init?.body))).toEqual({
      input: { email: 'alice@example.com', allAreas: true, active: true },
    })
  })
})

describe('endpointResult', () => {
  it('throws add-on error payloads', async () => {
    await expect(
      endpointResult(json({ error: { code: 'Forbidden', message: 'not allowed' } }, 403)),
    ).rejects.toThrow('not allowed')
  })

  it('throws kcp Status refusals', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'feed forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
