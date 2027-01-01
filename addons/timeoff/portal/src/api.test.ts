import { describe, expect, it } from 'vitest'
import { endpointResult, timeoffAPI } from './api'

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

const apiPrefix = '/clusters/acme/apis/timeoff.samples.railgrid.ai/v1alpha1'

describe('timeoffAPI endpoints', () => {
  it('calls GET overview, employee-detail, calendar, and export endpoints', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/export')) return new Response('record_type\r\n', { status: 200, headers: { 'Content-Type': 'text/csv' } })
      return json({ result: { ok: true } })
    })
    const client = timeoffAPI({ fetch, cluster: 'acme' })
    await client.overview()
    await client.employeeDetail('maya-lin')
    await client.calendar({ from: '2027-01-04', to: '2027-01-31', department: 'Engineering' })
    const csv = await client.exportCSV('all')

    expect(csv).toBe('record_type\r\n')
    expect(calls[0].url).toBe(`${apiPrefix}/overview`)
    expect(calls[0].init?.method).toBe('GET')
    expect(calls[1].url).toBe(`${apiPrefix}/employee-detail/maya-lin`)
    expect(calls[2].url).toBe(`${apiPrefix}/calendar?from=2027-01-04&to=2027-01-31&department=Engineering`)
    expect(calls[3].url).toBe(`${apiPrefix}/export?kind=all`)
  })
})

describe('timeoffAPI verb envelopes', () => {
  it('wraps request-leave payload in JSON { input } envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { request: { id: 'lr-1' }, balance: { availableHours: 80 } } }))
    const payload = { startDate: '2027-01-04', endDate: '2027-01-05', hours: 16, reason: 'Ski trip' }
    await timeoffAPI({ fetch, cluster: 'acme' }).requestLeave('maya-lin', payload)

    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].url).toBe(`${apiPrefix}/employeebalances/maya-lin/request-leave`)
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: payload }))
  })

  it('wraps decide-leave payload in JSON { input } envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { request: { id: 'lr-1' }, balance: { availableHours: 80 } } }))
    const payload = { requestId: 'lr-1', decision: 'approve' as const, decisionNote: 'Enjoy!' }
    await timeoffAPI({ fetch, cluster: 'acme' }).decideLeave('maya-lin', payload)

    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].url).toBe(`${apiPrefix}/employeebalances/maya-lin/decide-leave`)
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: payload }))
  })

  it('wraps cancel-leave payload in JSON { input } envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { request: { id: 'lr-1' }, balance: { availableHours: 96 } } }))
    const payload = { requestId: 'lr-1', note: 'Plans changed' }
    await timeoffAPI({ fetch, cluster: 'acme' }).cancelLeave('maya-lin', payload)

    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].url).toBe(`${apiPrefix}/employeebalances/maya-lin/cancel-leave`)
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: payload }))
  })

  it('wraps adjust-balance payload in JSON { input } envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { entry: { id: 'lg-1' }, balance: { availableHours: 104 } } }))
    const payload = { kind: 'carryover' as const, deltaHours: 8, note: 'FY26 carryover' }
    await timeoffAPI({ fetch, cluster: 'acme' }).adjustBalance('maya-lin', payload)

    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].url).toBe(`${apiPrefix}/employeebalances/maya-lin/adjust-balance`)
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: payload }))
  })
})

describe('endpointResult', () => {
  it('throws the add-on error message', async () => {
    await expect(endpointResult(json({ error: { code: 'OverlapConflict', message: 'overlaps existing request' } }, 409))).rejects.toThrow(
      'overlaps existing request',
    )
  })
  it('throws kcp status message', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
