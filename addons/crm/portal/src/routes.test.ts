import { describe, expect, it } from 'vitest'
import { parseRoute, routePath, type Route } from './routes'

describe('routes', () => {
  it('parses all CRM routes', () => {
    expect(parseRoute('')).toEqual({ page: 'pipeline' })
    expect(parseRoute(undefined)).toEqual({ page: 'pipeline' })
    expect(parseRoute('pipeline')).toEqual({ page: 'pipeline' })
    expect(parseRoute('accounts')).toEqual({ page: 'accounts' })
    expect(parseRoute('accounts/acme-cloud')).toEqual({ page: 'account-detail', name: 'acme-cloud' })
    expect(parseRoute('accounts/acme-cloud?tab=notes')).toEqual({ page: 'account-detail', name: 'acme-cloud' })
    expect(parseRoute('deals/acme-q1')).toEqual({ page: 'deal-detail', name: 'acme-q1' })
    expect(parseRoute('contacts')).toEqual({ page: 'contacts' })
    expect(parseRoute('contacts/maya-patel')).toEqual({ page: 'contacts', selected: 'maya-patel' })
    expect(parseRoute('unknown/path/here')).toEqual({ page: 'pipeline' })
    expect(parseRoute('deals/%E0%A4%A')).toEqual({ page: 'pipeline' })
  })

  it('round-trips every route shape', () => {
    const routes: Route[] = [
      { page: 'pipeline' },
      { page: 'accounts' },
      { page: 'account-detail', name: 'acme-cloud' },
      { page: 'deal-detail', name: 'acme-q1' },
      { page: 'contacts' },
      { page: 'contacts', selected: 'maya-patel' },
    ]
    for (const r of routes) {
      expect(parseRoute(routePath(r))).toEqual(r)
    }
  })
})
