import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses links, detail, and analytics paths', () => {
    expect(parseRoute('')).toEqual({ page: 'links' })
    expect(parseRoute(undefined)).toEqual({ page: 'links' })
    expect(parseRoute('links')).toEqual({ page: 'links' })
    expect(parseRoute('links/handbook')).toEqual({ page: 'detail', name: 'handbook' })
    expect(parseRoute('links/handbook?tab=clicks')).toEqual({ page: 'detail', name: 'handbook' })
    expect(parseRoute('analytics')).toEqual({ page: 'analytics' })
    expect(parseRoute('analytics?collection=engineering')).toEqual({ page: 'analytics', collection: 'engineering' })
    expect(parseRoute('links/%E0%A4%A')).toEqual({ page: 'links' })
  })

  it('round-trips routes cleanly', () => {
    const routes: Route[] = [
      { page: 'links' },
      { page: 'detail', name: 'on-call' },
      { page: 'analytics' },
      { page: 'analytics', collection: 'engineering' },
    ]
    for (const route of routes) expect(parseRoute(routePath(route))).toEqual(route)
  })
})
