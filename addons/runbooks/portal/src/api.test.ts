import { describe, expect, it } from 'vitest'
import { endpointResult, runbooksAPI } from './api'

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

const apiPrefix = '/clusters/team1/apis/runbooks.samples.railgrid.ai/v1alpha1'

describe('runbooksAPI', () => {
  it('lists runbooks through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'RunbookList', metadata: {}, items: [{ metadata: { name: 'pg-failover' } }] }))
    const items = await runbooksAPI({ fetch, cluster: 'team1' }).listRunbooks()
    expect(items.map(r => r.metadata.name)).toEqual(['pg-failover'])
    expect(calls[0].url.startsWith(`${apiPrefix}/runbooks`)).toBe(true)
  })

  it('calls overview, execution-detail, history, and export endpoints', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/export')) return new Response('Execution,State\r\nrun-1,completed\r\n', { status: 200 })
      return json({ result: { ok: true } })
    })
    const client = runbooksAPI({ fetch, cluster: 'team1' })
    await client.overview()
    await client.executionDetail('pg-failover-a1b2')
    await client.history({ state: 'failed', environment: 'prod', q: 'INC-42' })
    const csv = await client.exportCSV({ kind: 'execution', name: 'pg-failover-a1b2' })

    expect(csv).toContain('run-1,completed')
    expect(calls[0].url).toBe(`${apiPrefix}/overview`)
    expect(calls[0].init?.method).toBe('GET')
    expect(calls[1].url).toBe(`${apiPrefix}/execution-detail/pg-failover-a1b2`)
    expect(calls[2].url).toBe(`${apiPrefix}/history?state=failed&environment=prod&q=INC-42`)
    expect(calls[3].url).toBe(`${apiPrefix}/export?kind=execution&name=pg-failover-a1b2`)
  })

  it('wraps every mutating verb POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { ok: true } }))
    const client = runbooksAPI({ fetch, cluster: 'team1' })

    const startInput = { title: 'DB Failover Drill', incidentRef: 'INC-2026-104', environment: 'staging' as const, triggeredBy: 'alice' }
    await client.startExecution('pg-failover', startInput)

    const cloneInput = { newName: 'pg-failover-v2', title: 'PG Failover v2', owner: 'dba' }
    await client.cloneRunbook('pg-failover', cloneInput)

    const stepInput = { stepId: 'approve-promotion', status: 'skipped' as const, operator: 'alice', outputNote: 'Skipped', overrideReason: 'Lead approved' }
    await client.updateStep('pg-failover-a1b2', stepInput)

    const completeInput = { state: 'aborted' as const, summary: 'Rolled back', abortReason: 'Primary recovered' }
    await client.completeExecution('pg-failover-a1b2', completeInput)

    const auditInput = { library: 'default', rootCause: 'EBS latency', includeCommands: true }
    await client.publishAuditDoc('pg-failover-a1b2', auditInput)

    const autoInput = { stepId: 'approve-promotion', pipelineRef: 'sre-auto' }
    await client.automateStepWorkItem('pg-failover', autoInput)

    await client.integrations()

    expect(calls).toHaveLength(7)

    expect(calls[0].url).toBe(`${apiPrefix}/runbooks/pg-failover/start-execution`)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: startInput }))

    expect(calls[1].url).toBe(`${apiPrefix}/runbooks/pg-failover/clone-runbook`)
    expect(calls[1].init?.method).toBe('POST')
    expect(calls[1].init?.body).toBe(JSON.stringify({ input: cloneInput }))

    expect(calls[2].url).toBe(`${apiPrefix}/runbookexecutions/pg-failover-a1b2/update-step`)
    expect(calls[2].init?.method).toBe('POST')
    expect(calls[2].init?.body).toBe(JSON.stringify({ input: stepInput }))

    expect(calls[3].url).toBe(`${apiPrefix}/runbookexecutions/pg-failover-a1b2/complete-execution`)
    expect(calls[3].init?.method).toBe('POST')
    expect(calls[3].init?.body).toBe(JSON.stringify({ input: completeInput }))

    expect(calls[4].url).toBe(`${apiPrefix}/runbookexecutions/pg-failover-a1b2/publish-audit-doc`)
    expect(calls[4].init?.method).toBe('POST')
    expect(calls[4].init?.body).toBe(JSON.stringify({ input: auditInput }))

    expect(calls[5].url).toBe(`${apiPrefix}/runbooks/pg-failover/automate-step-workitem`)
    expect(calls[5].init?.method).toBe('POST')
    expect(calls[5].init?.body).toBe(JSON.stringify({ input: autoInput }))

    expect(calls[6].url).toBe(`${apiPrefix}/integrations`)
    expect(calls[6].init?.method).toBe('GET')
  })
})

describe('endpointResult', () => {
  it('throws the add-on error envelope message', async () => {
    await expect(
      endpointResult(json({ error: { code: 'ApprovalRequired', message: 'overrideReason required' } }, 409)),
    ).rejects.toThrow('overrideReason required')
  })

  it('throws kcp Status refusal message', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'runbooks is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
