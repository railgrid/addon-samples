import { describe, expect, it } from 'vitest'
import { envelopeResult, formsAPI } from './api'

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

const baseAPI = '/clusters/ws-demo/apis/forms.samples.railgrid.ai/v1alpha1'

describe('formsAPI', () => {
  it('wraps ALL verb POST calls in {"input": ...} envelopes', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const api = formsAPI({ fetch, cluster: 'ws-demo' })

    const submitPayload = { answers: { email: 'maya@acme.io', score: 5 }, source: 'console', durationSeconds: 22 }
    await api.submit('nps-pulse', submitPayload)
    await api.publish('nps-pulse')
    await api.close('nps-pulse')
    await api.deleteSubmission('nps-pulse', 'sub-123')

    expect(calls).toHaveLength(4)
    expect(calls[0].url).toBe(`${baseAPI}/forms/nps-pulse/submit`)
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: submitPayload })

    expect(calls[1].url).toBe(`${baseAPI}/forms/nps-pulse/publish`)
    expect(calls[1].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: {} })

    expect(calls[2].url).toBe(`${baseAPI}/forms/nps-pulse/close`)
    expect(calls[2].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({ input: {} })

    expect(calls[3].url).toBe(`${baseAPI}/forms/nps-pulse/delete-submission`)
    expect(calls[3].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({ input: { id: 'sub-123' } })
  })

  it('calls backend GET endpoints with expected query parameters', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const api = formsAPI({ fetch, cluster: 'ws-demo' })

    await api.overview()
    await api.submissions({ form: 'nps-pulse', limit: 50 })
    await api.analytics({ form: 'nps-pulse' })
    await api.exportCSV({ formUID: 'uid-99' })

    expect(calls.map(c => c.url)).toEqual([
      `${baseAPI}/overview`,
      `${baseAPI}/submissions?form=nps-pulse&limit=50`,
      `${baseAPI}/analytics?form=nps-pulse`,
      `${baseAPI}/export?formUID=uid-99`,
    ])
    for (const c of calls) {
      expect(c.init?.method).toBe('GET')
    }
  })

  it('lists forms via kube client through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() =>
      json({ kind: 'FormList', metadata: {}, items: [{ metadata: { name: 'onboarding' } }] }),
    )
    const items = await formsAPI({ fetch, cluster: 'ws-demo' }).list()
    expect(items.map(f => f.metadata.name)).toEqual(['onboarding'])
    expect(calls[0].url.startsWith(`${baseAPI}/forms`)).toBe(true)
  })
})

describe('envelopeResult', () => {
  it('throws add-on errors and kcp Status refusals', async () => {
    await expect(
      envelopeResult(json({ error: { code: 'ValidationFailed', message: 'email is required' } }, 400)),
    ).rejects.toThrow('email is required')

    await expect(
      envelopeResult(json({ kind: 'Status', message: 'forms is forbidden' }, 403)),
    ).rejects.toThrow('forbidden')
  })
})
