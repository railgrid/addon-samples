import { describe, expect, it } from 'vitest'
import { endpointResult, helpdeskAPI } from './api'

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

const apiPrefix = '/clusters/team1/apis/helpdesk.samples.railgrid.ai/v1alpha1'

describe('helpdeskAPI', () => {
  it('lists queues, tickets, and macros via ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/supportqueues')) return json({ kind: 'SupportQueueList', metadata: {}, items: [{ metadata: { name: 'q1' } }] })
      if (url.includes('/replymacros')) return json({ kind: 'ReplyMacroList', metadata: {}, items: [{ metadata: { name: 'm1' } }] })
      return json({ kind: 'TicketList', metadata: {}, items: [{ metadata: { name: 't1' } }] })
    })
    const client = helpdeskAPI({ fetch, cluster: 'team1' })
    const [queues, tickets, macros] = await Promise.all([
      client.listQueues(),
      client.listTickets(),
      client.listMacros(),
    ])
    expect(queues.map(q => q.metadata.name)).toEqual(['q1'])
    expect(tickets.map(t => t.metadata.name)).toEqual(['t1'])
    expect(macros.map(m => m.metadata.name)).toEqual(['m1'])
    expect(calls[0].url.startsWith(`${apiPrefix}/supportqueues`)).toBe(true)
    expect(calls[1].url.startsWith(`${apiPrefix}/tickets`)).toBe(true)
    expect(calls[2].url.startsWith(`${apiPrefix}/replymacros`)).toBe(true)
  })

  it('queries inbox, messages, and metrics endpoints', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/inbox')) return json({ result: { items: [], total: 0 } })
      if (url.includes('/messages')) return json({ result: { ticketName: 'tkt-1', ticketUID: 'u1', items: [], total: 0 } })
      return json({ result: { totalTickets: 3 } })
    })
    const client = helpdeskAPI({ fetch, cluster: 'team1' })
    await client.inbox({ queue: 'platform-support', status: 'open', breached: true, q: 'oidc', limit: 50 })
    await client.messages('tkt-1', 'u1')
    const metrics = await client.metrics()

    expect(metrics.totalTickets).toBe(3)
    expect(calls[0].url).toBe(
      `${apiPrefix}/inbox?queue=platform-support&status=open&q=oidc&breached=true&limit=50`,
    )
    expect(calls[1].url).toBe(`${apiPrefix}/messages?ticket=tkt-1&ticketUID=u1`)
    expect(calls[2].url).toBe(`${apiPrefix}/metrics`)
  })

  it('posts ticket verbs reply, transition, assign, and rate', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ticket: { name: 'tkt-1' } } }))
    const client = helpdeskAPI({ fetch, cluster: 'team1' })

    await client.reply('tkt-1', { body: 'Working on it', visibility: 'internal' })
    await client.transition('tkt-1', 'resolved')
    await client.assign('tkt-1', 'devon@acme.io')
    await client.rate('tkt-1', 5, 'Fast fix')

    expect(calls.map(c => `${c.init?.method} ${c.url}`)).toEqual([
      `POST ${apiPrefix}/tickets/tkt-1/reply`,
      `POST ${apiPrefix}/tickets/tkt-1/transition`,
      `POST ${apiPrefix}/tickets/tkt-1/assign`,
      `POST ${apiPrefix}/tickets/tkt-1/rate`,
    ])
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { body: 'Working on it', visibility: 'internal' } })
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: { status: 'resolved' } })
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({ input: { assignee: 'devon@acme.io' } })
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({ input: { rating: 5, comment: 'Fast fix' } })
  })

  it('calls integrations endpoint and escalation/KB/planner verbs with { input } envelope', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/integrations')) return json({ result: { factory: { available: true } } })
      return json({ result: { ok: true } })
    })
    const client = helpdeskAPI({ fetch, cluster: 'team1' })
    const status = await client.integrations()
    await client.escalateFactory('tkt-1', { pipelineRef: 'railgrid-e7uwh0', reproductionSteps: 'Step 1' })
    await client.publishKBDoc('tkt-1', { title: 'KB: OIDC', rootCause: 'Cookie SameSite' })
    await client.linkPlanner('tkt-1', { issue: 'ENG-42', addComment: true })

    expect(status.factory.available).toBe(true)
    expect(calls.map(c => `${c.init?.method} ${c.url}`)).toEqual([
      `GET ${apiPrefix}/integrations`,
      `POST ${apiPrefix}/tickets/tkt-1/escalate-factory`,
      `POST ${apiPrefix}/tickets/tkt-1/publish-kb-doc`,
      `POST ${apiPrefix}/tickets/tkt-1/link-planner`,
    ])
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({
      input: { pipelineRef: 'railgrid-e7uwh0', reproductionSteps: 'Step 1' },
    })
  })
})

describe('endpointResult', () => {
  it('throws the add-on error message or HTTP status fallback', async () => {
    await expect(
      endpointResult(json({ error: { code: 'Forbidden', message: 'you may not reply to tickets' } }, 403)),
    ).rejects.toThrow('you may not reply to tickets')

    await expect(
      endpointResult(json({ kind: 'Status', message: 'tickets is forbidden' }, 403)),
    ).rejects.toThrow('forbidden')
  })
})
