import { describe, expect, it } from 'vitest'
import { analyticsAPI, endpointResult } from './api'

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
const api = '/clusters/team1/apis/analytics.samples.railgrid.ai/v1alpha1'

describe('analyticsAPI', () => {
  it('lists AnalyticsSources and SavedInsights via ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ metadata: {}, items: [{ metadata: { name: 'demo' } }] }))
    const client = analyticsAPI({ fetch, cluster: 'team1' })
    expect((await client.listSources()).map(s => s.metadata.name)).toEqual(['demo'])
    expect((await client.listInsights()).map(i => i.metadata.name)).toEqual(['demo'])
    expect(calls[0].url.startsWith(`${api}/analyticssources`)).toBe(true)
    expect(calls[1].url.startsWith(`${api}/savedinsights`)).toBe(true)
  })

  it('calls GET /snapshots and GET /summary endpoints', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { snapshots: [], insights: [] } }))
    const client = analyticsAPI({ fetch, cluster: 'team1' })
    await client.snapshots('uid-123', 15)
    await client.summary()
    expect(calls[0].url).toBe(`${api}/snapshots?insight=uid-123&limit=15`)
    expect(calls[0].init?.method).toBe('GET')
    expect(calls[1].url).toBe(`${api}/summary`)
    expect(calls[1].init?.method).toBe('GET')
  })

  it('calls run-query and refresh verbs via POST', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { headlineValue: '42' } }))
    const client = analyticsAPI({ fetch, cluster: 'team1' })
    await client.runQuery('demo-saas', { insightType: 'trend', events: ['page_view'], rangeDays: 7 })
    await client.refreshInsight('dau-trend')
    expect(calls[0].url).toBe(`${api}/analyticssources/demo-saas/run-query`)
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({
      input: { insightType: 'trend', events: ['page_view'], rangeDays: 7 },
    })
    expect(calls[1].url).toBe(`${api}/savedinsights/dau-trend/refresh`)
    expect(calls[1].init?.method).toBe('POST')
  })
})

describe('endpointResult', () => {
  it('throws the add-on error message', async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'denied' } }, 403))).rejects.toThrow('denied')
  })
  it('throws kcp Status messages', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'snapshots is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
