import { describe, expect, it } from 'vitest'
import { envelopeResult, uptimeAPI } from './api'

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

const apiBase = '/clusters/team1/apis/uptime.samples.railgrid.ai/v1alpha1'

describe('uptimeAPI', () => {
  it('fetches overview, checks, and sla endpoints via GET', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/checks')) return json({ result: { checks: [{ id: 'c1' }] } })
      if (url.includes('/sla')) return json({ result: { days: 7, overallUptime: '99.90%', monitors: [] } })
      return json({ result: { monitorsTotal: 1, monitors: [] } })
    })
    const client = uptimeAPI({ fetch, cluster: 'team1' })
    const ov = await client.overview()
    const checks = await client.checks({ monitor: 'api-gw', limit: 25 })
    const sla = await client.sla(7)

    expect(ov.monitorsTotal).toBe(1)
    expect(checks).toHaveLength(1)
    expect(sla.days).toBe(7)
    expect(calls.map(c => c.url)).toEqual([
      `${apiBase}/overview`,
      `${apiBase}/checks?monitor=api-gw&limit=25`,
      `${apiBase}/sla?days=7`,
    ])
    expect(calls.every(c => c.init?.method === 'GET')).toBe(true)
  })

  it('wraps ALL verb POST payloads in {"input": ...} envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { monitor: { metadata: { name: 'api-gw' } } } }))
    const client = uptimeAPI({ fetch, cluster: 'team1' })

    await client.recordCheck('api-gw', { status: 'down', statusCode: 503, latencyMs: 120, errorMessage: 'timeout' })
    await client.pauseMonitor('api-gw')
    await client.resumeMonitor('api-gw')
    await client.acknowledgeMonitor('api-gw', true)
    await client.transitionWindow('maint-1', 'active')

    expect(calls.map(c => c.url)).toEqual([
      `${apiBase}/uptimemonitors/api-gw/record-check`,
      `${apiBase}/uptimemonitors/api-gw/pause`,
      `${apiBase}/uptimemonitors/api-gw/resume`,
      `${apiBase}/uptimemonitors/api-gw/acknowledge`,
      `${apiBase}/maintenancewindows/maint-1/transition`,
    ])
    for (const c of calls) {
      expect(c.init?.method).toBe('POST')
      expect(c.init?.headers).toMatchObject({ 'Content-Type': 'application/json' })
    }
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({
      input: { status: 'down', statusCode: 503, latencyMs: 120, errorMessage: 'timeout' },
    })
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: {} })
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({ input: {} })
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({ input: { acknowledged: true } })
    expect(JSON.parse(String(calls[4].init?.body))).toEqual({ input: { status: 'active' } })
  })
})

describe('envelopeResult', () => {
  it('throws add-on errors and kcp Status errors', async () => {
    await expect(envelopeResult(json({ error: { code: 'Forbidden', message: 'denied' } }, 403))).rejects.toThrow('denied')
    await expect(envelopeResult(json({ kind: 'Status', message: 'forbidden resource' }, 403))).rejects.toThrow('forbidden resource')
  })
})
