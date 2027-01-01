import { describe, expect, it } from 'vitest'
import { endpointResult, invoicingAPI } from './api'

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

const base = '/clusters/team1/apis/invoicing.samples.railgrid.ai/v1alpha1'

describe('invoicingAPI endpoints', () => {
  it('fetches overview, aging, integrations, and invoice-detail via GET', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const api = invoicingAPI({ fetch, cluster: 'team1' })
    await api.overview()
    await api.aging()
    await api.integrations()
    await api.invoiceDetail('inv-2026-0001')

    expect(calls.map(c => ({ method: c.init?.method, url: c.url }))).toEqual([
      { method: 'GET', url: `${base}/overview` },
      { method: 'GET', url: `${base}/aging` },
      { method: 'GET', url: `${base}/integrations` },
      { method: 'GET', url: `${base}/invoice-detail/inv-2026-0001` },
    ])
  })

  it('requests CSV exports with ?format=csv', async () => {
    const { fetch, calls } = fakeFetch(() => new Response('invoice_name\r\ninv-1\r\n', { status: 200 }))
    const api = invoicingAPI({ fetch, cluster: 'team1' })
    const allCsv = await api.exportCsv()
    const oneCsv = await api.exportCsv('inv-1')
    expect(allCsv).toContain('inv-1')
    expect(oneCsv).toContain('inv-1')
    expect(calls.map(c => c.url)).toEqual([
      `${base}/export?format=csv`,
      `${base}/invoice-detail/inv-1?format=csv`,
    ])
  })
})

describe('invoicingAPI verbs wrap body in {"input": ...}', () => {
  it('wraps every verb POST payload inside an input envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { invoice: {}, totals: {} } }))
    const api = invoicingAPI({ fetch, cluster: 'team1' })

    await api.addLine('inv-1', { description: 'Widgets', quantity: 2, unitPriceCents: 1500 })
    await api.deleteLine('inv-1', 'li_abc')
    await api.issue('inv-1', { issuedAt: '2026-06-01', dueAt: '2026-07-01' })
    await api.recordPayment('inv-1', { amountCents: 3000, method: 'ach', reference: 'ACH-1' })
    await api.voidInvoice('inv-1', { reason: 'duplicate' })
    await api.publishStatementDoc('inv-1', { title: 'Account Statement', includeCustomerInvoices: true })

    const expected = [
      {
        url: `${base}/invoices/inv-1/add-line`,
        body: { input: { description: 'Widgets', quantity: 2, unitPriceCents: 1500 } },
      },
      {
        url: `${base}/invoices/inv-1/delete-line`,
        body: { input: { id: 'li_abc' } },
      },
      {
        url: `${base}/invoices/inv-1/issue`,
        body: { input: { issuedAt: '2026-06-01', dueAt: '2026-07-01' } },
      },
      {
        url: `${base}/invoices/inv-1/record-payment`,
        body: { input: { amountCents: 3000, method: 'ach', reference: 'ACH-1' } },
      },
      {
        url: `${base}/invoices/inv-1/void`,
        body: { input: { reason: 'duplicate' } },
      },
      {
        url: `${base}/invoices/inv-1/publish-statement-doc`,
        body: { input: { title: 'Account Statement', includeCustomerInvoices: true } },
      },
    ]

    expect(calls).toHaveLength(expected.length)
    for (let i = 0; i < expected.length; i++) {
      expect(calls[i].init?.method).toBe('POST')
      expect(calls[i].url).toBe(expected[i].url)
      expect(JSON.parse(String(calls[i].init?.body))).toEqual(expected[i].body)
    }
  })
})

describe('endpointResult', () => {
  it('surfaces structured add-on errors', async () => {
    await expect(
      endpointResult(json({ error: { code: 'Overpayment', message: 'payment exceeds balance due' } }, 409)),
    ).rejects.toThrow('payment exceeds balance due')
  })

  it('surfaces kcp Status errors', async () => {
    await expect(
      endpointResult(json({ kind: 'Status', message: 'invoices is forbidden' }, 403)),
    ).rejects.toThrow('forbidden')
  })
})
