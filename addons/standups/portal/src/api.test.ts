import { describe, expect, it } from 'vitest'
import { endpointResult, standupsAPI } from './api'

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
const apiBase = '/clusters/ws1/apis/standups.samples.railgrid.ai/v1alpha1'

describe('standupsAPI', () => {
  it('lists StandupTeams and CheckinPrompts through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'StandupTeamList', metadata: {}, items: [{ metadata: { name: 'core' } }] }))
    const api = standupsAPI({ fetch, cluster: 'ws1' })
    const teams = await api.listTeams()
    expect(teams.map(t => t.metadata.name)).toEqual(['core'])
    expect(calls[0].url.startsWith(`${apiBase}/standupteams`)).toBe(true)
  })

  it('calls GET read endpoints with query params', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const api = standupsAPI({ fetch, cluster: 'ws1' })
    await api.overview('2026-12-29')
    await api.teamDetail('core-platform', { date: '2026-12-29', days: 14 })
    await api.blockers({ status: 'escalated', team: 'core-platform' })
    await api.digest({ from: '2026-12-23', to: '2026-12-29', team: 'core-platform' })
    expect(calls.map(c => c.url)).toEqual([
      `${apiBase}/overview?date=2026-12-29`,
      `${apiBase}/team-detail/core-platform?date=2026-12-29&days=14`,
      `${apiBase}/blockers?status=escalated&team=core-platform`,
      `${apiBase}/digest?from=2026-12-23&to=2026-12-29&team=core-platform`,
    ])
    for (const c of calls) expect(c.init?.method).toBe('GET')
  })

  it('wraps every verb POST payload in { input: ... } envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { entry: { id: 'e1' } } }))
    const api = standupsAPI({ fetch, cluster: 'ws1' })

    const checkinPayload = {
      promptName: 'core-daily',
      entryDate: '2026-12-29',
      authorName: 'Maya Chen',
      authorEmail: 'maya@acme.dev',
      yesterday: 'Shipped PR',
      today: 'Verify RLS',
      blockerText: 'Need cert',
      mood: 4,
    }
    await api.submitCheckin('core-platform', checkinPayload)

    const escalatePayload = { entryId: 'e1', owner: 'lead@acme.dev' }
    await api.escalateBlocker('core-platform', escalatePayload)

    const resolvePayload = { entryId: 'e1', resolution: 'Cert renewed' }
    await api.resolveBlocker('core-platform', resolvePayload)

    expect(calls).toHaveLength(3)
    expect(calls[0].url).toBe(`${apiBase}/standupteams/core-platform/submit-checkin`)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: checkinPayload }))

    expect(calls[1].url).toBe(`${apiBase}/standupteams/core-platform/escalate-blocker`)
    expect(calls[1].init?.method).toBe('POST')
    expect(calls[1].init?.body).toBe(JSON.stringify({ input: escalatePayload }))

    expect(calls[2].url).toBe(`${apiBase}/standupteams/core-platform/resolve-blocker`)
    expect(calls[2].init?.method).toBe('POST')
    expect(calls[2].init?.body).toBe(JSON.stringify({ input: resolvePayload }))
  })

  it('exports RFC-4180 CSV from /export endpoint', async () => {
    const { fetch, calls } = fakeFetch(() => new Response('id,author_name\ne1,Maya\n', { status: 200, headers: { 'Content-Type': 'text/csv' } }))
    const csv = await standupsAPI({ fetch, cluster: 'ws1' }).exportCSV({ from: '2026-12-23', to: '2026-12-29' })
    expect(csv).toContain('e1,Maya')
    expect(calls[0].url).toBe(`${apiBase}/export?from=2026-12-23&to=2026-12-29`)
    expect(calls[0].init?.method).toBe('GET')
  })
})

describe('endpointResult', () => {
  it('throws the add-on error envelope', async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'you may not list standupteams' } }, 403)))
      .rejects.toThrow('you may not list standupteams')
  })
  it('throws kcp Status refusals', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'standupteams is forbidden' }, 403)))
      .rejects.toThrow('forbidden')
  })
})
