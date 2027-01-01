import { describe, expect, it } from 'vitest'
import { parseRoute, routePath } from './routes'

describe('routes', () => {
  it('parses overview, incidents, detail, and component/maintenance routes', () => {
    expect(parseRoute('')).toEqual({ page: 'overview' })
    expect(parseRoute('status')).toEqual({ page: 'overview' })
    expect(parseRoute('incidents')).toEqual({ page: 'incidents' })
    expect(parseRoute('incidents/api-outage')).toEqual({ page: 'incident-detail', name: 'api-outage' })
    expect(parseRoute('components')).toEqual({ page: 'components' })
    expect(parseRoute('components/api-gateway')).toEqual({ page: 'components', focusComponent: 'api-gateway' })
    expect(parseRoute('maintenance/pg-upgrade')).toEqual({ page: 'components', focusMaintenance: 'pg-upgrade' })
  })

  it('formats route paths matching main.go ResourceRoutes', () => {
    expect(routePath({ page: 'overview' })).toBe('status')
    expect(routePath({ page: 'incidents' })).toBe('incidents')
    expect(routePath({ page: 'incident-detail', name: 'api-outage' })).toBe('incidents/api-outage')
    expect(routePath({ page: 'components' })).toBe('components')
    expect(routePath({ page: 'components', focusComponent: 'api-gateway' })).toBe('components/api-gateway')
    expect(routePath({ page: 'components', focusMaintenance: 'pg-upgrade' })).toBe('maintenance/pg-upgrade')
  })
})
