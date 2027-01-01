import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all standups routes', () => {
    expect(parseRoute('')).toEqual({ page: 'standups' })
    expect(parseRoute(undefined)).toEqual({ page: 'standups' })
    expect(parseRoute('standups')).toEqual({ page: 'standups' })
    expect(parseRoute('blockers')).toEqual({ page: 'blockers' })
    expect(parseRoute('teams/core-platform')).toEqual({ page: 'team', name: 'core-platform' })
    expect(parseRoute('teams/core-platform?date=2026-12-29')).toEqual({ page: 'team', name: 'core-platform' })
    expect(parseRoute('teams/%E0%A4%A')).toEqual({ page: 'standups' })
    expect(parseRoute('prompts/daily')).toEqual({ page: 'standups' })
  })

  it('round-trips canonical route paths', () => {
    const routes: Route[] = [{ page: 'standups' }, { page: 'team', name: 'core-platform' }, { page: 'blockers' }]
    for (const r of routes) expect(parseRoute(routePath(r))).toEqual(r)
  })
})
