import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all pages', () => {
    expect(parseRoute('')).toEqual({ page: 'vendors' })
    expect(parseRoute(undefined)).toEqual({ page: 'vendors' })
    expect(parseRoute('vendors')).toEqual({ page: 'vendors' })
    expect(parseRoute('spend')).toEqual({ page: 'spend' })
    expect(parseRoute('vendors/snowflake-cloud')).toEqual({ page: 'vendor-detail', name: 'snowflake-cloud' })
    expect(parseRoute('vendors/snowflake-cloud?tab=risk')).toEqual({ page: 'vendor-detail', name: 'snowflake-cloud' })
    expect(parseRoute('reviews/snowflake-annual-123')).toEqual({ page: 'review-detail', name: 'snowflake-annual-123' })
    expect(parseRoute('vendors/%E0%A4%A')).toEqual({ page: 'vendors' })
    expect(parseRoute('reviews/%E0%A4%A')).toEqual({ page: 'vendors' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'vendors' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [
      { page: 'vendors' },
      { page: 'spend' },
      { page: 'vendor-detail', name: 'acme-cloud' },
      { page: 'review-detail', name: 'acme-annual-ab12cd' },
    ]
    for (const r of routes) expect(parseRoute(routePath(r))).toEqual(r)
  })
})
