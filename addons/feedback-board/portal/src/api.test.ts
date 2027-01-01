import { describe, expect, it } from 'vitest'
import { endpointResult, feedbackAPI } from './api'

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
const api = '/clusters/team1/apis/feedback.samples.railgrid.ai/v1alpha1'

describe('feedbackAPI', () => {
  it('queries the leaderboard endpoint with filters', async () => {
    const { fetch, calls } = fakeFetch(() =>
      json({ result: { items: [], summary: { totalRequests: 0, totalVotes: 0, totalImpactCents: 0, shippedCount: 0 } } }),
    )
    await feedbackAPI({ fetch, cluster: 'team1' }).leaderboard({ board: 'core', status: 'planned', sort: 'impact', q: 'sso' })
    expect(calls[0].init?.method).toBe('GET')
    expect(calls[0].url).toBe(`${api}/leaderboard?board=core&status=planned&sort=impact&q=sso`)
  })

  it('queries roadmap, comments, and votes endpoints', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: {} }))
    const client = feedbackAPI({ fetch, cluster: 'team1' })
    await client.roadmap()
    await client.comments({ requestUID: 'u1', request: 'saml-sso' })
    await client.votes({ requestUID: 'u1', request: 'saml-sso' })
    expect(calls.map(c => c.url)).toEqual([
      `${api}/roadmap`,
      `${api}/comments?requestUID=u1&request=saml-sso`,
      `${api}/votes?requestUID=u1&request=saml-sso`,
    ])
  })

  it('wraps ALL verb POST calls in {"input": ...} envelopes for sdk/addon.Input', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = feedbackAPI({ fetch, cluster: 'team1' })

    await client.vote('saml-sso', { voterId: 'alice@acme.io', accountName: 'Acme', arrCents: 5000000 })
    await client.unvote('saml-sso', { voterId: 'alice@acme.io' })
    await client.comment('saml-sso', { author: 'PM', body: 'On the roadmap!', isOfficial: true })
    await client.transition('saml-sso', { status: 'planned', targetQuarter: 'Q1 2027' })

    expect(calls.map(c => c.url)).toEqual([
      `${api}/featurerequests/saml-sso/vote`,
      `${api}/featurerequests/saml-sso/unvote`,
      `${api}/featurerequests/saml-sso/comment`,
      `${api}/featurerequests/saml-sso/transition`,
    ])
    for (const c of calls) {
      expect(c.init?.method).toBe('POST')
    }
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({
      input: { voterId: 'alice@acme.io', accountName: 'Acme', arrCents: 5000000 },
    })
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({
      input: { voterId: 'alice@acme.io' },
    })
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({
      input: { author: 'PM', body: 'On the roadmap!', isOfficial: true },
    })
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({
      input: { status: 'planned', targetQuarter: 'Q1 2027' },
    })
  })
})

describe('endpointResult', () => {
  it('throws the add-on error message', async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'not allowed' } }, 403))).rejects.toThrow('not allowed')
  })
  it('throws Kubernetes Status refusals', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'leaderboard is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
