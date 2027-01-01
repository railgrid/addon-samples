import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all invoicing pages', () => {
    expect(parseRoute('')).toEqual({ page: 'invoices' })
    expect(parseRoute(undefined)).toEqual({ page: 'invoices' })
    expect(parseRoute('invoices')).toEqual({ page: 'invoices' })
    expect(parseRoute('aging')).toEqual({ page: 'aging' })
    expect(parseRoute('invoices/inv-2026-0042')).toEqual({ page: 'detail', name: 'inv-2026-0042' })
    expect(parseRoute('invoices/inv-2026-0042?print=1')).toEqual({ page: 'detail', name: 'inv-2026-0042' })
    expect(parseRoute('invoices/%E0%A4%A')).toEqual({ page: 'invoices' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'invoices' })
  })

  it('round-trips routes cleanly', () => {
    const routes: Route[] = [{ page: 'invoices' }, { page: 'aging' }, { page: 'detail', name: 'inv-1' }]
    for (const r of routes) expect(parseRoute(routePath(r))).toEqual(r)
  })
})
