import { describe, expect, it } from 'vitest'
import { errorTriageAPI, verbResult } from './api'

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

const issuesBase = '/clusters/team1/apis/errors.samples.railgrid.ai/v1alpha1/errorissues'
const sourcesBase = '/clusters/team1/apis/errors.samples.railgrid.ai/v1alpha1/errorsources'

describe('errorTriageAPI', () => {
  it('lists ErrorIssues and ErrorSources through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.startsWith(sourcesBase)) {
        return json({ kind: 'ErrorSourceList', metadata: {}, items: [{ metadata: { name: 'demo-mock' } }] })
      }
      return json({ kind: 'ErrorIssueList', metadata: {}, items: [{ metadata: { name: 'iss-1' } }] })
    })
    const api = errorTriageAPI({ fetch, cluster: 'team1' })
    expect((await api.listIssues()).map(i => i.metadata.name)).toEqual(['iss-1'])
    expect((await api.listSources()).map(s => s.metadata.name)).toEqual(['demo-mock'])
    expect(calls[0].url).toMatch(new RegExp(`^${issuesBase.replace(/\./g, '\\.')}(\\?|$)`))
    expect(calls[1].url).toMatch(new RegExp(`^${sourcesBase.replace(/\./g, '\\.')}(\\?|$)`))
  })

  it('calls assign, resolve, ignore, reopen, and triage-log verbs', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { status: { phase: 'Triaged' }, entry: { id: 'e1' } } }))
    const api = errorTriageAPI({ fetch, cluster: 'team1' })

    await api.assign('iss-1', { assignee: 'alice', note: 'Checking' })
    expect(calls[0].url).toBe(`${issuesBase}/iss-1/assign`)
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { assignee: 'alice', note: 'Checking' } })

    await api.resolve('iss-1', { note: 'Fixed', linkedPR: 'https://github.com/acme/app/pull/7' })
    expect(calls[1].url).toBe(`${issuesBase}/iss-1/resolve`)
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({
      input: { note: 'Fixed', linkedPR: 'https://github.com/acme/app/pull/7' },
    })

    await api.ignore('iss-1', { note: 'Known noise' })
    expect(calls[2].url).toBe(`${issuesBase}/iss-1/ignore`)
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({ input: { note: 'Known noise' } })

    await api.reopen('iss-1', { note: 'Regressed' })
    expect(calls[3].url).toBe(`${issuesBase}/iss-1/reopen`)
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({ input: { note: 'Regressed' } })

    await api.triageLog('iss-1', 25)
    expect(calls[4].url).toBe(`${issuesBase}/iss-1/triage-log?limit=25`)
    expect(calls[4].init?.method).toBe('GET')
  })

  it('seeds a demo mock ErrorSource and 5 ErrorIssues idempotently', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'Created', metadata: { name: 'ok' } }, 201))
    const res = await errorTriageAPI({ fetch, cluster: 'team1' }).seedDemoMockSource('demo-mock')
    expect(res).toEqual({ sourceName: 'demo-mock', seededCount: 5 })
    expect(calls[0].url).toBe(sourcesBase)
    expect(calls).toHaveLength(6)
  })
})

describe('verbResult', () => {
  it('throws the add-on error message', async () => {
    await expect(verbResult(json({ error: { code: 'BadInput', message: 'note is required' } }, 400))).rejects.toThrow('note is required')
  })
  it('throws kcp Status refusal message', async () => {
    await expect(verbResult(json({ kind: 'Status', message: 'forbidden: errorissues/resolve' }, 403))).rejects.toThrow('forbidden')
  })
})
