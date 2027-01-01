import { beforeEach, describe, expect, it } from 'vitest'
import {
  clearCrmProbeCache,
  formatArrCompact,
  logMeetingToCrm,
  matchCrmGuest,
  probeCrmDirectory,
  publishWorksuiteDocWithSession,
} from './railgridIntegrations'

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

describe('railgridIntegrations CRM probe', () => {
  beforeEach(() => {
    clearCrmProbeCache()
  })

  it('matches guests by exact contact email first, then corporate domain', async () => {
    const fetch = async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/accounts')) {
        return json({
          items: [
            {
              metadata: { name: 'northstar' },
              spec: { displayName: 'Northstar Labs', domain: 'northstar.dev', tier: 'enterprise', arrCents: 18500000 },
              status: { dealCount: 2, openPipelineCents: 9000000 },
            },
          ],
        })
      }
      if (url.includes('/contacts')) {
        return json({
          items: [
            {
              metadata: { name: 'elena' },
              spec: { displayName: 'Elena Alvarez', email: 'elena@northstar.dev', role: 'champion', accountRef: 'northstar' },
            },
          ],
        })
      }
      return json({ items: [] })
    }

    const dir = await probeCrmDirectory({ fetch, cluster: 'ws-crm-ok' })
    expect(dir.available).toBe(true)

    const exact = matchCrmGuest(dir, 'ELENA@northstar.dev')
    expect(exact?.matchedBy).toBe('email')
    expect(exact?.accountDisplayName).toBe('Northstar Labs')
    expect(exact?.contactName).toBe('Elena Alvarez')

    const byDom = matchCrmGuest(dir, 'cto@northstar.dev')
    expect(byDom?.matchedBy).toBe('domain')
    expect(byDom?.accountName).toBe('northstar')

    expect(matchCrmGuest(dir, 'person@gmail.com')).toBeNull()
    expect(formatArrCompact(18500000)).toBe('$185k ARR')
  })

  it('degrades gracefully when addon-crm is absent (404)', async () => {
    const fetch = async () => json({ message: 'no matches for kind accounts' }, 404)
    const dir = await probeCrmDirectory({ fetch, cluster: 'ws-no-crm' })
    expect(dir.available).toBe(false)
    expect(matchCrmGuest(dir, 'elena@northstar.dev')).toBeNull()
  })

  it('posts meeting activity to crm accounts/log-activity', async () => {
    let seenUrl = ''
    let seenBody = ''
    const fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
      seenUrl = String(input)
      seenBody = String(init?.body ?? '')
      return json({ result: { activity: { id: 'act_1' } } })
    }
    await logMeetingToCrm(
      { fetch, cluster: 'ws-1' },
      { accountName: 'northstar', subject: 'Discovery Call', body: 'Notes', occurredAt: '2027-01-04T17:00:00Z' },
    )
    expect(seenUrl).toBe('/clusters/ws-1/apis/crm.samples.railgrid.ai/v1alpha1/accounts/northstar/log-activity')
    expect(JSON.parse(seenBody)).toEqual({
      input: {
        activityType: 'meeting',
        subject: 'Discovery Call',
        body: 'Notes',
        occurredAt: '2027-01-04T17:00:00Z',
      },
    })
  })

  it('publishes Worksuite doc via user session and reports 403/404 gracefully', async () => {
    const okFetch = async (input: RequestInfo | URL, init?: RequestInit) => {
      expect(String(input)).toBe('/clusters/ws-1/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document')
      const body = JSON.parse(String(init?.body))
      expect(body.input.title).toBe('Meeting Notes')
      return json({ result: { document: { name: 'notes-123' } } })
    }
    const okRes = await publishWorksuiteDocWithSession(
      { fetch: okFetch, cluster: 'ws-1' },
      { title: 'Meeting Notes', markdown: '# Notes' },
    )
    expect(okRes.ok).toBe(true)
    expect(okRes.documentName).toBe('notes-123')

    const deniedFetch = async () => json({ message: 'forbidden' }, 403)
    const deniedRes = await publishWorksuiteDocWithSession(
      { fetch: deniedFetch, cluster: 'ws-1' },
      { title: 'Meeting Notes', markdown: '# Notes' },
    )
    expect(deniedRes.ok).toBe(false)
    expect(deniedRes.status).toBe(403)
    expect(deniedRes.error).toContain('forbidden')
  })
})
