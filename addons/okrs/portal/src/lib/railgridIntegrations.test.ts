import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  fetchCompanionSignals,
  formatCompactCurrencyCents,
  publishWorksuiteDocWithSession,
  resetCompanionCache,
  signalHintForKR,
} from './railgridIntegrations'

function jsonResp(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('railgridIntegrations', () => {
  beforeEach(() => {
    resetCompanionCache()
  })

  it('probes CRM, Experiments, and Helpdesk when available', async () => {
    const fetchMock = vi.fn(async (url: string) => {
      if (url.includes('crm.samples.railgrid.ai')) {
        return jsonResp(200, {
          result: {
            wonRevenueCents: 24000000,
            weightedPipelineCents: 36215000,
            openPipelineCents: 67100000,
            openDealCount: 6,
            wonDealCount: 1,
            winRate: 50,
          },
        })
      }
      if (url.includes('experiments.samples.railgrid.ai')) {
        return jsonResp(200, {
          result: {
            runningExperiments: 2,
            concludedWinners: 1,
            significantResults: 2,
            totalExperiments: 4,
            srmAlerts: 1,
            experiments: [
              { name: 'onboarding-checklist', displayName: 'Onboarding Checklist', state: 'concluded', bestLiftPct: '+41.9%', significant: true },
            ],
          },
        })
      }
      return jsonResp(200, {
        result: {
          totalTickets: 7,
          openTickets: 2,
          breachedTickets: 1,
          slaBreachRate: 14.3,
          avgCSAT: 4.5,
          ratedTickets: 4,
        },
      })
    })
    const signals = await fetchCompanionSignals({ cluster: 'ws-1', fetch: fetchMock as never })
    expect(signals.crm.available).toBe(true)
    expect(signals.crm.wonRevenueCents).toBe(24000000)
    expect(signals.experiments.available).toBe(true)
    expect(signals.experiments.highlights[0].bestLiftPct).toBe('+41.9%')
    expect(signals.helpdesk.available).toBe(true)
    expect(signals.helpdesk.slaAttainmentPct).toBe(85.7)
    expect(signalHintForKR('Add $2.5M in net-new enterprise ARR', signals)).toContain('$240k won')
    expect(signalHintForKR('Raise Day-7 workspace activation', signals)).toContain('+41.9%')
    expect(signalHintForKR('Maintain CSAT > 4.6', signals)).toContain('85.7% SLA')
  })

  it('degrades cleanly on 403/404 without throwing', async () => {
    const fetchMock = vi.fn(async (url: string) => {
      if (url.includes('crm')) return jsonResp(403, { error: { message: 'forbidden' } })
      return jsonResp(404, { error: { message: 'not found' } })
    })
    const signals = await fetchCompanionSignals({ cluster: 'ws-2', fetch: fetchMock as never })
    expect(signals.crm.available).toBe(false)
    expect(signals.crm.reason).toBe('Access restricted')
    expect(signals.experiments.available).toBe(false)
    expect(signals.helpdesk.available).toBe(false)
  })

  it('publishes Worksuite doc directly to virtual default/create-document and handles 403/200', async () => {
    const fetch403 = vi.fn(async (url: string) => {
      expect(url).toContain('documentlibraries/default/create-document')
      return jsonResp(403, { error: { message: 'permission denied' } })
    })
    const failed = await publishWorksuiteDocWithSession(
      { cluster: 'ws-1', fetch: fetch403 as never },
      { title: 'Q1 QBR', markdown: '# Hello' },
    )
    expect(failed.ok).toBe(false)
    expect(failed.status).toBe(403)
    expect(failed.error).toContain('permission denied')

    const fetch200 = vi.fn(async () =>
      jsonResp(200, { result: { document: { name: 'okr-qbr-q1', title: 'Q1 QBR', uid: 'u1' } } }),
    )
    const ok = await publishWorksuiteDocWithSession(
      { cluster: 'ws-1', fetch: fetch200 as never },
      { title: 'Q1 QBR', markdown: '# Hello' },
    )
    expect(ok.ok).toBe(true)
    expect(ok.document?.name).toBe('okr-qbr-q1')
  })

  it('formats compact currency cents', () => {
    expect(formatCompactCurrencyCents(24000000)).toBe('$240k')
    expect(formatCompactCurrencyCents(250000000)).toBe('$2.50M')
    expect(formatCompactCurrencyCents(50000)).toBe('$500')
  })
})
