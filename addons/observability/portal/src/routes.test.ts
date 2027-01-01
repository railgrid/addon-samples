import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all pages and resource routes', () => {
    expect(parseRoute('')).toEqual({ page: 'observability' })
    expect(parseRoute(undefined)).toEqual({ page: 'observability' })
    expect(parseRoute('observability')).toEqual({ page: 'observability' })
    expect(parseRoute('silences')).toEqual({ page: 'silences' })
    expect(parseRoute('sources/new')).toEqual({ page: 'source-create' })
    expect(parseRoute('telemetrysources/demo')).toEqual({ page: 'source-detail', name: 'demo' })
    expect(parseRoute('silencerequests/sil-1?tab=x')).toEqual({ page: 'silence-detail', name: 'sil-1' })
    expect(parseRoute('telemetrysources/%E0%A4%A')).toEqual({ page: 'silences' })
  })

  it('round-trips every route', () => {
    const routes: Route[] = [
      { page: 'observability' },
      { page: 'silences' },
      { page: 'source-create' },
      { page: 'source-detail', name: 'demo-1' },
      { page: 'silence-detail', name: 'sil-1' },
    ]
    for (const r of routes) expect(parseRoute(routePath(r))).toEqual(r)
  })
})
