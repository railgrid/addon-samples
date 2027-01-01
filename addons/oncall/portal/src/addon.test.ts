import { describe, expect, it } from 'vitest'
import {
  connectionStatus,
  demoConnection,
  demoIncidents,
  elementTag,
  incidentPhase,
  parseServiceIDs,
  type Incident,
  type OnCallConnection,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses the console attribute or falls back to BUILD_NAME', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-oncall-abc' }))).toBe('railgrid-addon-oncall-abc')
    expect(elementTag(null)).toBe('railgrid-addon-oncall')
  })
})

describe('status helpers', () => {
  it('defaults empty incident phase to Triggered', () => {
    const inc: Incident = { metadata: { name: 'i1' } }
    expect(incidentPhase(inc)).toBe('Triggered')
    expect(incidentPhase({ metadata: { name: 'i2' }, status: { phase: 'Resolved' } })).toBe('Resolved')
  })

  it('derives connection status from Ready condition', () => {
    const conn = (ready?: string): OnCallConnection => ({
      metadata: { name: 'c' },
      status: { conditions: ready ? [{ type: 'Ready', status: ready }] : [] },
    })
    expect(connectionStatus(conn('True'))).toBe('Ready')
    expect(connectionStatus(conn('False'))).toBe('Failed')
    expect(connectionStatus(conn())).toBe('Pending')
  })
})

describe('builders', () => {
  it('creates a valid demo mock connection and incidents', () => {
    const conn = demoConnection()
    expect(conn.apiVersion).toBe('oncall.samples.railgrid.ai/v1alpha1')
    expect(conn.kind).toBe('OnCallConnection')
    expect(conn.spec?.provider).toBe('mock')

    const demos = demoIncidents(conn.metadata.name)
    expect(demos.length).toBe(4)
    expect(demos.map(i => i.spec?.severity)).toEqual(['sev1', 'sev2', 'sev3', 'sev4'])
  })

  it('parses unique service IDs', () => {
    expect(parseServiceIDs('checkout-api, orders-db\ncheckout-api ,, ')).toEqual(['checkout-api', 'orders-db'])
  })
})
