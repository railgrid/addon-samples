import { describe, expect, it } from 'vitest'
import { envelopeResult, wikiAPI } from './api'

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
const apiBase = '/clusters/team1/apis/wiki.samples.railgrid.ai/v1alpha1'

describe('wikiAPI', () => {
  it('lists spaces and pages through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/spaces')) return json({ kind: 'SpaceList', metadata: {}, items: [{ metadata: { name: 'eng' } }] })
      return json({ kind: 'DocPageList', metadata: {}, items: [{ metadata: { name: 'intro' } }] })
    })
    const client = wikiAPI({ fetch, cluster: 'team1' })
    const spaces = await client.listSpaces()
    const pages = await client.listPages()
    expect(spaces.map(s => s.metadata.name)).toEqual(['eng'])
    expect(pages.map(p => p.metadata.name)).toEqual(['intro'])
    expect(calls[0].url.startsWith(`${apiBase}/spaces`)).toBe(true)
    expect(calls[1].url.startsWith(`${apiBase}/docpages`)).toBe(true)
  })

  it('calls GET read endpoints (/overview, /search, /revisions)', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = wikiAPI({ fetch, cluster: 'team1' })
    await client.overview()
    await client.search({ q: 'postgres replication', space: 'eng', limit: 15 })
    await client.revisions('intro', { versionA: 1, versionB: 2 })
    expect(calls.map(c => c.init?.method)).toEqual(['GET', 'GET', 'GET'])
    expect(calls[0].url).toBe(`${apiBase}/overview`)
    expect(calls[1].url).toBe(`${apiBase}/search?q=postgres+replication&space=eng&limit=15`)
    expect(calls[2].url).toBe(`${apiBase}/revisions?page=intro&versionA=1&versionB=2`)
  })

  it('wraps every mutating verb POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { page: { metadata: { name: 'intro' } } } }))
    const client = wikiAPI({ fetch, cluster: 'team1' })

    await client.saveRevision('intro', { title: 'Intro v2', bodyMarkdown: '# Hi', changeNote: 'polish' })
    await client.publishPage('intro', { changeNote: 'launch' })
    await client.revertRevision('intro', 1)
    await client.archivePage('intro', true)
    await client.recordView('intro', 'search')

    expect(calls.map(c => c.url)).toEqual([
      `${apiBase}/docpages/intro/save-revision`,
      `${apiBase}/docpages/intro/publish`,
      `${apiBase}/docpages/intro/revert-revision`,
      `${apiBase}/docpages/intro/archive`,
      `${apiBase}/docpages/intro/record-view`,
    ])

    for (const call of calls) {
      expect(call.init?.method).toBe('POST')
      const body = JSON.parse(String(call.init?.body))
      expect(body).toHaveProperty('input')
      expect(typeof body.input).toBe('object')
    }

    expect(JSON.parse(String(calls[0].init?.body))).toEqual({
      input: { title: 'Intro v2', bodyMarkdown: '# Hi', changeNote: 'polish' },
    })
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: { changeNote: 'launch' } })
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({ input: { version: 1 } })
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({ input: { archived: true } })
    expect(JSON.parse(String(calls[4].init?.body))).toEqual({ input: { source: 'search' } })
  })
})

describe('envelopeResult', () => {
  it('throws add-on error envelope messages', async () => {
    await expect(
      envelopeResult(json({ error: { code: 'Forbidden', message: 'not allowed to update docpages' } }, 403)),
    ).rejects.toThrow('not allowed to update docpages')
  })

  it('throws kcp Status messages', async () => {
    await expect(envelopeResult(json({ kind: 'Status', message: 'docpages is forbidden' }, 403))).rejects.toThrow(
      'forbidden',
    )
  })
})
