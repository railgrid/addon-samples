import { describe, expect, it } from 'vitest'
import { parseRoute, routePath } from './routes'

describe('routes', () => {
  it('parses catalog, focused runbook, execution, and history routes', () => {
    expect(parseRoute('')).toEqual({ page: 'catalog' })
    expect(parseRoute('runbooks')).toEqual({ page: 'catalog' })
    expect(parseRoute('runbooks/pg-failover')).toEqual({ page: 'catalog', runbook: 'pg-failover' })
    expect(parseRoute('executions/pg-failover-a1b2')).toEqual({ page: 'execution', name: 'pg-failover-a1b2' })
    expect(parseRoute('history')).toEqual({ page: 'history' })
  })

  it('formats route paths cleanly', () => {
    expect(routePath({ page: 'catalog' })).toBe('runbooks')
    expect(routePath({ page: 'catalog', runbook: 'pg-failover' })).toBe('runbooks/pg-failover')
    expect(routePath({ page: 'execution', name: 'pg-failover-a1b2' })).toBe('executions/pg-failover-a1b2')
    expect(routePath({ page: 'history' })).toBe('history')
  })
})
