import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses feature flag pages', () => {
    expect(parseRoute('')).toEqual({ page: 'list' })
    expect(parseRoute(undefined)).toEqual({ page: 'list' })
    expect(parseRoute('flags')).toEqual({ page: 'list' })
    expect(parseRoute('new')).toEqual({ page: 'create' })
    expect(parseRoute('flags/checkout-v2')).toEqual({ page: 'detail', name: 'checkout-v2' })
    expect(parseRoute('flags/new')).toEqual({ page: 'detail', name: 'new' })
    expect(parseRoute('flags/checkout-v2?tab=rules')).toEqual({ page: 'detail', name: 'checkout-v2' })
    expect(parseRoute('somewhere/else/entirely')).toEqual({ page: 'list' })
    expect(parseRoute('flags/%E0%A4%A')).toEqual({ page: 'list' })
  })
  it('round-trips routes', () => {
    const routes: Route[] = [{ page: 'list' }, { page: 'create' }, { page: 'detail', name: 'dark-mode' }]
    for (const route of routes) expect(parseRoute(routePath(route))).toEqual(route)
  })
  it('matches spec.ui ResourceRoutes template', () => {
    expect(routePath({ page: 'detail', name: 'x' })).toBe('flags/x')
  })
})
