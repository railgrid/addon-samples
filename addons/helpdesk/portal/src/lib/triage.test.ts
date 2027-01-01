import { describe, expect, it } from 'vitest'
import {
  formatTrendTickLabel,
  linkedOpenIssues,
  requesterTicketHistory,
  shouldShowTrendTick,
  summarizeBulkResolveGuard,
} from './triage'
import type { InboxItem } from '../addon'

describe('trend X-axis label formatting', () => {
  it('shortens long ticket slugs cleanly by series density', () => {
    expect(formatTrendTickLabel('tkt-prod-oidc-loop', 3)).toBe('prod-oidc…')
    expect(formatTrendTickLabel('tkt-prod-oidc-loop', 7)).toBe('prod-o…')
    expect(formatTrendTickLabel('tkt-prod-oidc-loop', 14)).toBe('prod…')
    expect(formatTrendTickLabel('tkt-api', 7)).toBe('api')
  })

  it('thins tick labels for 9+ points while always keeping first and last', () => {
    for (let i = 0; i < 7; i++) {
      expect(shouldShowTrendTick(i, 7)).toBe(true)
    }
    const visible14 = Array.from({ length: 14 }, (_, i) => i).filter(i => shouldShowTrendTick(i, 14))
    expect(visible14[0]).toBe(0)
    expect(visible14[visible14.length - 1]).toBe(13)
    expect(visible14.length).toBeLessThanOrEqual(9)
  })
})

describe('open-issue resolve guard', () => {
  it('detects linked Factory and Planner issues on tickets', () => {
    expect(linkedOpenIssues({})).toEqual([])
    expect(linkedOpenIssues({ factoryWorkItem: 'hd-wi-1', plannerIssue: 'ENG-42' })).toEqual([
      'Factory hd-wi-1',
      'Planner ENG-42',
    ])
  })

  it('summarizes bulk selections with linked engineering issues', () => {
    const summary = summarizeBulkResolveGuard([
      { name: 'tkt-a' },
      { name: 'tkt-b', factoryWorkItem: 'hd-wi-b' },
      { name: 'tkt-c', plannerIssue: 'ENG-99' },
    ])
    expect(summary.total).toBe(3)
    expect(summary.ticketsWithLinks).toBe(2)
    expect(summary.links).toEqual(['tkt-b (Factory hd-wi-b)', 'tkt-c (Planner ENG-99)'])
  })
})

describe('requesterTicketHistory', () => {
  const mk = (name: string, email: string, status: InboxItem['status'], ts: string): InboxItem => ({
    name,
    uid: `uid-${name}`,
    queueRef: 'platform-support',
    subject: `Subject ${name}`,
    requesterEmail: email,
    priority: 'normal',
    status,
    slaBreached: false,
    messageCount: 1,
    createdAt: ts,
    lastMessageAt: ts,
  })

  it('matches case-insensitively, excludes current ticket, orders open then newest', () => {
    const items = [
      mk('tkt-cur', 'claire@northstar.dev', 'open', '2026-12-29T12:00:00Z'),
      mk('tkt-old-resolved', 'CLAIRE@northstar.dev', 'resolved', '2026-12-28T10:00:00Z'),
      mk('tkt-newer-open', 'claire@northstar.dev', 'pending', '2026-12-20T09:00:00Z'),
      mk('tkt-other-user', 'bob@acme.io', 'open', '2026-12-29T13:00:00Z'),
      mk('tkt-new-resolved', 'claire@northstar.dev', 'closed', '2026-12-29T11:00:00Z'),
    ]
    const history = requesterTicketHistory(items, items[0], 5)
    expect(history.map(t => t.name)).toEqual(['tkt-newer-open', 'tkt-new-resolved', 'tkt-old-resolved'])
    expect(requesterTicketHistory(items, { name: 'x', requesterEmail: '' })).toEqual([])
    expect(requesterTicketHistory(items, items[0], 2).map(t => t.name)).toEqual(['tkt-newer-open', 'tkt-new-resolved'])
  })
})
