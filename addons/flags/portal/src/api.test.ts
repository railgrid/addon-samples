import { describe, expect, it } from 'vitest'
import { flagsAPI, verbResult } from './api'

function fakeFetch(answer: (url: string, init?: RequestInit) => Response) {
  const calls: Array<{ url: string; init?: RequestInit }> = []
  const fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    calls.push({ url, init })
    return answer(url, init)
  }
  return { fetch, calls }
}

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

describe('flagsAPI', () => {
  it('lists flags in the workspace through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'FlagList', metadata: {}, items: [{ metadata: { name: 'dark-mode' } }] }))
    const api = flagsAPI({ fetch, cluster: 'team1' })
    const items = await api.list()
    expect(items.map(f => f.metadata.name)).toEqual(['dark-mode'])
    expect(calls[0].url).toMatch(/^\/clusters\/team1\/apis\/flags\.samples\.railgrid\.ai\/v1alpha1\/flags(\?|$)/)
  })

  it('calls the evaluate verb and decodes its result', async () => {
    const payload = { key: 'dark_mode', environment: 'production', value: true, reason: 'rollout_in', matchedRule: 'production:rollout=50', bucket: 17 }
    const { fetch, calls } = fakeFetch(() => json({ result: payload }))
    const api = flagsAPI({ fetch, cluster: 'team1' })
    expect(await api.evaluate('dark-mode', { environment: 'production', subject: 'user-42' })).toEqual(payload)
    expect(calls[0].url).toBe('/clusters/team1/apis/flags.samples.railgrid.ai/v1alpha1/flags/dark-mode/evaluate')
    expect(calls[0].init?.method).toBe('POST')
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { environment: 'production', subject: 'user-42' } })
  })

  it('calls toggle and kill-switch verbs', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.endsWith('/toggle')) {
        return json({ result: { flag: 'dark-mode', key: 'dark_mode', environment: 'staging', enabled: true, rolloutPercent: 50, activeEnvironments: 1, lastToggledBy: 'alice', lastToggledAt: '2026-12-28T00:00:00Z' } })
      }
      return json({ result: { flag: 'dark-mode', key: 'dark_mode', killSwitch: true, activeEnvironments: 0, lastToggledBy: 'alice', lastToggledAt: '2026-12-28T00:00:00Z' } })
    })
    const api = flagsAPI({ fetch, cluster: 'team1' })
    const toggled = await api.toggle('dark-mode', { environment: 'staging', enabled: true, rolloutPercent: 50 })
    expect(toggled.enabled).toBe(true)
    expect(calls[0].url).toBe('/clusters/team1/apis/flags.samples.railgrid.ai/v1alpha1/flags/dark-mode/toggle')

    const killed = await api.killSwitch('dark-mode', { active: true, note: 'incident' })
    expect(killed.killSwitch).toBe(true)
    expect(calls[1].url).toBe('/clusters/team1/apis/flags.samples.railgrid.ai/v1alpha1/flags/dark-mode/kill-switch')
  })

  it('deletes with uid precondition', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'Status', status: 'Success' }))
    await flagsAPI({ fetch, cluster: 'team1' }).remove('dark-mode', 'uid-1')
    expect(calls[0].init?.method).toBe('DELETE')
    expect(JSON.parse(String(calls[0].init?.body))).toMatchObject({ preconditions: { uid: 'uid-1' } })
  })
})

describe('verbResult', () => {
  it('throws the add-on error envelope', async () => {
    await expect(verbResult(json({ error: { code: 'NotFound', message: 'no Flag x' } }, 404))).rejects.toThrow('no Flag x')
  })
  it('throws kcp refusal messages', async () => {
    await expect(verbResult(json({ kind: 'Status', message: 'forbidden: flags/toggle' }, 403))).rejects.toThrow('forbidden')
  })
  it('throws on non-JSON responses', async () => {
    await expect(verbResult(new Response('bad gateway', { status: 502, statusText: 'Bad Gateway' }))).rejects.toThrow('502')
  })
})
