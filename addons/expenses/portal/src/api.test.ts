import { describe, expect, it, vi } from 'vitest'
import { envelopeResult, expensesAPI } from './api'

function okJSON(result: unknown): Response {
  return new Response(JSON.stringify({ result }), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('expensesAPI verb envelopes', () => {
  it('wraps every POST verb payload in {"input": ...}', async () => {
    const calls: Array<{ url: string; method: string; body: unknown }> = []
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      const method = init?.method ?? 'GET'
      const body = init?.body ? JSON.parse(String(init.body)) : undefined
      calls.push({ url, method, body })
      return okJSON({ ok: true })
    })

    const api = expensesAPI({ cluster: 'ws-test', fetch: fetchMock })

    await api.addItem('q4-onsite', {
      merchant: 'Delta',
      category: 'Travel',
      amountCents: 42000,
      currency: 'USD',
      incurredOn: '2026-12-01',
      receiptRef: 'rcpt-1',
      memo: 'Airfare',
      reimbursable: true,
    })
    await api.deleteItem('q4-onsite', 'item-123')
    await api.submitReport('q4-onsite', 'Ready for review')
    await api.approveReport('q4-onsite', 'Looks good')
    await api.rejectReport('q4-onsite', 'Missing receipt')
    await api.reimburseReport('q4-onsite', 'Paid via ACH')

    expect(calls).toHaveLength(6)

    const verbs = ['add-item', 'delete-item', 'submit', 'approve', 'reject', 'reimburse']
    verbs.forEach((verb, idx) => {
      expect(calls[idx].method).toBe('POST')
      expect(calls[idx].url).toContain(`/expensereports/q4-onsite/${verb}`)
      expect(calls[idx].body).toHaveProperty('input')
      expect(Object.keys(calls[idx].body as Record<string, unknown>)).toEqual(['input'])
    })

    expect(calls[0].body).toEqual({
      input: {
        merchant: 'Delta',
        category: 'Travel',
        amountCents: 42000,
        currency: 'USD',
        incurredOn: '2026-12-01',
        receiptRef: 'rcpt-1',
        memo: 'Airfare',
        reimbursable: true,
      },
    })
    expect(calls[1].body).toEqual({ input: { itemId: 'item-123' } })
    expect(calls[2].body).toEqual({ input: { note: 'Ready for review' } })
    expect(calls[3].body).toEqual({ input: { note: 'Looks good' } })
    expect(calls[4].body).toEqual({ input: { reason: 'Missing receipt' } })
    expect(calls[5].body).toEqual({ input: { note: 'Paid via ACH' } })
  })

  it('calls GET endpoints with query parameters', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      expect(init?.method).toBe('GET')
      if (url.includes('/export')) {
        return new Response('id,report_name\n', { status: 200, headers: { 'Content-Type': 'text/csv' } })
      }
      return okJSON({ items: [] })
    })

    const api = expensesAPI({ cluster: 'ws-test', fetch: fetchMock })
    await api.overview()
    await api.items({ reportUID: 'uid-1', category: 'Meals', violationsOnly: true, limit: 50 })
    await api.summary('uid-1')
    const csv = await api.exportCSV('uid-1')

    expect(String(fetchMock.mock.calls[0][0])).toContain('/overview')
    expect(String(fetchMock.mock.calls[1][0])).toContain('reportUID=uid-1')
    expect(String(fetchMock.mock.calls[1][0])).toContain('category=Meals')
    expect(String(fetchMock.mock.calls[1][0])).toContain('violationsOnly=true')
    expect(String(fetchMock.mock.calls[1][0])).toContain('limit=50')
    expect(String(fetchMock.mock.calls[2][0])).toContain('/summary?reportUID=uid-1')
    expect(csv).toContain('id,report_name')
  })

  it('surfaces structured errors from envelopeResult', async () => {
    const errResp = new Response(
      JSON.stringify({ error: { code: 'BadInput', message: 'amountCents must be positive' } }),
      { status: 400, headers: { 'Content-Type': 'application/json' } },
    )
    await expect(envelopeResult(errResp)).rejects.toThrow('amountCents must be positive')
  })
})
