import { describe, expect, it } from 'vitest'
import { crmAPI, endpointResult } from './api'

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

const apiPrefix = '/clusters/team1/apis/crm.samples.railgrid.ai/v1alpha1'

describe('crmAPI', () => {
  it('lists accounts through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'AccountList', metadata: {}, items: [{ metadata: { name: 'acme' } }] }))
    const items = await crmAPI({ fetch, cluster: 'team1' }).listAccounts()
    expect(items.map(a => a.metadata.name)).toEqual(['acme'])
    expect(calls[0].url.startsWith(`${apiPrefix}/accounts`)).toBe(true)
  })

  it('calls GET /pipeline endpoint', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { stages: [], openPipelineCents: 1000 } }))
    const out = await crmAPI({ fetch, cluster: 'team1' }).pipeline()
    expect(out.openPipelineCents).toBe(1000)
    expect(calls[0].init?.method).toBe('GET')
    expect(calls[0].url).toBe(`${apiPrefix}/pipeline`)
  })

  it('calls GET /activities with filters', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { activities: [] } }))
    await crmAPI({ fetch, cluster: 'team1' }).activities({ entityKind: 'Account', entityUID: 'u1', includeDeals: true, limit: 25 })
    expect(calls[0].url).toBe(`${apiPrefix}/activities?entityKind=Account&entityUID=u1&includeDeals=true&limit=25`)
  })

  it('calls GET /search with query', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { query: 'acme', accounts: [], contacts: [], deals: [], activities: [] } }))
    await crmAPI({ fetch, cluster: 'team1' }).search('acme', 10)
    expect(calls[0].url).toBe(`${apiPrefix}/search?q=acme&limit=10`)
  })

  it('POSTs verbs with {"input": ...} envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = crmAPI({ fetch, cluster: 'team1' })
    await client.advanceDealStage('d1', { stage: 'proposal', note: 'Sent deck' })
    await client.logDealActivity('d1', { activityType: 'call', subject: 'Sync' })
    await client.logAccountActivity('acme', { activityType: 'note', subject: 'QBR' })

    expect(calls[0].url).toBe(`${apiPrefix}/deals/d1/advance-stage`)
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { stage: 'proposal', note: 'Sent deck' } })
    expect(calls[1].url).toBe(`${apiPrefix}/deals/d1/log-activity`)
    expect(calls[2].url).toBe(`${apiPrefix}/accounts/acme/log-activity`)
  })
})

describe('endpointResult', () => {
  it('throws add-on error envelope', async () => {
    await expect(endpointResult(json({ error: { code: 'BadInput', message: 'lossReason is required' } }, 400))).rejects.toThrow('lossReason is required')
  })

  it('throws Kubernetes Status refusal', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
