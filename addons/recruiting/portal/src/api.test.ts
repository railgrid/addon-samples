import { describe, expect, it } from 'vitest'
import { endpointResult, recruitingAPI } from './api'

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
const apiBase = '/clusters/team1/apis/recruiting.samples.railgrid.ai/v1alpha1'

describe('recruitingAPI', () => {
  it('calls read endpoints with GET', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.endsWith('/export?job=staff-eng&stage=onsite')) {
        return new Response('object_name,full_name\n', { status: 200, headers: { 'Content-Type': 'text/csv' } })
      }
      return json({ result: { ok: true } })
    })
    const client = recruitingAPI({ fetch, cluster: 'team1' })
    await client.overview()
    await client.pipeline('staff-eng')
    await client.candidateDetail('elena-rostova')
    await client.integrations()
    const csv = await client.exportCSV({ job: 'staff-eng', stage: 'onsite' })

    expect(csv).toContain('object_name,full_name')
    expect(calls.map(c => c.url)).toEqual([
      `${apiBase}/overview`,
      `${apiBase}/pipeline?job=staff-eng`,
      `${apiBase}/candidate-detail/elena-rostova`,
      `${apiBase}/integrations`,
      `${apiBase}/export?job=staff-eng&stage=onsite`,
    ])
    for (const c of calls) expect(c.init?.method).toBe('GET')
  })

  it('sends JSON.stringify({ input: ... }) envelopes for EVERY verb POST', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = recruitingAPI({ fetch, cluster: 'team1' })

    const advInput = { stage: 'offer' as const, overrideReason: 'approved' }
    await client.advanceStage('elena-rostova', advInput)

    const scInput = {
      stage: 'onsite' as const,
      interviewerName: 'Maya Lin',
      interviewerEmail: 'maya@company.io',
      recommendation: 'strong_yes' as const,
      overallScore: 4,
      criteriaScores: { 'System Design': 4 },
      summary: 'Strong hire',
    }
    await client.submitScorecard('elena-rostova', scInput)

    const jobInput = { state: 'paused' as const, notes: 'Headcount freeze' }
    await client.updateJobState('staff-eng', jobInput)

    const pkInput = { libraryName: 'default', title: 'Offer Brief' }
    await client.publishPacket('elena-rostova', pkInput)

    expect(calls).toHaveLength(4)
    expect(calls[0].url).toBe(`${apiBase}/candidates/elena-rostova/advance-stage`)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: advInput }))

    expect(calls[1].url).toBe(`${apiBase}/candidates/elena-rostova/submit-scorecard`)
    expect(calls[1].init?.method).toBe('POST')
    expect(calls[1].init?.body).toBe(JSON.stringify({ input: scInput }))

    expect(calls[2].url).toBe(`${apiBase}/jobopenings/staff-eng/update-job-state`)
    expect(calls[2].init?.method).toBe('POST')
    expect(calls[2].init?.body).toBe(JSON.stringify({ input: jobInput }))

    expect(calls[3].url).toBe(`${apiBase}/candidates/elena-rostova/publish-packet`)
    expect(calls[3].init?.method).toBe('POST')
    expect(calls[3].init?.body).toBe(JSON.stringify({ input: pkInput }))
  })
})

describe('endpointResult', () => {
  it('throws the add-on error envelope', async () => {
    await expect(endpointResult(json({ error: { code: 'DuplicateReviewer', message: 'duplicate scorecard' } }, 409))).rejects.toThrow('duplicate scorecard')
  })

  it('throws kcp Status refusal', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'forbidden resource' }, 403))).rejects.toThrow('forbidden resource')
  })
})
