import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  correlateRequestContext,
  probeCompanionDirectory,
  publishWorksuiteDocWithSession,
  resetCompanionCache,
} from './railgridIntegrations'
import type { ApprovalRequest } from '../addon'

describe('railgridIntegrations', () => {
  beforeEach(() => resetCompanionCache())

  it('probes companion addons gracefully on 404/403 and parses live items', async () => {
    const fetchMock = vi.fn(async (url: string) => {
      if (url.includes('expensereports')) {
        return new Response(
          JSON.stringify({
            items: [{ metadata: { name: 'exp-q4' }, spec: { title: 'Datadog Q4', employeeEmail: 'dev@acme.io', state: 'submitted' }, status: { totalCents: 480000 } }],
          }),
          { status: 200 },
        )
      }
      if (url.includes('agreements')) {
        return new Response('forbidden', { status: 403 })
      }
      return new Response('not found', { status: 404 })
    })

    const dir = await probeCompanionDirectory({ fetch: fetchMock as unknown as typeof fetch, cluster: 'ws-1' })
    expect(dir.expenses.available).toBe(true)
    expect(dir.expenses.items[0].name).toBe('exp-q4')
    expect(dir.contracts.available).toBe(false)
    expect(dir.contracts.reason).toContain('denied')
    expect(dir.vendors.available).toBe(false)
    expect(dir.vendors.reason).toContain('not installed')

    const req: ApprovalRequest = {
      metadata: { name: 'datadog-renewal' },
      spec: {
        title: 'Datadog Enterprise Renewal',
        category: 'purchase',
        policyRef: 'saas-procurement',
        requester: 'dev@acme.io',
      },
    }
    const corr = correlateRequestContext(req, dir)
    expect(corr.expenses).toHaveLength(1)
    expect(corr.contracts).toHaveLength(0)
  })

  it('returns clear error on 403 and success document on 200 for Worksuite session publish', async () => {
    const deniedFetch = vi.fn(async () => new Response(JSON.stringify({ error: { message: 'session lacks create-document' } }), { status: 403 }))
    const denied = await publishWorksuiteDocWithSession(
      { fetch: deniedFetch as unknown as typeof fetch, cluster: 'ws-1' },
      { library: 'default', name: 'approval-audit-1', title: 'Audit', markdown: '# Hi' },
    )
    expect(denied.ok).toBe(false)
    expect(denied.status).toBe(403)
    expect(denied.error).toContain('create-document')

    const okFetch = vi.fn(async () => new Response(JSON.stringify({ result: { document: { name: 'approval-audit-1' } } }), { status: 200 }))
    const ok = await publishWorksuiteDocWithSession(
      { fetch: okFetch as unknown as typeof fetch, cluster: 'ws-1' },
      { library: 'default', name: 'approval-audit-1', title: 'Audit', markdown: '# Hi' },
    )
    expect(ok.ok).toBe(true)
    expect(ok.document).toBe('approval-audit-1')
  })
})
