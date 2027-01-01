import { describe, expect, it, vi } from 'vitest'
import { formatDayOffset, healthLabel, healthTone } from '../addon'
import { fetchSchedulerSlots, formatCurrencyCents, matchCRMAccount, publishWorksuiteDocWithUserSession, type CRMProbeResult } from './railgridIntegrations'

describe('onboarding helpers and CRM matching', () => {
  it('formats day offsets and health states', () => {
    expect(formatDayOffset(-5)).toBe('D-5')
    expect(formatDayOffset(0)).toBe('D0')
    expect(formatDayOffset(30)).toBe('D+30')
    expect(healthLabel('blocked')).toBe('Blocked')
    expect(healthTone('blocked')).toBe('danger')
    expect(healthLabel('at_risk')).toBe('At Risk')
    expect(healthTone('at_risk')).toBe('warning')
    expect(healthLabel('on_track')).toBe('On Track')
    expect(healthTone('on_track')).toBe('success')
  })

  it('matches CRM accounts by contact email, domain, or explicit ref', () => {
    const crm: CRMProbeResult = {
      available: true,
      accounts: [
        {
          metadata: { name: 'northstar-logistics' },
          spec: { displayName: 'Northstar Logistics', domain: 'northstar.example', arrCents: 18500000, tier: 'enterprise' },
        },
      ],
      contacts: [
        {
          metadata: { name: 'elena-ns' },
          spec: { accountRef: 'northstar-logistics', fullName: 'Elena Vance', email: 'platform@northstar.example', role: 'champion' },
        },
      ],
      deals: [
        {
          metadata: { name: 'ns-expansion' },
          spec: { accountRef: 'northstar-logistics', displayName: 'Enterprise Expansion', stage: 'negotiation', amountCents: 6500000, expectedCloseDate: '2027-01-31' },
        },
      ],
    }

    const match = matchCRMAccount(crm, { subjectEmail: 'platform@northstar.example' })
    expect(match).not.toBeNull()
    expect(match?.account.metadata.name).toBe('northstar-logistics')
    expect(match?.contacts).toHaveLength(1)
    expect(match?.totalOpenDealCents).toBe(6500000)
    expect(formatCurrencyCents(match?.account.spec?.arrCents)).toBe('$185k')
    expect(formatCurrencyCents(match?.totalOpenDealCents)).toBe('$65k')
  })

  it('queries scheduler slots using the date query parameter', async () => {
    const fetchSpy = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ result: { slots: [{ startsAt: '2027-01-05T15:00:00Z', endsAt: '2027-01-05T15:30:00Z' }] } }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    const slots = await fetchSchedulerSlots(
      { fetch: fetchSpy, cluster: 'ws-test' },
      'customer-kickoff',
      '2027-01-05',
      10,
      'UTC',
    )
    expect(slots).toHaveLength(1)
    const calledUrl = String(fetchSpy.mock.calls[0][0])
    expect(calledUrl).toContain('date=2027-01-05')
    expect(calledUrl).not.toContain('from=')
  })

  it('publishes Worksuite doc with user session and handles 403/404 gracefully', async () => {
    const okFetch = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ result: { document: { name: 'welcome-maya-1' } } }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    const okRes = await publishWorksuiteDocWithUserSession(
      { fetch: okFetch, cluster: 'ws-test' },
      { name: 'welcome-maya-1', title: '30-60-90 Plan', markdown: '# Hello' },
    )
    expect(okRes.ok).toBe(true)
    expect(okRes.documentRef).toBe('welcome-maya-1')
    expect(String(okFetch.mock.calls[0][0])).toContain('/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document')

    const denyFetch = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ error: { code: 'Forbidden', message: 'create-document: forbidden' } }), {
        status: 403,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    const denyRes = await publishWorksuiteDocWithUserSession(
      { fetch: denyFetch, cluster: 'ws-test' },
      { title: '30-60-90 Plan', markdown: '# Hello' },
    )
    expect(denyRes.ok).toBe(false)
    expect(denyRes.status).toBe(403)
    expect(denyRes.message).toContain('forbidden')
  })
})
