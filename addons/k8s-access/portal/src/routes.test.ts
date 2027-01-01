import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses grant and policy routes', () => {
    expect(parseRoute('')).toEqual({ page: 'grants' })
    expect(parseRoute(undefined)).toEqual({ page: 'grants' })
    expect(parseRoute('accessgrants')).toEqual({ page: 'grants' })
    expect(parseRoute('accessgrants/new')).toEqual({ page: 'grant-create' })
    expect(parseRoute('accessgrants/req-1')).toEqual({ page: 'grant-detail', name: 'req-1' })
    expect(parseRoute('accesspolicies')).toEqual({ page: 'policies' })
    expect(parseRoute('accesspolicies/new')).toEqual({ page: 'policy-create' })
    expect(parseRoute('accesspolicies/prod-view')).toEqual({ page: 'policy-detail', name: 'prod-view' })
    expect(parseRoute('accessgrants/req-1?tab=active')).toEqual({ page: 'grant-detail', name: 'req-1' })
    expect(parseRoute('unknown/path')).toEqual({ page: 'grants' })
    expect(parseRoute('accessgrants/%E0%A4%A')).toEqual({ page: 'grants' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [
      { page: 'grants' },
      { page: 'grant-create' },
      { page: 'grant-detail', name: 'g-1' },
      { page: 'policies' },
      { page: 'policy-create' },
      { page: 'policy-detail', name: 'p-1' },
    ]
    for (const route of routes) expect(parseRoute(routePath(route))).toEqual(route)
  })
})
