import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all add-on pages', () => {
    expect(parseRoute('')).toEqual({ page: 'issues' })
    expect(parseRoute(undefined)).toEqual({ page: 'issues' })
    expect(parseRoute('issues')).toEqual({ page: 'issues' })
    expect(parseRoute('issues/demo-mock-1001')).toEqual({ page: 'issue-detail', name: 'demo-mock-1001' })
    expect(parseRoute('issues/demo-mock-1001?tab=log')).toEqual({ page: 'issue-detail', name: 'demo-mock-1001' })
    expect(parseRoute('sources')).toEqual({ page: 'sources' })
    expect(parseRoute('sources/new')).toEqual({ page: 'source-create' })
    expect(parseRoute('sources/prod-sentry')).toEqual({ page: 'source-detail', name: 'prod-sentry' })
    expect(parseRoute('issues/%E0%A4%A')).toEqual({ page: 'issues' })
    expect(parseRoute('sources/%E0%A4%A')).toEqual({ page: 'sources' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'issues' })
  })

  it('round-trips every route shape', () => {
    const routes: Route[] = [
      { page: 'issues' },
      { page: 'issue-detail', name: 'iss-1' },
      { page: 'sources' },
      { page: 'source-create' },
      { page: 'source-detail', name: 'src-1' },
    ]
    for (const route of routes) {
      expect(parseRoute(routePath(route))).toEqual(route)
    }
  })

  it('matches spec.ui ResourceRoutes templates', () => {
    expect(routePath({ page: 'issue-detail', name: 'x' })).toBe('issues/x')
    expect(routePath({ page: 'source-detail', name: 's' })).toBe('sources/s')
  })
})
