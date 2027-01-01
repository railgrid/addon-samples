import { describe, expect, it } from 'vitest'
import { endpointResult, marketRadarAPI } from './api'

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
const api = '/clusters/team1/apis/radar.samples.railgrid.ai/v1alpha1'

describe('marketRadarAPI', () => {
  it('lists watchsources through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'WatchSourceList', metadata: {}, items: [{ metadata: { name: 'a' } }] }))
    const items = await marketRadarAPI({ fetch, cluster: 'team1' }).listSources()
    expect(items.map(s => s.metadata.name)).toEqual(['a'])
    expect(calls[0].url.startsWith(`${api}/watchsources`)).toBe(true)
  })

  it('calls the items endpoint with filters', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { sinceDays: 7, category: 'competitor', source: '', q: 'rbac', items: [] } }))
    await marketRadarAPI({ fetch, cluster: 'team1' }).items({ category: 'competitor', q: 'rbac', sinceDays: 7 })
    expect(calls[0].init?.method).toBe('GET')
    expect(calls[0].url).toBe(`${api}/items?category=competitor&q=rbac&sinceDays=7`)
  })

  it('calls the digest endpoint', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { sinceDays: 30, totalItems: 0, byCategory: [], bySource: [], newest: [] } }))
    await marketRadarAPI({ fetch, cluster: 'team1' }).digest(30)
    expect(calls[0].url).toBe(`${api}/digest?sinceDays=30`)
  })

  it('invokes the poll-now verb via POST', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { newItems: 2, totalItems: 5, contentHash: 'abc', lastPolledAt: '2026-12-28T00:00:00Z' } }))
    const res = await marketRadarAPI({ fetch, cluster: 'team1' }).pollNow('acme-watch')
    expect(res.newItems).toBe(2)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].url).toBe(`${api}/watchsources/acme-watch/poll-now`)
  })
})

describe('endpointResult', () => {
  it('throws the add-on error envelope', async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'denied' } }, 403))).rejects.toThrow('denied')
  })
  it('throws kcp Status refusals', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'items is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
