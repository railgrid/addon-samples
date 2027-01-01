import { describe, expect, it } from 'vitest'
import { parseRoute, routePath } from './routes'

describe('routes', () => {
  it('parses agreements, detail, and renewals routes', () => {
    expect(parseRoute('')).toEqual({ page: 'agreements' })
    expect(parseRoute('agreements')).toEqual({ page: 'agreements' })
    expect(parseRoute('agreements/acme-msa')).toEqual({ page: 'detail', name: 'acme-msa' })
    expect(parseRoute('renewals')).toEqual({ page: 'renewals' })
    expect(parseRoute('renewals/enterprise-msa')).toEqual({ page: 'renewals', templateName: 'enterprise-msa' })
  })

  it('builds encoded route paths', () => {
    expect(routePath({ page: 'agreements' })).toBe('agreements')
    expect(routePath({ page: 'detail', name: 'acme msa' })).toBe('agreements/acme%20msa')
    expect(routePath({ page: 'renewals' })).toBe('renewals')
    expect(routePath({ page: 'renewals', templateName: 'enterprise-msa' })).toBe('renewals/enterprise-msa')
  })
})
