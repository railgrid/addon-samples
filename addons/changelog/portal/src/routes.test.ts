import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all changelog pages', () => {
    expect(parseRoute('')).toEqual({ page: 'feed' })
    expect(parseRoute(undefined)).toEqual({ page: 'feed' })
    expect(parseRoute('feed')).toEqual({ page: 'feed' })
    expect(parseRoute('releases/v2-6-0')).toEqual({ page: 'release', name: 'v2-6-0' })
    expect(parseRoute('releases/v2-6-0?tab=comments')).toEqual({ page: 'release', name: 'v2-6-0' })
    expect(parseRoute('engagement')).toEqual({ page: 'engagement' })
    expect(parseRoute('engagement/core-platform')).toEqual({ page: 'engagement', area: 'core-platform' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'feed' })
    expect(parseRoute('releases/%E0%A4%A')).toEqual({ page: 'feed' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [
      { page: 'feed' },
      { page: 'release', name: 'v2-6-0' },
      { page: 'engagement' },
      { page: 'engagement', area: 'core-platform' },
    ]
    for (const r of routes) expect(parseRoute(routePath(r))).toEqual(r)
  })
})
