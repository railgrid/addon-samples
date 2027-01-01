import { describe, expect, it } from 'vitest'
import { EndpointError, endpointResult, goLinksAPI } from './api'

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

const apiBase = '/clusters/team1/apis/golinks.samples.railgrid.ai/v1alpha1'

describe('goLinksAPI', () => {
  it('lists shortlinks and linkcollections via ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/linkcollections')) {
        return json({ kind: 'LinkCollectionList', metadata: {}, items: [{ metadata: { name: 'eng' } }] })
      }
      return json({ kind: 'ShortLinkList', metadata: {}, items: [{ metadata: { name: 'handbook' } }] })
    })
    const client = goLinksAPI({ fetch, cluster: 'team1' })
    expect((await client.listLinks()).map(l => l.metadata.name)).toEqual(['handbook'])
    expect((await client.listCollections()).map(c => c.metadata.name)).toEqual(['eng'])
    expect(calls[0].url.startsWith(`${apiBase}/shortlinks`)).toBe(true)
    expect(calls[1].url.startsWith(`${apiBase}/linkcollections`)).toBe(true)
  })

  it('calls GET read endpoints for overview, resolve, and analytics', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = goLinksAPI({ fetch, cluster: 'team1' })
    await client.overview()
    await client.resolve('handbook')
    await client.analytics({ link: 'handbook', days: 30 })
    expect(calls.map(c => [c.init?.method, c.url])).toEqual([
      ['GET', `${apiBase}/overview`],
      ['GET', `${apiBase}/resolve?slug=handbook`],
      ['GET', `${apiBase}/analytics?link=handbook&days=30`],
    ])
  })

  it('wraps every verb POST body in the {"input": ...} envelope', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = goLinksAPI({ fetch, cluster: 'team1' })

    await client.recordClick('handbook', {
      actor: 'alice@example.com',
      referrer: 'slack.com',
      source: 'console',
      userAgentGroup: 'desktop',
    })
    await client.setArchived('handbook', true)
    await client.setPinned('handbook', false)

    expect(calls).toHaveLength(3)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].url).toBe(`${apiBase}/shortlinks/handbook/record-click`)
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({
      input: {
        actor: 'alice@example.com',
        referrer: 'slack.com',
        source: 'console',
        userAgentGroup: 'desktop',
      },
    })

    expect(calls[1].init?.method).toBe('POST')
    expect(calls[1].url).toBe(`${apiBase}/shortlinks/handbook/archive`)
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({
      input: { archived: true },
    })

    expect(calls[2].init?.method).toBe('POST')
    expect(calls[2].url).toBe(`${apiBase}/shortlinks/handbook/pin`)
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({
      input: { pinned: false },
    })
  })
})

describe('endpointResult', () => {
  it('throws EndpointError with status and code on add-on error envelope', async () => {
    await expect(
      endpointResult(json({ error: { code: 'LinkArchived', message: 'go/old is archived' } }, 410)),
    ).rejects.toSatisfy((err: unknown) => err instanceof EndpointError && err.status === 410 && err.code === 'LinkArchived')
  })

  it('throws kcp Status refusal messages', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'shortlinks is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
