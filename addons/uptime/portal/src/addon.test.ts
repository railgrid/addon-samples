import { describe, expect, it } from 'vitest'
import { elementTag, formatLatency, monitorTone, newAlertPolicy, newMaintenanceWindow, newMonitor, parseTags, sslBadgeTone } from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element or defaults to railgrid-addon-uptime', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-uptime-abc123' }))).toBe('railgrid-addon-uptime-abc123')
    expect(elementTag(null)).toBe('railgrid-addon-uptime')
  })
})

describe('domain helpers', () => {
  it('maps monitor state and SSL expiry tones', () => {
    expect(monitorTone('up')).toBe('success')
    expect(monitorTone('degraded')).toBe('warning')
    expect(monitorTone('down')).toBe('danger')
    expect(monitorTone('paused')).toBe('muted')
    expect(sslBadgeTone(5)).toBe('danger')
    expect(sslBadgeTone(14)).toBe('warning')
    expect(sslBadgeTone(60)).toBe('success')
    expect(formatLatency(0)).toBe('—')
    expect(formatLatency(42)).toBe('42 ms')
  })

  it('deduplicates tags from commas and newlines', () => {
    expect(parseTags('prod, edge\nprod, , tls ')).toEqual(['prod', 'edge', 'tls'])
  })

  it('builds valid KRM manifests', () => {
    const mon = newMonitor({
      name: 'api-gw',
      displayName: 'API Gateway',
      checkType: 'http',
      target: 'https://api.example.com/healthz',
      tags: ['prod'],
    })
    expect(mon.apiVersion).toBe('uptime.samples.railgrid.ai/v1alpha1')
    expect(mon.kind).toBe('UptimeMonitor')
    expect(mon.spec?.method).toBe('GET')
    expect(mon.spec?.expectedStatus).toBe(200)

    const pol = newAlertPolicy({
      name: 'critical',
      displayName: 'Critical',
      failureThreshold: 2,
      recoveryThreshold: 1,
      latencyBudgetMs: 250,
      severity: 'critical',
    })
    expect(pol.kind).toBe('AlertPolicy')

    const mw = newMaintenanceWindow({
      name: 'upgrade',
      displayName: 'Upgrade',
      startsAt: '2026-12-29T12:00:00Z',
      endsAt: '2026-12-29T14:00:00Z',
    })
    expect(mw.kind).toBe('MaintenanceWindow')
    expect(mw.spec?.status).toBe('scheduled')
  })
})
