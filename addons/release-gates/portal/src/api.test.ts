import { describe, expect, it } from 'vitest'
import { releaseGatesAPI, verbResult } from './api'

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

describe('releaseGatesAPI', () => {
  it('lists FreezeWindows through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'FreezeWindowList', metadata: {}, items: [{ metadata: { name: 'q4' } }] }))
    const api = releaseGatesAPI({ fetch, cluster: 'team1' })
    const items = await api.listFreezes()
    expect(items.map(f => f.metadata.name)).toEqual(['q4'])
    expect(calls[0].url).toMatch(/^\/clusters\/team1\/apis\/releases\.samples\.railgrid\.ai\/v1alpha1\/freezewindows(\?|$)/)
  })

  it('calls the check-allowed verb', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { allowed: false, blockedByFreeze: 'q4', reason: 'frozen' } }))
    const api = releaseGatesAPI({ fetch, cluster: 'team1' })
    expect(await api.checkAllowed('q4', 'prod', 'payments')).toEqual({ allowed: false, blockedByFreeze: 'q4', reason: 'frozen' })
    expect(calls[0].url).toBe('/clusters/team1/apis/releases.samples.railgrid.ai/v1alpha1/freezewindows/q4/check-allowed')
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { environment: 'prod', service: 'payments' } })
  })

  it('calls approve, deny, and revoke verbs on DeployOverrides', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { name: 'ovr-1', phase: 'Approved' } }))
    const api = releaseGatesAPI({ fetch, cluster: 'team1' })

    await api.approveOverride('ovr-1', 'approved for hotfix')
    expect(calls[0].url).toBe('/clusters/team1/apis/releases.samples.railgrid.ai/v1alpha1/deployoverrides/ovr-1/approve')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { note: 'approved for hotfix' } })

    await api.denyOverride('ovr-1', 'wait until tomorrow')
    expect(calls[1].url).toBe('/clusters/team1/apis/releases.samples.railgrid.ai/v1alpha1/deployoverrides/ovr-1/deny')
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ input: { note: 'wait until tomorrow' } })

    await api.revokeOverride('ovr-1', 'hotfix landed')
    expect(calls[2].url).toBe('/clusters/team1/apis/releases.samples.railgrid.ai/v1alpha1/deployoverrides/ovr-1/revoke')
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({ input: { note: 'hotfix landed' } })
  })

  it('deletes with uid precondition', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'Status', status: 'Success' }))
    await releaseGatesAPI({ fetch, cluster: 'team1' }).removeFreeze('q4', 'uid-1')
    expect(calls[0].init?.method).toBe('DELETE')
    expect(JSON.parse(String(calls[0].init?.body))).toMatchObject({ preconditions: { uid: 'uid-1' } })
  })
})

describe('verbResult', () => {
  it('throws the add-on error envelope', async () => {
    await expect(verbResult(json({ error: { code: 'NotFound', message: 'no FreezeWindow x' } }, 404))).rejects.toThrow('no FreezeWindow x')
  })
  it('throws kcp refusals', async () => {
    await expect(verbResult(json({ kind: 'Status', message: 'forbidden: deployoverrides/approve' }, 403))).rejects.toThrow('forbidden')
  })
  it('throws on non-JSON errors', async () => {
    await expect(verbResult(new Response('bad gateway', { status: 502, statusText: 'Bad Gateway' }))).rejects.toThrow('502')
  })
})
