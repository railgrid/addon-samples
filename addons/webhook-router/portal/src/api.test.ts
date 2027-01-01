import { describe, expect, it } from 'vitest'
import { endpointResult, webhookRouterAPI } from './api'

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
const apiBase = '/clusters/team1/apis/webhooks.samples.railgrid.ai/v1alpha1'

describe('webhookRouterAPI', () => {
  it('lists WebhookEndpoints through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() =>
      json({ kind: 'WebhookEndpointList', metadata: {}, items: [{ metadata: { name: 'stripe' } }] }),
    )
    const items = await webhookRouterAPI({ fetch, cluster: 'team1' }).list()
    expect(items.map(e => e.metadata.name)).toEqual(['stripe'])
    expect(calls[0].url.startsWith(`${apiBase}/webhookendpoints`)).toBe(true)
  })

  it('calls GET /deliveries with query filters', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { deliveries: [{ id: 'dlv_1' }] } }))
    const out = await webhookRouterAPI({ fetch, cluster: 'team1' }).deliveries({
      endpoint: 'stripe',
      eventType: 'invoice.paid',
      verified: 'true',
      limit: 25,
    })
    expect(out.deliveries[0].id).toBe('dlv_1')
    expect(calls[0].init?.method).toBe('GET')
    expect(calls[0].url).toBe(`${apiBase}/deliveries?endpoint=stripe&eventType=invoice.paid&verified=true&limit=25`)
  })

  it('calls GET /stats', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { total: 4, verified: 3, rejected: 1, filtered: 0, replayed: 2, verificationRate: 75, bySource: {}, byEventType: {} } }))
    const out = await webhookRouterAPI({ fetch, cluster: 'team1' }).stats()
    expect(out.total).toBe(4)
    expect(calls[0].url).toBe(`${apiBase}/stats`)
  })

  it('posts simulate and replay verbs', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = webhookRouterAPI({ fetch, cluster: 'team1' })
    await client.simulate('stripe', 'invoice.paid')
    await client.replay('stripe', 'dlv_1')
    expect(calls[0].url).toBe(`${apiBase}/webhookendpoints/stripe/simulate`)
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { eventType: 'invoice.paid' } })
    expect(calls[1].url).toBe(`${apiBase}/webhookendpoints/stripe/replay`)
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: { deliveryID: 'dlv_1' } })
  })
})

describe('endpointResult', () => {
  it('throws add-on errors', async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'denied' } }, 403))).rejects.toThrow('denied')
  })
  it('throws kcp Status refusals', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'deliveries is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
