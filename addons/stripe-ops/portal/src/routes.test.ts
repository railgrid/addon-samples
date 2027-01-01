import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses Refund Queue and Connections routes', () => {
    expect(parseRoute('')).toEqual({ page: 'refunds' })
    expect(parseRoute(undefined)).toEqual({ page: 'refunds' })
    expect(parseRoute('refunds')).toEqual({ page: 'refunds' })
    expect(parseRoute('refunds/new')).toEqual({ page: 'refund-create', prefill: undefined })
    expect(parseRoute('refunds/new?connection=demo-stripe&charge=ch_1&email=a%40b.com&amount=7900')).toEqual({
      page: 'refund-create',
      prefill: { connectionRef: 'demo-stripe', chargeID: 'ch_1', customerEmail: 'a@b.com', amountCents: '7900' },
    })
    expect(parseRoute('refunds/rf-1')).toEqual({ page: 'refund-detail', name: 'rf-1' })
    expect(parseRoute('connections')).toEqual({ page: 'connections' })
    expect(parseRoute('connections/new')).toEqual({ page: 'connection-create' })
    expect(parseRoute('connections/demo-stripe')).toEqual({ page: 'connections', selected: 'demo-stripe' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'refunds' })
    expect(parseRoute('refunds/%E0%A4%A')).toEqual({ page: 'refunds' })
  })

  it('round-trips declared routes', () => {
    const routes: Route[] = [
      { page: 'refunds' },
      { page: 'refund-detail', name: 'rf-123' },
      { page: 'connections' },
      { page: 'connection-create' },
      { page: 'connections', selected: 'demo-stripe' },
    ]
    for (const r of routes) {
      expect(parseRoute(routePath(r))).toEqual(r)
    }
  })

  it('matches spec.ui ResourceRoutes templates', () => {
    expect(routePath({ page: 'refund-detail', name: 'x' })).toBe('refunds/x')
    expect(routePath({ page: 'connections', selected: 'demo' })).toBe('connections/demo')
  })
})
