import { describe, expect, it } from 'vitest'
import { parseRoute, routePath } from './routes'

describe('routes', () => {
  it('defaults to reports list', () => {
    expect(parseRoute('')).toEqual({ page: 'reports' })
    expect(parseRoute(undefined)).toEqual({ page: 'reports' })
    expect(parseRoute('reports')).toEqual({ page: 'reports' })
    expect(routePath({ page: 'reports' })).toBe('reports')
  })

  it('parses report detail routes', () => {
    expect(parseRoute('reports/q4-nyc-onsite')).toEqual({ page: 'detail', name: 'q4-nyc-onsite' })
    expect(routePath({ page: 'detail', name: 'q4-nyc-onsite' })).toBe('reports/q4-nyc-onsite')
  })

  it('parses policies routes with optional focus', () => {
    expect(parseRoute('policies')).toEqual({ page: 'policies' })
    expect(parseRoute('policies/standard-travel')).toEqual({ page: 'policies', focus: 'standard-travel' })
    expect(routePath({ page: 'policies' })).toBe('policies')
    expect(routePath({ page: 'policies', focus: 'standard-travel' })).toBe('policies/standard-travel')
  })
})
