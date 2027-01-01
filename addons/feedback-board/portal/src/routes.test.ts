import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all feedback-board pages', () => {
    expect(parseRoute('')).toEqual({ page: 'leaderboard' })
    expect(parseRoute(undefined)).toEqual({ page: 'leaderboard' })
    expect(parseRoute('leaderboard')).toEqual({ page: 'leaderboard' })
    expect(parseRoute('roadmap')).toEqual({ page: 'roadmap' })
    expect(parseRoute('boards')).toEqual({ page: 'boards' })
    expect(parseRoute('requests/saml-sso')).toEqual({ page: 'detail', name: 'saml-sso' })
    expect(parseRoute('requests/saml-sso?tab=comments')).toEqual({ page: 'detail', name: 'saml-sso' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'leaderboard' })
    expect(parseRoute('requests/%E0%A4%A')).toEqual({ page: 'leaderboard' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [
      { page: 'leaderboard' },
      { page: 'roadmap' },
      { page: 'boards' },
      { page: 'detail', name: 'saml-scim' },
    ]
    for (const r of routes) expect(parseRoute(routePath(r))).toEqual(r)
  })
})
