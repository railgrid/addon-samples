import { describe, expect, it } from 'vitest'
import { buildComponentsCSV, buildIncidentsCSV, buildMaintenancesCSV, csvEscape } from './export'
import type { MaintenanceWindow, ServiceComponent, StatusIncident } from '../addon'

describe('csvEscape', () => {
  it('neutralizes formula-injection prefixes and leading whitespace', () => {
    expect(csvEscape('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(csvEscape('+cmd')).toBe("'+cmd")
    expect(csvEscape('-1+2')).toBe("'-1+2")
    expect(csvEscape('@alert')).toBe("'@alert")
    expect(csvEscape('\tcmd')).toBe("'\tcmd")
    expect(csvEscape('  =HYPERLINK("x")')).toBe(`"'  =HYPERLINK(""x"")"`)
    expect(csvEscape('\r=1')).toBe(`"'\r=1"`)
    expect(csvEscape('\n+1')).toBe(`"'\n+1"`)
  })

  it('escapes RFC 4180 quotes, commas, and newlines', () => {
    expect(csvEscape('normal')).toBe('normal')
    expect(csvEscape('a, "b"')).toBe('"a, ""b"""')
    expect(csvEscape(null)).toBe('')
    expect(csvEscape(undefined)).toBe('')
  })
})

describe('domain CSV builders', () => {
  it('exports incidents with formula-safe escaping', () => {
    const inc: StatusIncident = {
      metadata: {
        name: 'api-outage',
        annotations: {
          'statuspage.samples.railgrid.ai/postmortem-doc': 'pm-api-1',
          'statuspage.samples.railgrid.ai/factory-workitem': 'sp-wi-1',
        },
      },
      spec: {
        title: '=evil title',
        impact: 'major',
        status: 'resolved',
        affectedComponents: ['api-gateway', 'auth-sso'],
      },
      status: { updateCount: 3, durationMinutes: 25 },
    }
    const csv = buildIncidentsCSV([inc])
    expect(csv).toContain("'=evil title")
    expect(csv).toContain('api-gateway; auth-sso')
    expect(csv).toContain('pm-api-1')
    expect(csv).toContain('sp-wi-1')
  })

  it('exports components and maintenances', () => {
    const comp: ServiceComponent = {
      metadata: {
        name: 'api-gateway',
        annotations: {
          'statuspage.samples.railgrid.ai/edge-cluster': 'prod-us-east',
        },
      },
      spec: { displayName: 'API Gateway', group: 'Core', status: 'operational' },
      status: { uptime30d: '99.980%', uptime90d: '99.950%' },
    }
    const mw: MaintenanceWindow = {
      metadata: { name: 'pg-patch' },
      spec: {
        title: 'PG Patch',
        status: 'scheduled',
        scheduledStart: '2026-12-30T01:00:00Z',
        scheduledEnd: '2026-12-30T02:00:00Z',
        affectedComponents: ['postgres-primary'],
      },
    }
    expect(buildComponentsCSV([comp])).toContain('prod-us-east')
    expect(buildMaintenancesCSV([mw])).toContain('postgres-primary')
  })
})
