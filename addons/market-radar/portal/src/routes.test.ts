import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all pages and defaults to digest', () => {
    expect(parseRoute('')).toEqual({ page: 'digest' })
    expect(parseRoute(undefined)).toEqual({ page: 'digest' })
    expect(parseRoute('digest')).toEqual({ page: 'digest' })
    expect(parseRoute('sources')).toEqual({ page: 'sources' })
    expect(parseRoute('new')).toEqual({ page: 'create' })
    expect(parseRoute('sources/acme')).toEqual({ page: 'detail', name: 'acme' })
    expect(parseRoute('sources/acme?tab=items')).toEqual({ page: 'detail', name: 'acme' })
    expect(parseRoute('sources/acme/edit')).toEqual({ page: 'edit', name: 'acme' })
    expect(parseRoute('unknown/path')).toEqual({ page: 'digest' })
    expect(parseRoute('sources/%E0%A4%A')).toEqual({ page: 'sources' })
  })

  it('round-trips every route type', () => {
    const routes: Route[] = [
      { page: 'digest' },
      { page: 'sources' },
      { page: 'create' },
      { page: 'detail', name: 'acme-watch' },
      { page: 'edit', name: 'acme-watch' },
    ]
    for (const route of routes) {
      expect(parseRoute(routePath(route))).toEqual(route)
    }
  })
})
