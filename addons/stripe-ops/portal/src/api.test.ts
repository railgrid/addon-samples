import { describe, expect, it } from 'vitest'
import { stripeOpsAPI, verbResult } from './api'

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
const base = '/clusters/team1/apis/stripeops.samples.railgrid.ai/v1alpha1'

describe('stripeOpsAPI', () => {
  it('calls lookup-customer verb on stripeconnections', async () => {
    const { fetch, calls } = fakeFetch(() =>
      json({ result: { mode: 'mock', accountName: 'Demo', query: 'acme', customers: [], subscriptions: [], charges: [] } }),
    )
    const api = stripeOpsAPI({ fetch, cluster: 'team1' })
    const res = await api.connections.lookupCustomer('demo-stripe', 'acme')
    expect(res.mode).toBe('mock')
    expect(calls[0].url).toBe(`${base}/stripeconnections/demo-stripe/lookup-customer`)
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { query: 'acme' } })
  })

  it('calls approve-and-issue, reject, and audit-events verbs on refundrequests', async () => {
    const { fetch, calls } = fakeFetch((url) => {
      if (url.endsWith('/approve-and-issue')) {
        return json({ result: { stripeRefundID: 're_mock_abc', phase: 'Issued', reviewedBy: 'alice', reviewedAt: '2026-12-28T00:00:00Z' } })
      }
      if (url.endsWith('/reject')) {
        return json({ result: { phase: 'Rejected', reviewedBy: 'bob', reviewedAt: '2026-12-28T00:00:00Z', lastError: 'Out of policy' } })
      }
      return json({ result: { events: [{ id: 'evt_1', objectUID: 'u1', eventType: 'requested', actor: 'system', detail: 'created', createdAt: '2026-12-28T00:00:00Z' }] } })
    })

    const api = stripeOpsAPI({ fetch, cluster: 'team1' })
    const issued = await api.refunds.approveAndIssue('rf-1', 'Verified duplicate')
    expect(issued.stripeRefundID).toBe('re_mock_abc')
    expect(calls[0].url).toBe(`${base}/refundrequests/rf-1/approve-and-issue`)

    const rejected = await api.refunds.reject('rf-1', 'Out of policy')
    expect(rejected.phase).toBe('Rejected')
    expect(calls[1].url).toBe(`${base}/refundrequests/rf-1/reject`)

    const events = await api.refunds.auditEvents('rf-1')
    expect(events).toHaveLength(1)
    expect(calls[2].url).toBe(`${base}/refundrequests/rf-1/audit-events`)
    expect(calls[2].init?.method).toBe('GET')
  })
})

describe('verbResult', () => {
  it('surfaces add-on error envelope', async () => {
    await expect(
      verbResult(json({ error: { code: 'PolicyViolation', message: 'exceeds connection policy cap' } }, 422)),
    ).rejects.toThrow('exceeds connection policy cap')
  })

  it('surfaces kcp Status refusal', async () => {
    await expect(
      verbResult(json({ kind: 'Status', message: 'forbidden: refundrequests/approve-and-issue' }, 403)),
    ).rejects.toThrow('forbidden')
  })
})
