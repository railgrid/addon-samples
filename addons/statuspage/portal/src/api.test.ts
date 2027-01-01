import { describe, expect, it, vi } from 'vitest'
import { envelopeResult, errorMessage, statuspageAPI } from './api'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('statuspageAPI', () => {
  it('calls backend summary, updates, and uptime endpoints via ctx.fetch', async () => {
    const calls: Array<{ url: string; method?: string }> = []
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(input), method: init?.method })
      return jsonResponse({ result: { ok: true } })
    })

    const api = statuspageAPI({ fetch: fetchMock as unknown as typeof fetch, cluster: 'ws-demo' })
    await api.summary()
    await api.updates({ incidentUID: 'uid-1', incident: 'inc-1' })
    await api.uptime({ component: 'api', days: 30 })

    expect(calls[0].url).toContain('/clusters/ws-demo/apis/statuspage.samples.railgrid.ai/v1alpha1/summary')
    expect(calls[1].url).toContain('/updates?incidentUID=uid-1&incident=inc-1')
    expect(calls[2].url).toContain('/uptime?component=api&days=30')
    expect(calls.every(c => c.method === 'GET')).toBe(true)
  })

  it('posts verbs with JSON payloads via ctx.fetch', async () => {
    const calls: Array<{ url: string; method?: string; body?: string }> = []
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(input), method: init?.method, body: String(init?.body || '') })
      return jsonResponse({ result: { status: 'ok' } })
    })

    const api = statuspageAPI({ fetch: fetchMock as unknown as typeof fetch, cluster: 'ws-demo' })
    await api.setComponentStatus('api', 'degraded')
    await api.recordUptime('api', { day: '2026-12-29', uptimePct: 99.5, downtimeMinutes: 7, incidentsCount: 1 })
    await api.postIncidentUpdate('inc-1', { status: 'monitoring', message: 'Stabilizing' })
    await api.resolveIncident('inc-1', { postmortemSummary: 'Root cause fixed' })
    await api.transitionMaintenance('mw-1', 'in_progress')

    expect(calls[0].url).toContain('/servicecomponents/api/set-status')
    expect(calls[1].url).toContain('/servicecomponents/api/record-uptime')
    expect(calls[2].url).toContain('/statusincidents/inc-1/post-update')
    expect(calls[3].url).toContain('/statusincidents/inc-1/resolve')
    expect(calls[4].url).toContain('/maintenancewindows/mw-1/transition')
    expect(calls.every(c => c.method === 'POST')).toBe(true)
    expect(JSON.parse(calls[0].body!)).toEqual({ input: { status: 'degraded' } })
    expect(JSON.parse(calls[1].body!)).toEqual({ input: { day: '2026-12-29', uptimePct: 99.5, downtimeMinutes: 7, incidentsCount: 1 } })
    expect(JSON.parse(calls[2].body!)).toEqual({ input: { status: 'monitoring', message: 'Stabilizing' } })
    expect(JSON.parse(calls[3].body!)).toEqual({ input: { postmortemSummary: 'Root cause fixed' } })
    expect(JSON.parse(calls[4].body!)).toEqual({ input: { status: 'in_progress' } })
  })

  it('unwraps envelope results and throws structured errors', async () => {
    await expect(envelopeResult(jsonResponse({ result: { count: 3 } }))).resolves.toEqual({ count: 3 })
    await expect(envelopeResult(jsonResponse({ error: { code: 'Forbidden', message: 'denied' } }, 403))).rejects.toThrow('denied')
    expect(errorMessage(new Error('boom'))).toBe('boom')
  })
})
