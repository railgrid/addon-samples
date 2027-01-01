import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses uptime pages and falls back to monitors', () => {
    expect(parseRoute('')).toEqual({ page: 'monitors' })
    expect(parseRoute(undefined)).toEqual({ page: 'monitors' })
    expect(parseRoute('monitors')).toEqual({ page: 'monitors' })
    expect(parseRoute('policies')).toEqual({ page: 'policies' })
    expect(parseRoute('monitors/api-gateway')).toEqual({ page: 'detail', name: 'api-gateway' })
    expect(parseRoute('monitors/api-gateway?tab=checks')).toEqual({ page: 'detail', name: 'api-gateway' })
    expect(parseRoute('monitors/%E0%A4%A')).toEqual({ page: 'monitors' })
    expect(parseRoute('unknown/route/here')).toEqual({ page: 'monitors' })
  })

  it('round-trips routes', () => {
    const routes: Route[] = [
      { page: 'monitors' },
      { page: 'policies' },
      { page: 'detail', name: 'edge-tls-cert' },
    ]
    for (const r of routes) {
      expect(parseRoute(routePath(r))).toEqual(r)
    }
  })
})
