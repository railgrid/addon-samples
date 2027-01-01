import { describe, expect, it } from 'vitest'
import type { StatusIncident } from '../addon'
import {
  correlateHelpdeskTickets,
  correlateRunbooks,
  loadHelpdeskDirectory,
  loadRunbooksDirectory,
  type HelpdeskDirectory,
  type RunbooksDirectory,
} from './railgridIntegrations'

const sampleIncident: StatusIncident = {
  metadata: {
    name: 'webhook-delivery-delays',
    creationTimestamp: '2026-12-29T14:00:00Z',
  },
  spec: {
    title: 'Elevated webhook delivery latency',
    impact: 'major',
    status: 'monitoring',
    affectedComponents: ['webhooks-worker'],
    startedAt: '2026-12-29T14:00:00Z',
  },
}

describe('railgridIntegrations', () => {
  it('degrades cleanly on 404/403/network failures', async () => {
    const fetch404 = async () => new Response('missing', { status: 404 })
    const fetchThrow = async () => { throw new Error('offline') }
    const hd = await loadHelpdeskDirectory({ cluster: 'ws-1', fetch: fetch404 })
    const rb = await loadRunbooksDirectory({ cluster: 'ws-1', fetch: fetchThrow })
    expect(hd.available).toBe(false)
    expect(rb.available).toBe(false)
  })

  it('detects correlated helpdesk ticket spikes', () => {
    const dir: HelpdeskDirectory = {
      available: true,
      openCount: 3,
      urgentCount: 2,
      breachedCount: 1,
      tickets: [
        {
          name: 'tk-1',
          subject: 'Webhooks timing out for Acme',
          priority: 'urgent',
          status: 'open',
          requesterEmail: 'ops@acme.com',
          slaBreached: true,
          tags: ['webhooks'],
          createdAt: '2026-12-29T14:15:00Z',
        },
        {
          name: 'tk-2',
          subject: 'Delayed delivery callbacks',
          priority: 'high',
          status: 'open',
          requesterEmail: 'dev@beta.io',
          slaBreached: false,
          tags: [],
          createdAt: '2026-12-29T14:20:00Z',
        },
        {
          name: 'tk-unrelated',
          subject: 'Invoice PDF logo size',
          priority: 'low',
          status: 'resolved',
          requesterEmail: 'billing@old.io',
          slaBreached: false,
          tags: ['billing'],
          createdAt: '2026-11-01T10:00:00Z',
        },
      ],
    }
    const spike = correlateHelpdeskTickets(dir, sampleIncident)
    expect(spike.available).toBe(true)
    expect(spike.matchedCount).toBe(2)
    expect(spike.urgentCount).toBe(2)
    expect(spike.breachedCount).toBe(1)
    expect(spike.isSpike).toBe(true)
  })

  it('matches mitigation runbooks by component service and keywords', () => {
    const dir: RunbooksDirectory = {
      available: true,
      runbooks: [
        {
          name: 'drain-webhooks',
          title: 'Drain webhook retry queue',
          service: 'webhooks-worker',
          severity: 'sev1',
          category: 'incident',
          owner: 'sre',
          tags: ['webhooks'],
          stepCount: 5,
          executionCount: 12,
          successRateBps: 9200,
        },
        {
          name: 'rotate-cert',
          title: 'Rotate ingress TLS cert',
          service: 'api-gateway',
          severity: 'sev2',
          category: 'security',
          owner: 'sec',
          tags: ['tls'],
          stepCount: 3,
          executionCount: 4,
          successRateBps: 10000,
        },
      ],
    }
    const matched = correlateRunbooks(dir, sampleIncident)
    expect(matched.map(m => m.name)).toEqual(['drain-webhooks'])
  })
})
