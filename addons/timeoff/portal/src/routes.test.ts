import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all supported routes', () => {
    expect(parseRoute('')).toEqual({ page: 'overview' })
    expect(parseRoute(undefined)).toEqual({ page: 'overview' })
    expect(parseRoute('timeoff')).toEqual({ page: 'overview' })
    expect(parseRoute('calendar')).toEqual({ page: 'calendar' })
    expect(parseRoute('employees/maya-lin')).toEqual({ page: 'employee', name: 'maya-lin' })
    expect(parseRoute('employees/maya-lin?tab=ledger')).toEqual({ page: 'employee', name: 'maya-lin' })
    expect(parseRoute('employees/%E0%A4%A')).toEqual({ page: 'overview' })
    expect(parseRoute('unknown/path')).toEqual({ page: 'overview' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [
      { page: 'overview' },
      { page: 'employee', name: 'maya-lin' },
      { page: 'calendar' },
    ]
    for (const r of routes) {
      expect(parseRoute(routePath(r))).toEqual(r)
    }
  })
})
