import { describe, expect, it } from 'vitest'
import { endpointResult, okrsAPI } from './api'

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
const base = '/clusters/ws-test/apis/okrs.samples.railgrid.ai/v1alpha1'

describe('okrsAPI', () => {
  it('calls GET overview, alignment, and checkins endpoints', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true, checkins: [] } }))
    const api = okrsAPI({ fetch, cluster: 'ws-test' })
    await api.overview()
    await api.alignment('q1-2027')
    await api.checkins({ objective: 'obj-1', limit: 25 })

    expect(calls[0].url).toBe(`${base}/overview`)
    expect(calls[0].init?.method).toBe('GET')
    expect(calls[1].url).toBe(`${base}/alignment?cycle=q1-2027`)
    expect(calls[1].init?.method).toBe('GET')
    expect(calls[2].url).toBe(`${base}/checkins?objective=obj-1&limit=25`)
    expect(calls[2].init?.method).toBe('GET')
  })

  it('wraps keyresults/checkin verb POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() =>
      json({ result: { keyResult: 'kr-latency', progressPct: 75, status: 'on_track', objectiveProgressPct: 75 } }),
    )
    const api = okrsAPI({ fetch, cluster: 'ws-test' })
    await api.checkinKeyResult('kr-latency', { value: 165, confidence: 'high', note: 'Cache rollout' })

    expect(calls[0].url).toBe(`${base}/keyresults/kr-latency/checkin`)
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({
      input: { value: 165, confidence: 'high', note: 'Cache rollout' },
    })
  })

  it('wraps objectives/update-status verb POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { objective: 'obj-1', state: 'at_risk' } }))
    const api = okrsAPI({ fetch, cluster: 'ws-test' })
    await api.updateObjectiveStatus('obj-1', 'at_risk')

    expect(calls[0].url).toBe(`${base}/objectives/obj-1/update-status`)
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({
      input: { state: 'at_risk' },
    })
  })

  it('wraps cycles/close-cycle verb POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() =>
      json({ result: { cycle: 'q1-2027', state: 'closed', snapshot: { objectiveCount: 4, keyResultCount: 8, avgProgressPct: 68, atRiskCount: 1 } } }),
    )
    const api = okrsAPI({ fetch, cluster: 'ws-test' })
    await api.closeCycle('q1-2027')

    expect(calls[0].url).toBe(`${base}/cycles/q1-2027/close-cycle`)
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({
      input: {},
    })
  })
})

describe('endpointResult', () => {
  it('throws the add-on error message', async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'denied' } }, 403))).rejects.toThrow('denied')
  })

  it('throws kcp Status message', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'cycles is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
