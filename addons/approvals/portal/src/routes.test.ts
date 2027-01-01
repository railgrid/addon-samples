import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all approvals routes', () => {
    expect(parseRoute('')).toEqual({ page: 'inbox' })
    expect(parseRoute(undefined)).toEqual({ page: 'inbox' })
    expect(parseRoute('inbox')).toEqual({ page: 'inbox' })
    expect(parseRoute('policies')).toEqual({ page: 'policies' })
    expect(parseRoute('policies/saas-procurement')).toEqual({ page: 'policies', focusName: 'saas-procurement' })
    expect(parseRoute('requests/datadog-renewal')).toEqual({ page: 'request', name: 'datadog-renewal' })
    expect(parseRoute('requests/datadog-renewal?tab=audit')).toEqual({ page: 'request', name: 'datadog-renewal' })
    expect(parseRoute('requests/%E0%A4%A')).toEqual({ page: 'inbox' })
    expect(parseRoute('policies/%E0%A4%A')).toEqual({ page: 'policies' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'inbox' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [
      { page: 'inbox' },
      { page: 'policies' },
      { page: 'policies', focusName: 'prod-access' },
      { page: 'request', name: 'req-alpha-1' },
    ]
    for (const r of routes) {
      expect(parseRoute(routePath(r))).toEqual(r)
    }
  })
})
