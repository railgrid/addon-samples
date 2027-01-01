import { describe, expect, it } from 'vitest'
import { assetsAPI, endpointResult } from './api'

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
const apiBase = '/clusters/team1/apis/assets.samples.railgrid.ai/v1alpha1'

describe('assetsAPI endpoints', () => {
  it('lists assets through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ kind: 'AssetList', metadata: {}, items: [{ metadata: { name: 'mbp-1' } }] }))
    const items = await assetsAPI({ fetch, cluster: 'team1' }).listAssets()
    expect(items.map(a => a.metadata.name)).toEqual(['mbp-1'])
    expect(calls[0].url.startsWith(`${apiBase}/assets`)).toBe(true)
  })

  it('calls overview, asset-detail, licenses, and export endpoints', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/export') || url.includes('format=csv')) return new Response('name,asset_tag\nmbp-1,AST-1\n', { status: 200 })
      return json({ result: { ok: true } })
    })
    const api = assetsAPI({ fetch, cluster: 'team1' })
    await api.overview()
    await api.assetDetail('mbp-1')
    await api.licenses(true)
    const csv = await api.exportCSV()
    const detailCsv = await api.assetCSV('mbp-1')
    expect(csv).toContain('asset_tag')
    expect(detailCsv).toContain('mbp-1')
    expect(calls.map(c => c.url)).toEqual([
      `${apiBase}/overview`,
      `${apiBase}/asset-detail/mbp-1`,
      `${apiBase}/licenses?alerts=true`,
      `${apiBase}/export`,
      `${apiBase}/asset-detail/mbp-1?format=csv`,
    ])
  })
})

describe('assetsAPI verb envelopes', () => {
  it('wraps checkout POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { seatsUsed: 1, totalSeats: 5, state: 'assigned', assignedTo: 'maya@acme.dev', assignment: { id: 'asg-1' } } }))
    const payload = { assigneeName: 'Maya Lin', assigneeEmail: 'maya@acme.dev', department: 'Platform', seatCount: 1, note: 'Primary laptop' }
    await assetsAPI({ fetch, cluster: 'team1' }).checkout('mbp-1', payload)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].url).toBe(`${apiBase}/assets/mbp-1/checkout`)
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: payload }))
  })

  it('wraps checkin POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { seatsUsed: 0, state: 'in_stock', assignedTo: '', assignment: { id: 'asg-1' } } }))
    const payload = { assignmentId: 'asg-1', note: 'Returned clean' }
    await assetsAPI({ fetch, cluster: 'team1' }).checkin('mbp-1', payload)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].url).toBe(`${apiBase}/assets/mbp-1/checkin`)
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: payload }))
  })

  it('wraps log-maintenance POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { event: { id: 'mnt-1' }, maintenanceCount: 1, state: 'maintenance' } }))
    const payload = { kind: 'repair' as const, summary: 'Battery replaced', costCents: 19900, setState: 'maintenance' as const }
    await assetsAPI({ fetch, cluster: 'team1' }).logMaintenance('mbp-1', payload)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].url).toBe(`${apiBase}/assets/mbp-1/log-maintenance`)
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: payload }))
  })

  it('wraps set-state POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { name: 'mbp-1', state: 'retired', seatsUsed: 0, autoReturned: 1, assignedTo: '' } }))
    const payload = { state: 'retired' as const, force: true, note: 'End of life' }
    await assetsAPI({ fetch, cluster: 'team1' }).setState('mbp-1', payload)
    expect(calls[0].init?.method).toBe('POST')
    expect(calls[0].url).toBe(`${apiBase}/assets/mbp-1/set-state`)
    expect(calls[0].init?.body).toBe(JSON.stringify({ input: payload }))
  })
})

describe('endpointResult', () => {
  it('throws the add-on error envelope', async () => {
    await expect(endpointResult(json({ error: { code: 'SeatCapacityExceeded', message: 'only 0 of 1 available' } }, 409))).rejects.toThrow('only 0 of 1 available')
  })
  it('throws kcp status refusal', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'assets is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
