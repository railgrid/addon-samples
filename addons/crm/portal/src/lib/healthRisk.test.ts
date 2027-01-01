import { describe, expect, it } from 'vitest'
import { computeHealthRiskBreakdown, toggleSelectAll, toggleSelection } from './healthRisk'

describe('computeHealthRiskBreakdown', () => {
  const now = new Date('2026-12-29T12:00:00Z')

  it('scores an active account with healthy pipeline and no SLA breaches as healthy', () => {
    const res = computeHealthRiskBreakdown({
      baseHealthScore: 88,
      lastActivityAt: '2026-12-26T12:00:00Z',
      deals: [
        { metadata: { name: 'd1' }, spec: { stage: 'negotiation' }, status: { daysInStage: 5 } },
      ],
      helpdeskAvailable: true,
      tickets: [
        { metadata: { name: 't1' }, spec: { status: 'open' }, status: { slaBreached: false } },
      ],
      now,
    })
    expect(res.level).toBe('healthy')
    expect(res.levelLabel).toBe('Healthy')
    expect(res.overallScore).toBe(98)
    expect(res.factors.every(f => f.status === 'good')).toBe(true)
  })

  it('penalizes stale pipeline, quiet activity, and Helpdesk SLA breaches', () => {
    const res = computeHealthRiskBreakdown({
      baseHealthScore: 72,
      lastActivityAt: '2026-11-10T12:00:00Z',
      deals: [
        { metadata: { name: 'd1' }, spec: { stage: 'proposal' }, status: { daysInStage: 25 } },
        { metadata: { name: 'd2' }, spec: { stage: 'negotiation' }, status: { daysInStage: 18 } },
      ],
      helpdeskAvailable: true,
      tickets: [
        { metadata: { name: 't1' }, spec: { status: 'open' }, status: { slaBreached: true } },
      ],
      now,
    })
    expect(res.level).toBe('at-risk')
    expect(res.levelLabel).toBe('Renewal Risk')
    expect(res.overallScore).toBe(22)
    expect(res.factors.find(f => f.id === 'activity-recency')?.status).toBe('risk')
    expect(res.factors.find(f => f.id === 'pipeline-velocity')?.status).toBe('risk')
    expect(res.factors.find(f => f.id === 'support-sla')?.status).toBe('risk')
  })

  it('treats Helpdesk cleanly as neutral when unavailable and ignores resolved tickets', () => {
    const res = computeHealthRiskBreakdown({
      baseHealthScore: 68,
      lastActivityAt: undefined,
      deals: [
        { metadata: { name: 'd1' }, spec: { stage: 'closed-won' }, status: { daysInStage: 90 } },
      ],
      helpdeskAvailable: false,
      tickets: [],
      now,
    })
    expect(res.level).toBe('watch')
    expect(res.overallScore).toBe(58)
    expect(res.factors.find(f => f.id === 'support-sla')?.status).toBe('neutral')
    expect(res.factors.find(f => f.id === 'pipeline-velocity')?.status).toBe('neutral')
  })

  it('ignores resolved SLA-breached tickets in active risk penalty', () => {
    const res = computeHealthRiskBreakdown({
      baseHealthScore: 80,
      lastActivityAt: '2026-12-28T12:00:00Z',
      deals: [],
      helpdeskAvailable: true,
      tickets: [
        { metadata: { name: 't-old' }, spec: { status: 'resolved' }, status: { slaBreached: true } },
      ],
      now,
    })
    expect(res.factors.find(f => f.id === 'support-sla')?.status).toBe('good')
    expect(res.factors.find(f => f.id === 'support-sla')?.detail).toBe('No open tickets')
  })
})

describe('bulk selection helpers', () => {
  it('toggles single items cleanly', () => {
    expect(toggleSelection([], 'a')).toEqual(['a'])
    expect(toggleSelection(['a', 'b'], 'a')).toEqual(['b'])
  })

  it('toggles all visible rows without clobbering off-filter selections', () => {
    expect(toggleSelectAll(['x'], ['a', 'b'])).toEqual(['x', 'a', 'b'])
    expect(toggleSelectAll(['x', 'a', 'b'], ['a', 'b'])).toEqual(['x'])
    expect(toggleSelectAll(['x', 'a'], ['a', 'b'])).toEqual(['x', 'a', 'b'])
  })
})
