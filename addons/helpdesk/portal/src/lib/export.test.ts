import { describe, expect, it } from 'vitest'
import {
  buildDraftWorkItemPayload,
  buildInboxCSV,
  buildMetricsCSV,
  csvEscape,
  draftWorkItemToYAML,
} from './export'

describe('csvEscape formula injection defense', () => {
  it('prefixes dangerous spreadsheet formula starters with single quote', () => {
    expect(csvEscape('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(csvEscape('+1+1')).toBe("'+1+1")
    expect(csvEscape('-2*3')).toBe("'-2*3")
    expect(csvEscape('@HYPERLINK("http://evil")')).toBe('"\'@HYPERLINK(""http://evil"")"')
    expect(csvEscape('\t=cmd')).toBe("'\t=cmd")
    expect(csvEscape('\r=cmd')).toBe('"\'\r=cmd"')
  })

  it('quotes commas, quotes, and newlines per RFC 4180', () => {
    expect(csvEscape('hello, "world"\nline2')).toBe('"hello, ""world""\nline2"')
    expect(csvEscape(null)).toBe('')
    expect(csvEscape(42)).toBe('42')
  })
})

describe('inbox and metrics CSV builders', () => {
  it('exports inbox rows with formula-safe escaping', () => {
    const csv = buildInboxCSV([
      {
        name: 'tkt-1',
        uid: 'u1',
        queueRef: 'platform-support',
        subject: '=CMD("calc")',
        requesterEmail: 'claire@northstar.dev',
        priority: 'urgent',
        status: 'open',
        slaBreached: true,
        messageCount: 2,
        tags: ['auth', 'oidc'],
        factoryWorkItem: 'hd-wi-1',
        createdAt: '2026-12-29T10:00:00Z',
      },
    ])
    expect(csv).toContain("'=CMD")
    expect(csv).toContain('auth; oidc')
    expect(csv).toContain('hd-wi-1')
    expect(csv.endsWith('\r\n')).toBe(true)
  })

  it('exports metrics summary and queue breakdown', () => {
    const csv = buildMetricsCSV({
      totalTickets: 4,
      openTickets: 2,
      pendingTickets: 1,
      resolvedTickets: 1,
      closedTickets: 0,
      breachedTickets: 1,
      slaBreachRate: 25,
      avgFirstResponseSeconds: 600,
      avgResolutionSeconds: 3600,
      ratedTickets: 2,
      avgCSAT: 4.5,
      byPriority: { urgent: 1, high: 1, normal: 1, low: 1 },
      byQueue: [
        { queueName: 'platform-support', displayName: 'Platform Eng', totalCount: 4, openCount: 3, breachedCount: 1, ratedCount: 2, avgCSAT: 4.5 },
      ],
    })
    expect(csv).toContain('75.0% compliant')
    expect(csv).toContain('Platform Eng (platform-support)')
  })
})

describe('Draft WorkItem remediation payload', () => {
  it('always emits state: Draft in both JSON object and YAML', () => {
    const payload = buildDraftWorkItemPayload(
      {
        name: 'tkt-prod-oidc',
        subject: 'OIDC loop',
        description: 'Redirect loop on callback',
        requesterEmail: 'claire@northstar.dev',
        queueRef: 'platform-support',
        priority: 'urgent',
      },
      { pipelineRef: 'railgrid-e7uwh0', acceptanceCriteria: ['Fix redirect cookie'] },
    )
    expect(payload.spec.state).toBe('Draft')
    const yaml = draftWorkItemToYAML(payload)
    expect(yaml).toContain('state: "Draft"')
    expect(yaml).not.toContain('state: "Active"')
    expect(yaml).toContain('Fix redirect cookie')
  })
})
