import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses pipeline, jobs, and candidate detail routes', () => {
    expect(parseRoute('')).toEqual({ page: 'pipeline' })
    expect(parseRoute(undefined)).toEqual({ page: 'pipeline' })
    expect(parseRoute('pipeline')).toEqual({ page: 'pipeline' })
    expect(parseRoute('jobs')).toEqual({ page: 'jobs' })
    expect(parseRoute('jobs/staff-platform-engineer')).toEqual({ page: 'jobs', name: 'staff-platform-engineer' })
    expect(parseRoute('candidates/elena-rostova')).toEqual({ page: 'candidate', name: 'elena-rostova' })
    expect(parseRoute('candidates/elena-rostova?tab=scores')).toEqual({ page: 'candidate', name: 'elena-rostova' })
    expect(parseRoute('candidates/%E0%A4%A')).toEqual({ page: 'pipeline' })
    expect(parseRoute('unknown/route/path')).toEqual({ page: 'pipeline' })
  })

  it('round-trips all routes', () => {
    const routes: Route[] = [
      { page: 'pipeline' },
      { page: 'jobs' },
      { page: 'jobs', name: 'staff-eng' },
      { page: 'candidate', name: 'elena-rostova' },
    ]
    for (const r of routes) expect(parseRoute(routePath(r))).toEqual(r)
  })
})
