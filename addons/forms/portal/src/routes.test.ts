import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses list and detail paths', () => {
    expect(parseRoute('')).toEqual({ page: 'list' })
    expect(parseRoute(undefined)).toEqual({ page: 'list' })
    expect(parseRoute('forms')).toEqual({ page: 'list' })
    expect(parseRoute('forms/product-nps')).toEqual({ page: 'detail', name: 'product-nps' })
    expect(parseRoute('forms/product-nps?tab=analytics')).toEqual({ page: 'detail', name: 'product-nps' })
    expect(parseRoute('forms/%E0%A4%A')).toEqual({ page: 'list' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'list' })
  })

  it('round-trips declared routes', () => {
    const routes: Route[] = [{ page: 'list' }, { page: 'detail', name: 'security-intake' }]
    for (const r of routes) {
      expect(parseRoute(routePath(r))).toEqual(r)
    }
  })

  it('matches spec.ui resourceRoutes', () => {
    expect(routePath({ page: 'list' })).toBe('forms')
    expect(routePath({ page: 'detail', name: 'x' })).toBe('forms/x')
  })
})
