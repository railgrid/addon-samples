import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all pages', () => {
    expect(parseRoute('')).toEqual({ page: 'deliveries' })
    expect(parseRoute(undefined)).toEqual({ page: 'deliveries' })
    expect(parseRoute('deliveries')).toEqual({ page: 'deliveries' })
    expect(parseRoute('webhookendpoints')).toEqual({ page: 'list' })
    expect(parseRoute('new')).toEqual({ page: 'create' })
    expect(parseRoute('webhookendpoints/stripe-prod')).toEqual({ page: 'detail', name: 'stripe-prod' })
    expect(parseRoute('webhookendpoints/stripe-prod?tab=x')).toEqual({ page: 'detail', name: 'stripe-prod' })
    expect(parseRoute('unknown/path')).toEqual({ page: 'deliveries' })
    expect(parseRoute('webhookendpoints/%E0%A4%A')).toEqual({ page: 'list' })
  })

  it('round-trips routes', () => {
    const routes: Route[] = [
      { page: 'deliveries' },
      { page: 'list' },
      { page: 'create' },
      { page: 'detail', name: 'stripe-prod' },
    ]
    for (const route of routes) {
      expect(parseRoute(routePath(route))).toEqual(route)
    }
  })
})
