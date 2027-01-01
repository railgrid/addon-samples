import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses pages', () => {
    expect(parseRoute('')).toEqual({ page: 'list' })
    expect(parseRoute(undefined)).toEqual({ page: 'list' })
    expect(parseRoute('watchedendpoints')).toEqual({ page: 'list' })
    expect(parseRoute('new')).toEqual({ page: 'create' })
    expect(parseRoute('watchedendpoints/demo-api')).toEqual({ page: 'detail', name: 'demo-api' })
    expect(parseRoute('watchedendpoints/demo-api?tab=chain')).toEqual({ page: 'detail', name: 'demo-api' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'list' })
    expect(parseRoute('watchedendpoints/%E0%A4%A')).toEqual({ page: 'list' })
  })
  it('round-trips', () => {
    const routes: Route[] = [{ page: 'list' }, { page: 'create' }, { page: 'detail', name: 'demo-api' }]
    for (const route of routes) expect(parseRoute(routePath(route))).toEqual(route)
  })
  it('matches spec.ui resource route template', () => {
    expect(routePath({ page: 'detail', name: 'x' })).toBe('watchedendpoints/x')
  })
})
