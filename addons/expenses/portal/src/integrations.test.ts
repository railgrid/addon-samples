import { describe, expect, it, vi } from 'vitest'
import { csvSafeCell } from './addon'
import { expensesAPI } from './api'
import {
  fetchCompanionApprovals,
  fetchCompanionVendors,
  matchApprovalsForReport,
  matchVendorForMerchant,
  publishWorksuiteDocumentWithSession,
} from './lib/railgridIntegrations'

describe('railgridIntegrations companion helpers', () => {
  it('degrades 401/403/404 gracefully without throwing', async () => {
    for (const status of [401, 403, 404, 405]) {
      const fetchMock = vi.fn(async () => new Response('nope', { status }))
      const approvals = await fetchCompanionApprovals({ cluster: 'ws-1', fetch: fetchMock })
      const vendors = await fetchCompanionVendors({ cluster: 'ws-1', fetch: fetchMock })
      expect(approvals.available).toBe(false)
      expect(approvals.items).toEqual([])
      expect(vendors.available).toBe(false)
      expect(vendors.items).toEqual([])
    }
  })

  it('matches companion approvals and vendors to expense reports and line items', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('approvalrequests')) {
        return new Response(
          JSON.stringify({
            items: [
              {
                metadata: { name: 'apr-q4-nyc-onsite' },
                spec: {
                  title: 'Q4 NYC Onsite Budget',
                  category: 'purchase',
                  state: 'approved',
                  priority: 'high',
                  requester: 'maya.lin@acme.dev',
                  team: 'Engineering',
                  amountCents: 136100,
                  currency: 'USD',
                  currentStageIndex: 1,
                },
                status: { slaBreached: false, stageCount: 2 },
              },
            ],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      return new Response(
        JSON.stringify({
          items: [
            {
              metadata: { name: 'linear' },
              spec: {
                displayName: 'Linear',
                slug: 'linear',
                domain: 'linear.app',
                category: 'devtools',
                status: 'active',
                riskTier: 'low',
                dpaSigned: true,
                ssoEnabled: true,
                annualSpendCents: 1200000,
              },
              status: { riskScore: 22, soc2Expired: false, soc2ExpiringSoon: false },
            },
          ],
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    })

    const approvals = await fetchCompanionApprovals({ cluster: 'ws-1', fetch: fetchMock })
    const vendors = await fetchCompanionVendors({ cluster: 'ws-1', fetch: fetchMock })
    expect(approvals.available).toBe(true)
    expect(vendors.available).toBe(true)

    const matchedA = matchApprovalsForReport(
      approvals.items,
      {
        metadata: { name: 'q4-nyc-onsite' },
        spec: { title: 'Q4 NYC Engineering Onsite', employeeEmail: 'maya.lin@acme.dev', department: 'Engineering' },
      },
      136100,
    )
    expect(matchedA).toHaveLength(1)
    expect(matchedA[0].name).toBe('apr-q4-nyc-onsite')

    const matchedV = matchVendorForMerchant(vendors.items, 'Linear Workspace Inc.')
    expect(matchedV?.riskTier).toBe('low')
    expect(matchedV?.riskScore).toBe(22)
  })

  it('publishes directly to virtual documentlibraries/default/create-document without pre-GET', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      expect(init?.method).toBe('POST')
      expect(String(input)).toContain('/documentlibraries/default/create-document')
      const body = JSON.parse(String(init?.body))
      expect(body).toHaveProperty('input')
      expect(body.input.title).toBe('Audit Packet')
      return new Response(
        JSON.stringify({ result: { document: { name: 'expense-audit-q4' } } }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    })

    const out = await publishWorksuiteDocumentWithSession(
      { cluster: 'ws-1', fetch: fetchMock },
      { name: 'expense-audit-q4', title: 'Audit Packet', markdown: '# Audit' },
    )
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(out.documentName).toBe('expense-audit-q4')
  })

  it('exposes integrations GET and publishAuditPacket POST verb in expensesAPI', async () => {
    const calls: Array<{ url: string; method: string; body: unknown }> = []
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({
        url: String(input),
        method: init?.method ?? 'GET',
        body: init?.body ? JSON.parse(String(init.body)) : undefined,
      })
      return new Response(JSON.stringify({ result: { available: false, previewMarkdown: '# Test' } }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })
    const api = expensesAPI({ cluster: 'ws-1', fetch: fetchMock })
    await api.integrations()
    await api.publishAuditPacket('q4-nyc-onsite', { title: 'Custom Audit' })
    expect(calls[0].method).toBe('GET')
    expect(calls[0].url).toContain('/integrations')
    expect(calls[1].method).toBe('POST')
    expect(calls[1].url).toContain('/expensereports/q4-nyc-onsite/publish-audit-packet')
    expect(calls[1].body).toEqual({ input: { title: 'Custom Audit' } })
  })

  it('guards CSV cells against formula injection', () => {
    expect(csvSafeCell('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(csvSafeCell('+1')).toBe("'+1")
    expect(csvSafeCell('-1')).toBe("'-1")
    expect(csvSafeCell('@cmd')).toBe("'@cmd")
    expect(csvSafeCell('  =evil')).toBe("'  =evil")
    expect(csvSafeCell('Normal Merchant')).toBe('Normal Merchant')
  })
})
