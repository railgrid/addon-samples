import { describe, expect, it } from 'vitest'
import { endpointResult, surveysAPI } from './api'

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

const apiBase = '/clusters/team1/apis/surveys.samples.railgrid.ai/v1alpha1'

describe('surveysAPI', () => {
  it('lists surveys and campaigns through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/campaigns')) return json({ kind: 'CampaignList', metadata: {}, items: [{ metadata: { name: 'c1' } }] })
      return json({ kind: 'SurveyList', metadata: {}, items: [{ metadata: { name: 's1' } }] })
    })
    const client = surveysAPI({ fetch, cluster: 'team1' })
    const s = await client.listSurveys()
    const c = await client.listCampaigns()
    expect(s.map(i => i.metadata.name)).toEqual(['s1'])
    expect(c.map(i => i.metadata.name)).toEqual(['c1'])
    expect(calls[0].url.startsWith(`${apiBase}/surveys`)).toBe(true)
    expect(calls[1].url.startsWith(`${apiBase}/campaigns`)).toBe(true)
  })

  it('calls GET endpoints for overview, nps, responses, and CSV export', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('format=csv')) return new Response('id,score\nr1,10\n', { status: 200, headers: { 'Content-Type': 'text/csv' } })
      return json({ result: { ok: true } })
    })
    const client = surveysAPI({ fetch, cluster: 'team1' })
    await client.overview()
    await client.nps('q4-nps')
    await client.responses({ survey: 'q4-nps', segment: 'enterprise', tag: 'speed', q: 'fast', limit: 50 })
    const csv = await client.exportCSV({ survey: 'q4-nps' })

    expect(csv).toContain('id,score')
    expect(calls[0].url).toBe(`${apiBase}/overview`)
    expect(calls[1].url).toBe(`${apiBase}/nps?survey=q4-nps`)
    expect(calls[2].url).toBe(`${apiBase}/responses?survey=q4-nps&segment=enterprise&tag=speed&q=fast&limit=50`)
    expect(calls[3].url).toBe(`${apiBase}/responses?survey=q4-nps&format=csv`)
    for (const c of calls) expect(c.init?.method).toBe('GET')
  })

  it('wraps every verb POST payload in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = surveysAPI({ fetch, cluster: 'team1' })

    await client.launchSurvey('q4-nps')
    await client.closeSurvey('q4-nps')
    await client.recordResponse('q4-nps', {
      score: 9,
      segment: 'enterprise',
      comment: 'Super fast!',
      tags: ['speed'],
      source: 'console',
    })
    await client.tagResponse('q4-nps', 'resp-1', ['speed', 'champion'])

    expect(calls.map(c => c.url)).toEqual([
      `${apiBase}/surveys/q4-nps/launch`,
      `${apiBase}/surveys/q4-nps/close`,
      `${apiBase}/surveys/q4-nps/record-response`,
      `${apiBase}/surveys/q4-nps/tag-response`,
    ])

    for (const c of calls) {
      expect(c.init?.method).toBe('POST')
      const body = JSON.parse(String(c.init?.body))
      expect(body).toHaveProperty('input')
      expect(typeof body.input).toBe('object')
    }

    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: {} })
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: {} })
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({
      input: { score: 9, segment: 'enterprise', comment: 'Super fast!', tags: ['speed'], source: 'console' },
    })
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({
      input: { id: 'resp-1', tags: ['speed', 'champion'] },
    })
  })
})

describe('endpointResult', () => {
  it('throws the add-on error payload', async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'you may not list surveys' } }, 403))).rejects.toThrow(
      'you may not list surveys',
    )
  })
  it('throws kcp Status refusal messages', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'surveys is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
