import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses assets, detail, and licenses routes', () => {
    expect(parseRoute('')).toEqual({ page: 'assets' })
    expect(parseRoute(undefined)).toEqual({ page: 'assets' })
    expect(parseRoute('assets')).toEqual({ page: 'assets' })
    expect(parseRoute('licenses')).toEqual({ page: 'licenses' })
    expect(parseRoute('assets/mbp-16-m4-01')).toEqual({ page: 'detail', name: 'mbp-16-m4-01' })
    expect(parseRoute('assets/mbp-16-m4-01?tab=history')).toEqual({ page: 'detail', name: 'mbp-16-m4-01' })
    expect(parseRoute('unknown/path')).toEqual({ page: 'assets' })
    expect(parseRoute('assets/%E0%A4%A')).toEqual({ page: 'assets' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [{ page: 'assets' }, { page: 'licenses' }, { page: 'detail', name: 'github-enterprise' }]
    for (const r of routes) expect(parseRoute(routePath(r))).toEqual(r)
  })
})
