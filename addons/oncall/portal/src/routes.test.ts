import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses incidents and connections routes', () => {
    expect(parseRoute('')).toEqual({ page: 'incidents' })
    expect(parseRoute(undefined)).toEqual({ page: 'incidents' })
    expect(parseRoute('incidents')).toEqual({ page: 'incidents' })
    expect(parseRoute('incidents/new')).toEqual({ page: 'incident-create' })
    expect(parseRoute('incidents/inc-1')).toEqual({ page: 'incident-detail', name: 'inc-1' })
    expect(parseRoute('connections')).toEqual({ page: 'connections' })
    expect(parseRoute('connections/demo-mock')).toEqual({ page: 'connection-detail', name: 'demo-mock' })
    expect(parseRoute('incidents/%E0%A4%A')).toEqual({ page: 'incidents' })
    expect(parseRoute('connections/%E0%A4%A')).toEqual({ page: 'connections' })
  })

  it('round-trips all route types', () => {
    const routes: Route[] = [
      { page: 'incidents' },
      { page: 'incident-create' },
      { page: 'incident-detail', name: 'checkout-5xx' },
      { page: 'connections' },
      { page: 'connection-detail', name: 'demo-mock' },
    ]
    for (const r of routes) {
      expect(parseRoute(routePath(r))).toEqual(r)
    }
  })
})
