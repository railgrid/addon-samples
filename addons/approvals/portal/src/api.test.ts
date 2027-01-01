import { describe, expect, it, vi } from 'vitest'
import { approvalsAPI, unwrapEnvelope } from './api'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('approvalsAPI verb envelopes', () => {
  it('wraps every verb POST body in {"input": ...}', async () => {
    const calls: Array<{ url: string; method: string; body: unknown }> = []
    const mockFetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({
        url: String(input),
        method: init?.method ?? 'GET',
        body: init?.body ? JSON.parse(String(init.body)) : undefined,
      })
      return jsonResponse({
        result: {
          request: { metadata: { name: 'req-1' } },
          decision: { id: 'd-1', decision: 'approved' },
          advanced: false,
          completed: false,
        },
      })
    })

    const api = approvalsAPI({ fetch: mockFetch as unknown as typeof fetch, cluster: 'root:ws-demo' })

    await api.approve('req-1', { actor: 'alice@co.io', comment: 'LGTM' })
    await api.reject('req-1', { actor: 'bob@co.io', comment: 'Missing quote' })
    await api.escalate('req-1', { actor: 'carol@co.io', comment: 'Urgent' })
    await api.cancel('req-1', { comment: 'Duplicate' })

    expect(calls).toHaveLength(4)

    expect(calls[0].method).toBe('POST')
    expect(calls[0].url).toContain('/approvalrequests/req-1/approve')
    expect(calls[0].body).toEqual({ input: { actor: 'alice@co.io', comment: 'LGTM' } })

    expect(calls[1].method).toBe('POST')
    expect(calls[1].url).toContain('/approvalrequests/req-1/reject')
    expect(calls[1].body).toEqual({ input: { actor: 'bob@co.io', comment: 'Missing quote' } })

    expect(calls[2].method).toBe('POST')
    expect(calls[2].url).toContain('/approvalrequests/req-1/escalate')
    expect(calls[2].body).toEqual({ input: { actor: 'carol@co.io', comment: 'Urgent' } })

    expect(calls[3].method).toBe('POST')
    expect(calls[3].url).toContain('/approvalrequests/req-1/cancel')
    expect(calls[3].body).toEqual({ input: { comment: 'Duplicate' } })
  })

  it('sends query parameters on GET endpoints and unwraps result envelopes', async () => {
    const mockFetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      expect(init?.method).toBe('GET')
      if (url.includes('/inbox')) {
        expect(url).toContain('actor=alice%40co.io')
        expect(url).toContain('state=pending')
        expect(url).toContain('category=purchase')
        return jsonResponse({ result: { items: [], total: 0 } })
      }
      if (url.includes('/audit')) {
        expect(url).toContain('request=req-1')
        expect(url).toContain('limit=50')
        return jsonResponse({ result: { decisions: [], total: 0 } })
      }
      return jsonResponse({ result: { pendingCount: 2, breachedCount: 1 } })
    })

    const api = approvalsAPI({ fetch: mockFetch as unknown as typeof fetch, cluster: 'root:ws-demo' })
    const ov = await api.overview()
    const inbox = await api.inbox({ actor: 'alice@co.io', state: 'pending', category: 'purchase' })
    const audit = await api.audit({ request: 'req-1', limit: 50 })

    expect(ov.pendingCount).toBe(2)
    expect(inbox.total).toBe(0)
    expect(audit.total).toBe(0)
  })

  it('throws readable error messages from API error envelopes', async () => {
    const res = jsonResponse({ error: { code: 'DuplicateVote', message: 'alice@co.io has already approved this stage' } }, 409)
    await expect(unwrapEnvelope(res)).rejects.toThrow('alice@co.io has already approved this stage')
  })
})
