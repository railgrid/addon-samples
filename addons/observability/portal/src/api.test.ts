import { describe, expect, it } from 'vitest'
import { endpointResult, observabilityAPI } from './api'

function fakeFetch(answer: (url: string, init?: RequestInit) => Response) {
  const calls: Array<{ url: string; init?: RequestInit }> = []
  const fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    calls.push({ url, init })
    return answer(url, init)
  }
  return { fetch, calls }
}

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const base = '/clusters/team1/apis/observability.samples.railgrid.ai/v1alpha1'

describe('observabilityAPI', () => {
  it('lists telemetrysources through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'TelemetrySourceList', metadata: {}, items: [{ metadata: { name: 'demo' } }] }))
    const items = await observabilityAPI({ fetch, cluster: 'team1' }).listSources()
    expect(items.map(s => s.metadata.name)).toEqual(['demo'])
    expect(calls[0].url.startsWith(`${base}/telemetrysources`)).toBe(true)
  })

  it('calls GET /monitors with filters and GET /overview', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { monitors: [] } }))
    const api = observabilityAPI({ fetch, cluster: 'team1' })
    await api.monitors({ state: 'Alert', service: 'api-gateway', q: '5xx' })
    await api.overview()
    expect(calls[0].url).toBe(`${base}/monitors?state=Alert&service=api-gateway&q=5xx`)
    expect(calls[1].url).toBe(`${base}/overview`)
  })

  it('calls query and silence lifecycle verbs via POST', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { summary: 'ok' } }))
    const api = observabilityAPI({ fetch, cluster: 'team1' })
    await api.querySource('demo', { kind: 'metrics', query: 'up', rangeMinutes: 15 })
    await api.approveSilence('sil-1', 'ok')
    await api.rejectSilence('sil-2', 'no')
    await api.revokeSilence('sil-3', 'done')
    expect(calls[0].url).toBe(`${base}/telemetrysources/demo/query`)
    expect(calls[1].url).toBe(`${base}/silencerequests/sil-1/approve`)
    expect(calls[2].url).toBe(`${base}/silencerequests/sil-2/reject`)
    expect(calls[3].url).toBe(`${base}/silencerequests/sil-3/revoke`)
    expect(calls.every(c => c.init?.method === 'POST')).toBe(true)
  })
})

describe('endpointResult', () => {
  it('throws add-on errors', async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'denied' } }, 403))).rejects.toThrow('denied')
  })
})
