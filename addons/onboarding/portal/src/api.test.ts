import { describe, expect, it } from 'vitest'
import { endpointResult, onboardingAPI } from './api'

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

const apiPrefix = '/clusters/team1/apis/onboarding.samples.railgrid.ai/v1alpha1'

describe('onboardingAPI read endpoints', () => {
  it('calls overview, journey-detail, tasks, and export endpoints through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.endsWith('/export')) return new Response('journey_name\n', { status: 200, headers: { 'Content-Type': 'text/csv' } })
      return json({ result: { ok: true } })
    })
    const api = onboardingAPI({ fetch, cluster: 'team1' })
    await api.overview()
    await api.journeyDetail('maya-patel')
    await api.tasks({ overdue: true, phase: 'week_1', assignee: 'mgr@acme.dev' })
    const csv = await api.exportCSV()

    expect(csv).toBe('journey_name\n')
    expect(calls.map(c => c.url)).toEqual([
      `${apiPrefix}/overview`,
      `${apiPrefix}/journey-detail/maya-patel`,
      `${apiPrefix}/tasks?phase=week_1&assignee=mgr%40acme.dev&overdue=true`,
      `${apiPrefix}/export`,
    ])
  })
})

describe('onboardingAPI verb envelopes', () => {
  it('wraps every verb POST body in JSON.stringify({ input: ... })', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const api = onboardingAPI({ fetch, cluster: 'team1' })

    const startInput = { subjectName: 'Maya Patel', startDate: '2026-04-01' }
    await api.startJourney('eng-new-hire', startInput)

    const updateInput = { taskKey: 'laptop', status: 'skipped' as const, overrideReason: 'BYOD approved' }
    await api.updateTask('maya-patel', updateInput)

    const reassignInput = { taskKey: 'handbook', assigneeEmail: 'ops@acme.dev', dueDate: '2026-04-03' }
    await api.reassignTask('maya-patel', reassignInput)

    const stateInput = { state: 'completed' as const, overrideReason: 'Executive sign-off' }
    await api.setJourneyState('maya-patel', stateInput)

    expect(calls).toHaveLength(4)

    expect(calls[0].url).toBe(`${apiPrefix}/onboardingplans/eng-new-hire/start-journey`)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: startInput }))

    expect(calls[1].url).toBe(`${apiPrefix}/onboardingjourneys/maya-patel/update-task`)
    expect(calls[1].init?.method).toBe('POST')
    expect(calls[1].init?.body).toBe(JSON.stringify({ input: updateInput }))

    expect(calls[2].url).toBe(`${apiPrefix}/onboardingjourneys/maya-patel/reassign-task`)
    expect(calls[2].init?.method).toBe('POST')
    expect(calls[2].init?.body).toBe(JSON.stringify({ input: reassignInput }))

    expect(calls[3].url).toBe(`${apiPrefix}/onboardingjourneys/maya-patel/set-journey-state`)
    expect(calls[3].init?.method).toBe('POST')
    expect(calls[3].init?.body).toBe(JSON.stringify({ input: stateInput }))
  })
})

describe('endpointResult', () => {
  it('throws structured add-on errors', async () => {
    await expect(endpointResult(json({ error: { code: 'OverrideRequired', message: 'overrideReason is required' } }, 409))).rejects.toThrow(
      'overrideReason is required',
    )
  })
})
