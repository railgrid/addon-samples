import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all pages and resource routes', () => {
    expect(parseRoute('')).toEqual({ page: 'gates' })
    expect(parseRoute(undefined)).toEqual({ page: 'gates' })
    expect(parseRoute('gates')).toEqual({ page: 'gates' })
    expect(parseRoute('freezewindows/q4-freeze')).toEqual({ page: 'freeze-detail', name: 'q4-freeze' })
    expect(parseRoute('overrides')).toEqual({ page: 'overrides' })
    expect(parseRoute('overrides/hotfix-01')).toEqual({ page: 'override-detail', name: 'hotfix-01' })
    expect(parseRoute('overrides/hotfix-01?tab=x')).toEqual({ page: 'override-detail', name: 'hotfix-01' })
    expect(parseRoute('freezewindows/%E0%A4%A')).toEqual({ page: 'gates' })
    expect(parseRoute('overrides/%E0%A4%A')).toEqual({ page: 'overrides' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [
      { page: 'gates' },
      { page: 'freeze-detail', name: 'holiday-2026' },
      { page: 'overrides' },
      { page: 'override-detail', name: 'ovr-1' },
    ]
    for (const route of routes) {
      expect(parseRoute(routePath(route))).toEqual(route)
    }
  })

  it('matches UI.ResourceRoutes templates in main.go', () => {
    expect(routePath({ page: 'freeze-detail', name: 'x' })).toBe('freezewindows/x')
    expect(routePath({ page: 'override-detail', name: 'y' })).toBe('overrides/y')
  })
})
