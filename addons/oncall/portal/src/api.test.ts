import { describe, expect, it } from 'vitest'
import { endpointResult, oncallAPI } from './api'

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
const api = '/clusters/team1/apis/oncall.samples.railgrid.ai/v1alpha1'

describe('oncallAPI', () => {
  it('lists incidents and connections through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'List', metadata: {}, items: [{ metadata: { name: 'inc-1' } }] }))
    const client = oncallAPI({ fetch, cluster: 'team1' })
    const incidents = await client.listIncidents()
    const conns = await client.listConnections()
    expect(incidents).toHaveLength(1)
    expect(conns).toHaveLength(1)
    expect(calls[0].url.startsWith(`${api}/incidents`)).toBe(true)
    expect(calls[1].url.startsWith(`${api}/oncallconnections`)).toBe(true)
  })

  it('calls timeline and summary endpoints with GET', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { events: [], total: 0, open: 0, byPhase: {}, bySeverity: {} } }))
    const client = oncallAPI({ fetch, cluster: 'team1' })
    await client.timeline('uid-123', 25)
    await client.summary()
    expect(calls[0].init?.method).toBe('GET')
    expect(calls[0].url).toBe(`${api}/timeline?incident=uid-123&limit=25`)
    expect(calls[1].url).toBe(`${api}/summary`)
  })

  it('posts lifecycle verbs with {"input": ...} envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { incident: { metadata: { name: 'inc-1' } }, event: { id: 'e1' } } }))
    const client = oncallAPI({ fetch, cluster: 'team1' })
    await client.ackIncident('inc-1', 'looking')
    await client.escalateIncident('inc-1', 'sre-lead', 'need db help')
    await client.resolveIncident('inc-1', 'rolled back', 'root cause')
    await client.addNote('inc-1', 'restarted pods')
    expect(calls.map(c => c.url)).toEqual([
      `${api}/incidents/inc-1/ack`,
      `${api}/incidents/inc-1/escalate`,
      `${api}/incidents/inc-1/resolve`,
      `${api}/incidents/inc-1/add-note`,
    ])
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { note: 'looking' } })
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: { target: 'sre-lead', note: 'need db help' } })
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({ input: { note: 'rolled back', postmortemDraft: 'root cause' } })
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({ input: { message: 'restarted pods' } })
  })
})

describe('endpointResult', () => {
  it('surfaces add-on errors', async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'denied' } }, 403))).rejects.toThrow('denied')
  })
  it('surfaces Kubernetes Status errors', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'forbidden by rbac' }, 403))).rejects.toThrow('forbidden by rbac')
  })
})
