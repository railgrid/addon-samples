import { describe, expect, it } from 'vitest'
import { endpointResult, experimentsAPI } from './api'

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
const apiBase = '/clusters/team1/apis/experiments.samples.railgrid.ai/v1alpha1'

describe('experimentsAPI read endpoints', () => {
  it('fetches workspace overview via GET', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { runningExperiments: 2, experiments: [] } }))
    const out = await experimentsAPI({ fetch, cluster: 'team1' }).overview()
    expect(out.runningExperiments).toBe(2)
    expect(calls[0].init?.method).toBe('GET')
    expect(calls[0].url).toBe(`${apiBase}/overview`)
  })

  it('fetches results, assign, integrations, and sample-size endpoints', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { experimentName: 'exp-1' } }))
    const client = experimentsAPI({ fetch, cluster: 'team1' })
    await client.results('exp-1')
    await client.assign('exp-1', 'user-42')
    await client.integrations()
    await client.sampleSize({ baselineRate: 0.12, mdePct: 10, confidenceLevel: 0.95, power: 0.8, variants: 2 })
    expect(calls.map(c => c.url)).toEqual([
      `${apiBase}/results?experiment=exp-1`,
      `${apiBase}/assign?experiment=exp-1&subjectId=user-42`,
      `${apiBase}/integrations`,
      `${apiBase}/sample-size?baselineRate=0.12&mdePct=10&confidenceLevel=0.95&power=0.8&variants=2`,
    ])
  })
})

describe('experimentsAPI verb POST envelopes', () => {
  it('wraps every verb POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { recorded: 1 } }))
    const client = experimentsAPI({ fetch, cluster: 'team1' })

    await client.start('checkout-v2')
    await client.pause('checkout-v2')
    await client.conclude('checkout-v2', { winningVariant: 'drawer', conclusionNotes: 'Significant lift' })
    await client.recordEvents('checkout-v2', { subjectId: 'u-1', eventType: 'conversion', segment: 'web', value: 1 })
    await client.syncWarehouseMetrics('checkout-v2', { dryRun: true })
    await client.publishReadout('checkout-v2', { title: 'Checkout Readout' })
    await client.createRolloutWorkItem('checkout-v2', { pipelineRef: 'railgrid-e7uwh0', action: 'rollout' })

    expect(calls).toHaveLength(7)
    expect(calls[0].url).toBe(`${apiBase}/experiments/checkout-v2/start`)
    expect(calls[1].url).toBe(`${apiBase}/experiments/checkout-v2/pause`)
    expect(calls[2].url).toBe(`${apiBase}/experiments/checkout-v2/conclude`)
    expect(calls[3].url).toBe(`${apiBase}/experiments/checkout-v2/record-event`)
    expect(calls[4].url).toBe(`${apiBase}/experiments/checkout-v2/sync-warehouse-metrics`)
    expect(calls[5].url).toBe(`${apiBase}/experiments/checkout-v2/publish-readout`)
    expect(calls[6].url).toBe(`${apiBase}/experiments/checkout-v2/create-rollout-workitem`)

    for (const c of calls) {
      expect(c.init?.method).toBe('POST')
      const parsed = JSON.parse(String(c.init?.body))
      expect(parsed).toHaveProperty('input')
    }
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: {} })
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: {} })
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({
      input: { winningVariant: 'drawer', conclusionNotes: 'Significant lift' },
    })
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({
      input: { subjectId: 'u-1', eventType: 'conversion', segment: 'web', value: 1 },
    })
    expect(JSON.parse(String(calls[4].init?.body))).toEqual({ input: { dryRun: true } })
    expect(JSON.parse(String(calls[5].init?.body))).toEqual({ input: { title: 'Checkout Readout' } })
    expect(JSON.parse(String(calls[6].init?.body))).toEqual({
      input: { pipelineRef: 'railgrid-e7uwh0', action: 'rollout' },
    })
  })
})

describe('endpointResult', () => {
  it('throws the add-on error message', async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'denied' } }, 403))).rejects.toThrow('denied')
  })
  it('throws kcp Status refusal', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'forbidden by rbac' }, 403))).rejects.toThrow('forbidden by rbac')
  })
})
