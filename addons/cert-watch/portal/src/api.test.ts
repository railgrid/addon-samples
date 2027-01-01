import { describe, expect, it } from 'vitest'
import { certWatchAPI, verbResult } from './api'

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

describe('certWatchAPI', () => {
  it('lists watched endpoints through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'WatchedEndpointList', metadata: {}, items: [{ metadata: { name: 'api' } }] }))
    const api = certWatchAPI({ fetch, cluster: 'team1' })
    const items = await api.list()
    expect(items.map(e => e.metadata.name)).toEqual(['api'])
    expect(calls[0].url).toMatch(/^\/clusters\/team1\/apis\/certs\.samples\.railgrid\.ai\/v1alpha1\/watchedendpoints(\?|$)/)
  })

  it('calls check-now with POST and reads the probe result', async () => {
    const { fetch, calls } = fakeFetch(() => json({
      result: {
        name: 'api',
        result: { host: 'api.example.com', port: 443, probeMode: 'mock', health: 'Healthy', daysRemaining: 240, checkedAt: '2026-06-01T00:00:00Z', verified: true },
      },
    }))
    const api = certWatchAPI({ fetch, cluster: 'team1' })
    const res = await api.checkNow('api')
    expect(res.result.health).toBe('Healthy')
    expect(calls[0].url).toBe('/clusters/team1/apis/certs.samples.railgrid.ai/v1alpha1/watchedendpoints/api/check-now')
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: {} })
  })

  it('calls inspect-chain with GET', async () => {
    const { fetch, calls } = fakeFetch(() => json({
      result: { host: 'api.example.com', port: 443, probeMode: 'mock', health: 'Healthy', daysRemaining: 240, checkedAt: '2026-06-01T00:00:00Z', verified: true, chain: [] },
    }))
    const api = certWatchAPI({ fetch, cluster: 'team1' })
    const res = await api.inspectChain('api')
    expect(res.verified).toBe(true)
    expect(calls[0].url).toBe('/clusters/team1/apis/certs.samples.railgrid.ai/v1alpha1/watchedendpoints/api/inspect-chain')
    expect(calls[0].init?.method).toBe('GET')
  })

  it('deletes with uid precondition', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'Status', status: 'Success' }))
    await certWatchAPI({ fetch, cluster: 'team1' }).remove('api', 'uid-42')
    expect(calls[0].init?.method).toBe('DELETE')
    expect(JSON.parse(String(calls[0].init?.body))).toMatchObject({ preconditions: { uid: 'uid-42' } })
  })
})

describe('verbResult', () => {
  it('throws add-on error envelopes', async () => {
    await expect(verbResult(json({ error: { code: 'NotFound', message: 'no WatchedEndpoint x' } }, 404))).rejects.toThrow('no WatchedEndpoint x')
  })
  it('throws kcp status errors', async () => {
    await expect(verbResult(json({ kind: 'Status', message: 'forbidden: watchedendpoints/check-now' }, 403))).rejects.toThrow('forbidden')
  })
})
