import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses surveys, detail, and campaigns routes', () => {
    expect(parseRoute('')).toEqual({ page: 'surveys' })
    expect(parseRoute(undefined)).toEqual({ page: 'surveys' })
    expect(parseRoute('surveys')).toEqual({ page: 'surveys' })
    expect(parseRoute('campaigns')).toEqual({ page: 'campaigns' })
    expect(parseRoute('surveys/q4-nps')).toEqual({ page: 'detail', name: 'q4-nps' })
    expect(parseRoute('surveys/q4-nps?tab=responses')).toEqual({ page: 'detail', name: 'q4-nps' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'surveys' })
    expect(parseRoute('surveys/%E0%A4%A')).toEqual({ page: 'surveys' })
  })

  it('round-trips every route shape', () => {
    const routes: Route[] = [
      { page: 'surveys' },
      { page: 'detail', name: 'q4-product-nps' },
      { page: 'campaigns' },
    ]
    for (const route of routes) {
      expect(parseRoute(routePath(route))).toEqual(route)
    }
  })

  it('matches spec.ui pages and resource routes', () => {
    expect(routePath({ page: 'surveys' })).toBe('surveys')
    expect(routePath({ page: 'campaigns' })).toBe('campaigns')
    expect(routePath({ page: 'detail', name: 'q4-nps' })).toBe('surveys/q4-nps')
  })
})
