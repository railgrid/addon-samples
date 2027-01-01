import { describe, expect, it } from 'vitest'
import { endpointResult, vendorsAPI } from './api'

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
const api = '/clusters/ws1/apis/vendors.samples.railgrid.ai/v1alpha1'

describe('vendorsAPI endpoints', () => {
  it('calls overview, vendor-detail, review-detail, and export through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.endsWith('/export')) {
        return new Response('name,display_name\nacme,Acme\n', { status: 200, headers: { 'Content-Type': 'text/csv' } })
      }
      return json({ result: { ok: true } })
    })
    const client = vendorsAPI({ fetch, cluster: 'ws1' })
    await client.overview()
    await client.vendorDetail('acme')
    await client.reviewDetail('acme-annual-abc')
    const csv = await client.exportCsv()

    expect(csv).toContain('acme,Acme')
    expect(calls.map(c => c.url)).toEqual([
      `${api}/overview`,
      `${api}/vendor-detail/acme`,
      `${api}/review-detail/acme-annual-abc`,
      `${api}/export`,
    ])
    for (const c of calls) expect(c.init?.method).toBe('GET')
  })
})

describe('vendorsAPI verb envelopes', () => {
  it('sends JSON.stringify({ input: ... }) on EVERY mutating verb POST', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = vendorsAPI({ fetch, cluster: 'ws1' })

    const startIn = { title: 'Annual review', reviewType: 'annual' as const, reviewerEmail: 'sec@example.com', targetDate: '2027-01-31' }
    await client.startReview('acme', startIn)

    const recordIn = { controlCode: 'ENC-01', result: 'fail' as const, severity: 'critical' as const, findingNote: 'Missing KMS rotation', remediationDue: '2027-01-15', remediationStatus: 'open' as const }
    await client.recordAssessment('acme-annual-abc', recordIn)

    const completeIn = { status: 'conditional' as const, summary: 'Proceed with conditions', conditionsNote: 'Fix ENC-01 in 30d' }
    await client.completeReview('acme-annual-abc', completeIn)

    const remIn = { controlCode: 'ENC-01', remediationStatus: 'mitigated' as const, findingNote: 'Rotated keys' }
    await client.updateRemediation('acme-annual-abc', remIn)

    expect(calls).toHaveLength(4)
    expect(calls[0].url).toBe(`${api}/vendors/acme/start-review`)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: startIn }))

    expect(calls[1].url).toBe(`${api}/securityreviews/acme-annual-abc/record-assessment`)
    expect(calls[1].init?.method).toBe('POST')
    expect(calls[1].init?.body).toBe(JSON.stringify({ input: recordIn }))

    expect(calls[2].url).toBe(`${api}/securityreviews/acme-annual-abc/complete-review`)
    expect(calls[2].init?.method).toBe('POST')
    expect(calls[2].init?.body).toBe(JSON.stringify({ input: completeIn }))

    expect(calls[3].url).toBe(`${api}/securityreviews/acme-annual-abc/update-remediation`)
    expect(calls[3].init?.method).toBe('POST')
    expect(calls[3].init?.body).toBe(JSON.stringify({ input: remIn }))
  })
})

describe('endpointResult', () => {
  it('throws the add-on error message', async () => {
    await expect(endpointResult(json({ error: { code: 'CriticalFindingsOpen', message: 'cannot approve review with 1 open critical finding(s)' } }, 409))).rejects.toThrow(
      'cannot approve review with 1 open critical finding(s)',
    )
  })
  it('throws kcp Status refusal', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'vendors is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
