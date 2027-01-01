import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all analytics pages', () => {
    expect(parseRoute('')).toEqual({ page: 'insights' })
    expect(parseRoute(undefined)).toEqual({ page: 'insights' })
    expect(parseRoute('insights')).toEqual({ page: 'insights' })
    expect(parseRoute('insights/new')).toEqual({ page: 'insight-create' })
    expect(parseRoute('insights/dau-trend')).toEqual({ page: 'insight-detail', name: 'dau-trend' })
    expect(parseRoute('insights/dau-trend?tab=history')).toEqual({ page: 'insight-detail', name: 'dau-trend' })
    expect(parseRoute('sources')).toEqual({ page: 'sources' })
    expect(parseRoute('sources/new')).toEqual({ page: 'source-create' })
    expect(parseRoute('sources/demo-saas')).toEqual({ page: 'source-detail', name: 'demo-saas' })
    expect(parseRoute('sources/%E0%A4%A')).toEqual({ page: 'sources' })
    expect(parseRoute('insights/%E0%A4%A')).toEqual({ page: 'insights' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [
      { page: 'insights' },
      { page: 'insight-create' },
      { page: 'insight-detail', name: 'onboarding-funnel' },
      { page: 'sources' },
      { page: 'source-create' },
      { page: 'source-detail', name: 'demo-saas' },
    ]
    for (const route of routes) {
      expect(parseRoute(routePath(route))).toEqual(route)
    }
  })
})
