import { describe, expect, it, vi } from 'vitest'
import type { MonitorSummary } from '../addon'
import {
  buildCSV,
  correlateRunbooks,
  correlateStatusIncidents,
  csvCell,
  publishWorksuiteDocumentWithSession,
  type RunbooksDirectory,
  type StatuspageDirectory,
} from './railgridIntegrations'

describe('csvCell & buildCSV (formula-safe RFC 4180)', () => {
  it('prefixes formula-triggering values including leading whitespace and tabs/newlines', () => {
    expect(csvCell('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(csvCell('+1+2')).toBe("'+1+2")
    expect(csvCell('-cmd')).toBe("'-cmd")
    expect(csvCell('@evil')).toBe("'@evil")
    expect(csvCell('\tformula')).toBe("'\tformula")
    expect(csvCell('  =1+1')).toBe("'  =1+1")
    expect(csvCell('\r=1+1')).toBe('"\'\r=1+1"')
    expect(csvCell('\n=1+1')).toBe('"\'\n=1+1"')
  })

  it('escapes commas and double quotes with RFC 4180 CRLF lines', () => {
    expect(csvCell('hello, "world"')).toBe('"hello, ""world"""')
    expect(buildCSV(['name', 'note'], [['api', '=BAD,1']])).toBe('name,note\r\napi,"\'=BAD,1"\r\n')
  })
})

describe('companion correlation', () => {
  const monitor: MonitorSummary = {
    name: 'checkout-http',
    uid: 'u1',
    displayName: 'Checkout Service',
    checkType: 'http',
    target: 'https://checkout.example.com/ready',
    region: 'eu-central-1',
    paused: false,
    tags: ['payments', 'checkout'],
    state: 'degraded',
    uptime24h: '99.10%',
    uptime30d: '99.50%',
    p50LatencyMs: 90,
    p95LatencyMs: 310,
    p99LatencyMs: 420,
    lastStatusCode: 200,
    consecutiveFailures: 0,
    acknowledged: false,
    inMaintenance: false,
    recentChecks: ['up', 'degraded'],
  }

  it('matches active Statuspage incidents before resolved ones', () => {
    const dir: StatuspageDirectory = {
      available: true,
      activeCount: 1,
      incidents: [
        { name: 'old-checkout', title: 'Past checkout blip', impact: 'minor', status: 'resolved', affectedComponents: ['checkout'], startedAt: '2026-12-20T00:00:00Z' },
        { name: 'pay-outage', title: 'Payments latency spike', impact: 'major', status: 'investigating', affectedComponents: ['payments'], startedAt: '2026-12-29T10:00:00Z' },
        { name: 'unrelated', title: 'Docs typo', impact: 'none', status: 'open', affectedComponents: ['docs'], startedAt: '2026-12-29T11:00:00Z' },
      ],
    }
    const matched = correlateStatusIncidents(dir, monitor)
    expect(matched.map(i => i.name)).toEqual(['pay-outage', 'old-checkout'])
  })

  it('scores Runbooks matching monitor service and tags highest', () => {
    const dir: RunbooksDirectory = {
      available: true,
      runbooks: [
        { name: 'rb-payments', title: 'Recover payments queue', service: 'payments', severity: 'sev1', category: 'incident', owner: 'sre', tags: [], stepCount: 4, executionCount: 2, successRateBps: 10000 },
        { name: 'rb-checkout', title: 'Checkout latency triage', service: 'checkout', severity: 'sev2', category: 'latency', owner: 'sre', tags: ['payments'], stepCount: 6, executionCount: 5, successRateBps: 9500 },
        { name: 'rb-other', title: 'DNS migration', service: 'dns', severity: 'sev3', category: 'ops', owner: 'net', tags: [], stepCount: 3, executionCount: 1, successRateBps: 10000 },
      ],
    }
    const matched = correlateRunbooks(dir, monitor)
    expect(matched.map(r => r.name)).toEqual(['rb-checkout', 'rb-payments'])
  })
})

describe('publishWorksuiteDocumentWithSession', () => {
  it('POSTs directly to virtual documentlibraries/default/create-document without pre-GET', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      expect(String(input)).toContain('/documentlibraries/default/create-document')
      expect(init?.method).toBe('POST')
      const body = JSON.parse(String(init?.body))
      expect(body.input.title).toBe('SLA Report')
      return new Response(JSON.stringify({ result: { document: { name: 'sla-doc-1', title: 'SLA Report' } } }), { status: 200 })
    })
    const res = await publishWorksuiteDocumentWithSession(
      { cluster: 'ws-alpha', fetch: fetchMock as typeof fetch },
      { library: 'default', name: 'sla-doc-1', title: 'SLA Report', markdown: '# SLA' },
    )
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(res).toEqual({ document: 'sla-doc-1', title: 'SLA Report', library: 'default' })
  })
})
