import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all onboarding portal paths', () => {
    expect(parseRoute('')).toEqual({ page: 'journeys' })
    expect(parseRoute(undefined)).toEqual({ page: 'journeys' })
    expect(parseRoute('journeys')).toEqual({ page: 'journeys' })
    expect(parseRoute('journeys/maya-patel')).toEqual({ page: 'journey-detail', name: 'maya-patel' })
    expect(parseRoute('journeys/maya-patel?tab=timeline')).toEqual({ page: 'journey-detail', name: 'maya-patel' })
    expect(parseRoute('plans')).toEqual({ page: 'plans' })
    expect(parseRoute('plans/eng-new-hire')).toEqual({ page: 'plans', name: 'eng-new-hire' })
    expect(parseRoute('tasks')).toEqual({ page: 'tasks' })
    expect(parseRoute('unknown/route')).toEqual({ page: 'journeys' })
  })

  it('round-trips every route cleanly', () => {
    const routes: Route[] = [
      { page: 'journeys' },
      { page: 'journey-detail', name: 'northstar-logistics' },
      { page: 'plans' },
      { page: 'plans', name: 'eng-new-hire' },
      { page: 'tasks' },
    ]
    for (const r of routes) {
      expect(parseRoute(routePath(r))).toEqual(r)
    }
  })
})
