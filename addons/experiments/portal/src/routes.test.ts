import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses experiments, detail, and metrics routes', () => {
    expect(parseRoute('')).toEqual({ page: 'experiments' })
    expect(parseRoute(undefined)).toEqual({ page: 'experiments' })
    expect(parseRoute('experiments')).toEqual({ page: 'experiments' })
    expect(parseRoute('metrics')).toEqual({ page: 'metrics' })
    expect(parseRoute('experiments/checkout-v2')).toEqual({ page: 'detail', name: 'checkout-v2' })
    expect(parseRoute('experiments/checkout-v2?tab=results')).toEqual({ page: 'detail', name: 'checkout-v2' })
    expect(parseRoute('experiments/%E0%A4%A')).toEqual({ page: 'experiments' })
  })

  it('round-trips every route shape', () => {
    const routes: Route[] = [
      { page: 'experiments' },
      { page: 'metrics' },
      { page: 'detail', name: 'pricing-test' },
    ]
    for (const r of routes) {
      expect(parseRoute(routePath(r))).toEqual(r)
    }
  })
})
