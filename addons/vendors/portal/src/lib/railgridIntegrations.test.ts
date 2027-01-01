import { describe, expect, it, vi } from 'vitest'
import {
  fetchCompanionIntegrations,
  matchContractsToVendor,
  matchExpensesToVendor,
  publishVendorsViewState,
  publishWorksuiteDocDirect,
} from './railgridIntegrations'

describe('railgridIntegrations', () => {
  it('matches contracts and expenses to vendors accurately', () => {
    const vendor = {
      metadata: { name: 'snowflake-cloud' },
      spec: { displayName: 'Snowflake', domain: 'snowflake.com', department: 'Data Platform' },
    }
    const contracts = matchContractsToVendor(vendor, [
      { name: 'agr-sf', title: 'Snowflake Enterprise MSA', counterparty: 'Snowflake Inc.', category: 'Vendor', state: 'signed', valueCents: 18400000, currency: 'USD', autoRenew: true, renewalRisk: 'upcoming', chainValid: true },
      { name: 'agr-other', title: 'Zoom Renewal', counterparty: 'Zoom', category: 'Vendor', state: 'signed', valueCents: 1200000, currency: 'USD', autoRenew: false, renewalRisk: 'none', chainValid: true },
    ])
    expect(contracts.map(c => c.name)).toEqual(['agr-sf'])

    const expenses = matchExpensesToVendor(vendor, [
      { name: 'exp-1', title: 'Warehouse Summit Travel', employeeEmail: 'ada@acme.io', department: 'Data Platform', state: 'approved', totalCents: 145000, currency: 'USD', policyViolationCount: 0 },
      { name: 'exp-2', title: 'Sales Dinner', employeeEmail: 'bob@acme.io', department: 'Sales', state: 'submitted', totalCents: 35000, currency: 'USD', policyViolationCount: 1 },
    ])
    expect(expenses.map(e => e.name)).toEqual(['exp-1'])
  })

  it('degrades companion lists cleanly on 403/404', async () => {
    const fetchMock = vi.fn(async (url: string) => {
      if (url.includes('agreements')) return new Response('not found', { status: 404 })
      return new Response('forbidden', { status: 403 })
    })
    const out = await fetchCompanionIntegrations({ cluster: 'ws-1', fetch: fetchMock as any })
    expect(out.contracts.available).toBe(false)
    expect(out.contracts.reason).toBe('not bound in this workspace')
    expect(out.expenses.available).toBe(false)
    expect(out.expenses.reason).toBe('permission denied')
  })

  it('calls virtual documentlibraries/default/create-document directly for session fallback', async () => {
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      expect(url).toBe('/clusters/ws-1/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document')
      expect(init?.method).toBe('POST')
      return new Response(
        JSON.stringify({ result: { document: { name: 'memo-1', title: 'Risk Memo' } } }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    })
    const out = await publishWorksuiteDocDirect({ cluster: 'ws-1', fetch: fetchMock as any }, 'default', {
      name: 'memo-1',
      title: 'Risk Memo',
      markdown: '# Memo',
    })
    expect(out).toEqual({ ok: true, docName: 'memo-1', title: 'Risk Memo' })
  })

  it('gates skillTags on ctx.viewStateSkillTags', () => {
    const publishViewState = vi.fn()
    publishVendorsViewState({ publishViewState, viewStateSkillTags: false } as any, 'registry')
    expect(publishViewState).toHaveBeenLastCalledWith({ mode: 'registry' })

    publishVendorsViewState({ publishViewState, viewStateSkillTags: true } as any, 'spend-analytics', { tab: 'radar' })
    expect(publishViewState).toHaveBeenLastCalledWith({
      mode: 'spend-analytics',
      tab: 'radar',
      skillTags: ['vendors', 'security'],
    })
  })
})
