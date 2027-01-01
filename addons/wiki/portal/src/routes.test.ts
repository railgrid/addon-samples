import { describe, expect, it } from 'vitest'
import { parseRoute, routePath } from './routes'

describe('routes', () => {
  it('parses pages, detail, spaces, and fallback routes', () => {
    expect(parseRoute('')).toEqual({ page: 'pages' })
    expect(parseRoute(undefined)).toEqual({ page: 'pages' })
    expect(parseRoute('pages')).toEqual({ page: 'pages' })
    expect(parseRoute('pages/architecture-overview')).toEqual({ page: 'detail', name: 'architecture-overview' })
    expect(parseRoute('spaces')).toEqual({ page: 'spaces' })
    expect(parseRoute('spaces/engineering')).toEqual({ page: 'spaces', name: 'engineering' })
    expect(parseRoute('unknown/route')).toEqual({ page: 'pages' })
  })

  it('serializes route paths', () => {
    expect(routePath({ page: 'pages' })).toBe('pages')
    expect(routePath({ page: 'detail', name: 'my doc' })).toBe('pages/my%20doc')
    expect(routePath({ page: 'spaces' })).toBe('spaces')
    expect(routePath({ page: 'spaces', name: 'ops' })).toBe('spaces/ops')
  })
})
