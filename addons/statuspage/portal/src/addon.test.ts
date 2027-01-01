import { describe, expect, it } from 'vitest'
import {
  GROUP,
  NAME_PATTERN,
  VERSION,
  build90DayStrip,
  componentStatusLabel,
  componentStatusTone,
  elementTag,
  formatDuration,
  newMaintenanceWindow,
  newServiceComponent,
  newStatusIncident,
  slugifyName,
} from './addon'

describe('addon contract and helpers', () => {
  it('uses statuspage.samples.railgrid.ai/v1alpha1', () => {
    expect(GROUP).toBe('statuspage.samples.railgrid.ai')
    expect(VERSION).toBe('v1alpha1')
  })

  it('resolves custom element tag from script attribute or fallback', () => {
    expect(elementTag({ getAttribute: () => 'custom-sp-el' })).toBe('custom-sp-el')
    expect(elementTag({ getAttribute: () => '' })).toBe('railgrid-addon-statuspage')
    expect(elementTag(null)).toBe('railgrid-addon-statuspage')
  })

  it('builds 90-day strip with correct tones and empty slots', () => {
    const ref = new Date('2026-12-29T12:00:00Z')
    const strip = build90DayStrip(
      [
        { componentUID: 'u1', componentName: 'api', day: '2026-12-29', uptimePct: 100, downtimeMinutes: 0, incidentsCount: 0 },
        { componentUID: 'u1', componentName: 'api', day: '2026-12-28', uptimePct: 99.5, downtimeMinutes: 7, incidentsCount: 1 },
        { componentUID: 'u1', componentName: 'api', day: '2026-12-27', uptimePct: 96.0, downtimeMinutes: 58, incidentsCount: 2 },
      ],
      90,
      ref,
    )
    expect(strip).toHaveLength(90)
    expect(strip[89].tone).toBe('operational')
    expect(strip[88].tone).toBe('degraded')
    expect(strip[87].tone).toBe('outage')
    expect(strip[0].tone).toBe('empty')
  })

  it('formats durations, status labels, tones, and DNS slugs', () => {
    expect(formatDuration(0)).toBe('< 1m')
    expect(formatDuration(45)).toBe('45m')
    expect(formatDuration(120)).toBe('2h')
    expect(formatDuration(135)).toBe('2h 15m')
    expect(componentStatusLabel('partial_outage')).toBe('Partial Outage')
    expect(componentStatusTone('major_outage')).toBe('danger')
    expect(componentStatusTone('degraded')).toBe('warning')
    expect(componentStatusTone('operational')).toBe('success')
    expect(NAME_PATTERN.test(slugifyName('API Gateway (US-East)!'))).toBe(true)
  })

  it('constructs valid CR payloads', () => {
    const c = newServiceComponent({ name: 'api', displayName: 'API', group: 'Core' })
    expect(c.kind).toBe('ServiceComponent')
    expect(c.apiVersion).toBe(`${GROUP}/${VERSION}`)

    const i = newStatusIncident({ name: 'inc-1', title: 'Outage', impact: 'major' })
    expect(i.kind).toBe('StatusIncident')
    expect(i.spec?.status).toBe('investigating')

    const m = newMaintenanceWindow({
      name: 'mw-1',
      title: 'Upgrade',
      scheduledStart: '2026-12-30T00:00:00Z',
      scheduledEnd: '2026-12-30T02:00:00Z',
    })
    expect(m.kind).toBe('MaintenanceWindow')
    expect(m.spec?.status).toBe('scheduled')
  })
})
