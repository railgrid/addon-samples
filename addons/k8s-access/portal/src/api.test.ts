import { describe, expect, it } from 'vitest'
import { k8sAccessAPI, verbResult } from './api'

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

describe('k8sAccessAPI', () => {
  it('lists policies and grants through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/accesspolicies')) {
        return json({ kind: 'AccessPolicyList', metadata: {}, items: [{ metadata: { name: 'p1' } }] })
      }
      return json({ kind: 'AccessGrantList', metadata: {}, items: [{ metadata: { name: 'g1' } }] })
    })
    const api = k8sAccessAPI({ fetch, cluster: 'team1' })
    expect((await api.listPolicies()).map(p => p.metadata.name)).toEqual(['p1'])
    expect((await api.listGrants()).map(g => g.metadata.name)).toEqual(['g1'])
    expect(calls[0].url).toMatch(/^\/clusters\/team1\/apis\/access\.samples\.railgrid\.ai\/v1alpha1\/accesspolicies(\?|$)/)
    expect(calls[1].url).toMatch(/^\/clusters\/team1\/apis\/access\.samples\.railgrid\.ai\/v1alpha1\/accessgrants(\?|$)/)
  })

  it('calls approve, deny, and revoke verbs on accessgrants', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { name: 'g1', phase: 'Active' } }))
    const api = k8sAccessAPI({ fetch, cluster: 'team1' })
    await api.approveGrant('g1', 'Approved')
    await api.denyGrant('g1', 'Not needed')
    await api.revokeGrant('g1', 'Done')

    expect(calls[0].url).toBe('/clusters/team1/apis/access.samples.railgrid.ai/v1alpha1/accessgrants/g1/approve')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { note: 'Approved' } })
    expect(calls[1].url).toBe('/clusters/team1/apis/access.samples.railgrid.ai/v1alpha1/accessgrants/g1/deny')
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: { note: 'Not needed' } })
    expect(calls[2].url).toBe('/clusters/team1/apis/access.samples.railgrid.ai/v1alpha1/accessgrants/g1/revoke')
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({ input: { note: 'Done' } })
  })

  it('gracefully returns empty list when edges are unavailable', async () => {
    const { fetch } = fakeFetch(() => json({ kind: 'Status', message: 'not found' }, 404))
    const api = k8sAccessAPI({ fetch, cluster: 'team1' })
    expect(await api.listEdgeClusters()).toEqual([])
  })
})

describe('verbResult', () => {
  it('throws add-on error payload', async () => {
    await expect(verbResult(json({ error: { code: 'Conflict', message: 'already decided' } }, 409))).rejects.toThrow(
      'already decided',
    )
  })
  it('throws kcp Status refusal', async () => {
    await expect(verbResult(json({ kind: 'Status', message: 'forbidden: accessgrants/approve' }, 403))).rejects.toThrow(
      'forbidden',
    )
  })
})
