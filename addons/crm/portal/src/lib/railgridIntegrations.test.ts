import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  clearCompanionCache,
  companionClient,
  emailDomain,
  matchBookingsForEmails,
  matchJourneysForRecord,
  matchTicketsForAccount,
  publishWorksuiteDocWithSession,
} from './railgridIntegrations'

afterEach(() => {
  clearCompanionCache()
})

describe('railgridIntegrations matching helpers', () => {
  it('extracts normalized email domains', () => {
    expect(emailDomain('Maya.Patel@AcmeCloud.io')).toBe('acmecloud.io')
    expect(emailDomain('invalid')).toBe('')
    expect(emailDomain(undefined)).toBe('')
  })

  it('matches active Scheduler bookings by contact emails', () => {
    const bookings = [
      { id: 'b2', eventTypeName: 'demo', guestName: 'Maya', guestEmail: 'maya@acme.io', startsAt: '2026-12-30T15:00:00Z', endsAt: '2026-12-30T15:30:00Z', status: 'confirmed' },
      { id: 'b1', eventTypeName: 'intro', guestName: 'David', guestEmail: 'dkim@acme.io', startsAt: '2026-12-29T10:00:00Z', endsAt: '2026-12-29T10:30:00Z', status: 'confirmed' },
      { id: 'b3', eventTypeName: 'intro', guestName: 'Maya', guestEmail: 'maya@acme.io', startsAt: '2026-12-28T10:00:00Z', endsAt: '2026-12-28T10:30:00Z', status: 'cancelled' },
      { id: 'b4', eventTypeName: 'intro', guestName: 'Other', guestEmail: 'other@beta.io', startsAt: '2026-12-29T12:00:00Z', endsAt: '2026-12-29T12:30:00Z', status: 'confirmed' },
    ]
    const matched = matchBookingsForEmails(bookings, ['MAYA@acme.io', 'dkim@acme.io'])
    expect(matched.map(b => b.id)).toEqual(['b1', 'b2'])
  })

  it('matches Helpdesk tickets by account domain or contact email', () => {
    const tickets = [
      { metadata: { name: 't1' }, spec: { requesterEmail: 'ops@acmecloud.io', subject: 'SSO config' } },
      { metadata: { name: 't2' }, spec: { requesterEmail: 'maya@partner.io', subject: 'Billing' } },
      { metadata: { name: 't3' }, spec: { requesterEmail: 'stranger@other.com', subject: 'Unrelated' } },
    ]
    const matched = matchTicketsForAccount(tickets, 'https://acmecloud.io/about', ['maya@partner.io'])
    expect(matched.map(t => t.metadata.name)).toEqual(['t1', 't2'])
  })

  it('matches Onboarding journeys by email or record name hints', () => {
    const journeys = [
      { metadata: { name: 'j1' }, spec: { subjectName: 'Acme Cloud Systems', subjectEmail: 'ops@acme.io' } },
      { metadata: { name: 'j2' }, spec: { subjectName: 'Beta Team', notes: 'From deal acme-global-expansion' } },
      { metadata: { name: 'j3' }, spec: { subjectName: 'Gamma LLC', subjectEmail: 'g@gamma.io' } },
    ]
    const matched = matchJourneysForRecord(journeys, ['Acme Cloud', 'acme-global-expansion'], ['nobody@acme.io'])
    expect(matched.map(j => j.metadata.name)).toEqual(['j1', 'j2'])
  })

  it('caches 404 responses as unavailable without throwing', async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ message: 'Not Found' }), { status: 404 }))
    const client = companionClient({ cluster: 'ws-test', fetch: fetchMock })
    const first = await client.listHelpdeskTickets()
    const second = await client.listHelpdeskTickets()
    expect(first).toEqual({ available: false, items: [] })
    expect(second).toEqual({ available: false, items: [] })
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('publishes Worksuite docs with the user browser session and handles 403/404 honestly', async () => {
    const okFetch = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ result: { document: { name: 'deal-brief-1', title: 'Deal Brief: Acme' } } }), { status: 200 }),
    )
    const ok = await publishWorksuiteDocWithSession(
      { cluster: 'ws-live', fetch: okFetch },
      { library: 'default', title: 'Deal Brief: Acme', markdown: '# Acme' },
    )
    expect(ok.ok).toBe(true)
    expect(ok.document?.name).toBe('deal-brief-1')
    expect(String(okFetch.mock.calls[0][0])).toContain('/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document')

    const deniedFetch = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ error: { code: 'Forbidden', message: 'create-document: forbidden' } }), { status: 403 }),
    )
    const denied = await publishWorksuiteDocWithSession(
      { cluster: 'ws-live', fetch: deniedFetch },
      { title: 'QBR', markdown: '# QBR' },
    )
    expect(denied.ok).toBe(false)
    expect(denied.status).toBe(403)
    expect(denied.error).toContain('forbidden')

    const missingFetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ message: 'Not Found' }), { status: 404 }))
    const missing = await publishWorksuiteDocWithSession(
      { cluster: 'ws-live', fetch: missingFetch },
      { title: 'QBR', markdown: '# QBR' },
    )
    expect(missing.ok).toBe(false)
    expect(missing.status).toBe(404)
  })

  it('works with live companion CRD shapes for Scheduler, Onboarding, and Helpdesk', async () => {
    const fetchMock = vi.fn(async (url: RequestInfo | URL) => {
      const u = String(url)
      if (u.includes('/scheduler.samples.railgrid.ai/v1alpha1/eventtypes')) {
        return new Response(JSON.stringify({ items: [{ metadata: { name: 'discovery-30' }, spec: { title: 'Discovery 30m', durationMinutes: 30, active: true } }] }), { status: 200 })
      }
      if (u.includes('/scheduler.samples.railgrid.ai/v1alpha1/bookings')) {
        return new Response(JSON.stringify({ result: { bookings: [{ id: 'bk-live-1', eventTypeName: 'discovery-30', guestName: 'Claire Vance', guestEmail: 'claire@northstar.dev', startsAt: '2027-01-04T17:00:00Z', endsAt: '2027-01-04T17:30:00Z', status: 'confirmed' }] } }), { status: 200 })
      }
      if (u.includes('/onboarding.samples.railgrid.ai/v1alpha1/onboardingplans')) {
        return new Response(JSON.stringify({ items: [{ metadata: { name: 'enterprise-customer-launch' }, spec: { displayName: 'Enterprise Customer Launch', kind: 'customer', durationDays: 30 } }] }), { status: 200 })
      }
      if (u.includes('/helpdesk.samples.railgrid.ai/v1alpha1/tickets')) {
        return new Response(JSON.stringify({ items: [{ metadata: { name: 'tkt-prod-oidc-loop' }, spec: { subject: 'OIDC login loop', requesterEmail: 'claire@northstar.dev', priority: 'urgent', status: 'open' }, status: { slaBreached: true } }] }), { status: 200 })
      }
      return new Response(JSON.stringify({ items: [] }), { status: 200 })
    })
    const client = companionClient({ cluster: 'ws-live', fetch: fetchMock })
    const [ets, bks, plans, tickets] = await Promise.all([
      client.listEventTypes(),
      client.listBookings(50),
      client.listOnboardingPlans(),
      client.listHelpdeskTickets(),
    ])
    expect(ets.available && ets.items[0].metadata.name === 'discovery-30').toBe(true)
    expect(bks.available && matchBookingsForEmails(bks.bookings, ['claire@northstar.dev']).length === 1).toBe(true)
    expect(plans.available && plans.items[0].spec?.kind === 'customer').toBe(true)
    expect(tickets.available && matchTicketsForAccount(tickets.items, 'northstar.dev', []).length === 1).toBe(true)
  })
})
