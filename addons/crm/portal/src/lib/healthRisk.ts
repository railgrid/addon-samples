import { isRottenDeal, type Deal, type DealStage } from '../addon'
import type { HelpdeskTicket } from './railgridIntegrations'

export type RiskStatus = 'good' | 'warn' | 'risk' | 'neutral'

export interface HealthRiskFactor {
  id: 'base-health' | 'activity-recency' | 'pipeline-velocity' | 'support-sla'
  label: string
  status: RiskStatus
  detail: string
  impact: number
}

export interface HealthRiskBreakdown {
  overallScore: number
  level: 'healthy' | 'watch' | 'at-risk'
  levelLabel: string
  factors: HealthRiskFactor[]
}

export interface HealthRiskInput {
  baseHealthScore?: number
  lastActivityAt?: string
  deals: Deal[]
  helpdeskAvailable: boolean
  tickets: HelpdeskTicket[]
  now?: Date
}

function daysBetween(iso: string | undefined, now: Date): number | null {
  if (!iso) return null
  const ms = Date.parse(iso)
  if (!Number.isFinite(ms)) return null
  return Math.max(0, Math.floor((now.getTime() - ms) / (24 * 60 * 60 * 1000)))
}

export function computeHealthRiskBreakdown(input: HealthRiskInput): HealthRiskBreakdown {
  const now = input.now ?? new Date()
  const base = Math.min(100, Math.max(0, Math.round(input.baseHealthScore ?? 80)))
  const factors: HealthRiskFactor[] = []
  let score = base

  // 1. Account baseline health score
  factors.push({
    id: 'base-health',
    label: 'Account health score',
    status: base >= 75 ? 'good' : base >= 50 ? 'warn' : 'risk',
    detail: `${base}/100 recorded score`,
    impact: 0,
  })

  // 2. Activity recency
  const ageDays = daysBetween(input.lastActivityAt, now)
  if (ageDays === null) {
    score -= 10
    factors.push({
      id: 'activity-recency',
      label: 'Activity recency',
      status: 'warn',
      detail: 'No logged activities yet',
      impact: -10,
    })
  } else if (ageDays <= 14) {
    score += 5
    factors.push({
      id: 'activity-recency',
      label: 'Activity recency',
      status: 'good',
      detail: ageDays === 0 ? 'Active today' : `Last touch ${ageDays}d ago`,
      impact: 5,
    })
  } else if (ageDays <= 30) {
    score -= 5
    factors.push({
      id: 'activity-recency',
      label: 'Activity recency',
      status: 'warn',
      detail: `Quiet for ${ageDays}d`,
      impact: -5,
    })
  } else {
    score -= 15
    factors.push({
      id: 'activity-recency',
      label: 'Activity recency',
      status: 'risk',
      detail: `No activity for ${ageDays}d`,
      impact: -15,
    })
  }

  // 3. Open pipeline velocity & stale deals
  const openDeals = input.deals.filter(
    d => d.spec?.stage !== 'closed-won' && d.spec?.stage !== 'closed-lost',
  )
  const staleDeals = openDeals.filter(d =>
    isRottenDeal({
      stage: (d.spec?.stage ?? 'lead') as DealStage,
      daysInStage: d.status?.daysInStage ?? 0,
    }),
  )
  if (!openDeals.length) {
    factors.push({
      id: 'pipeline-velocity',
      label: 'Pipeline velocity',
      status: 'neutral',
      detail: 'No open opportunities',
      impact: 0,
    })
  } else if (staleDeals.length === 0) {
    score += 5
    factors.push({
      id: 'pipeline-velocity',
      label: 'Pipeline velocity',
      status: 'good',
      detail: `${openDeals.length} active ${openDeals.length === 1 ? 'deal' : 'deals'} on pace`,
      impact: 5,
    })
  } else {
    const penalty = Math.min(20, staleDeals.length * 10)
    score -= penalty
    factors.push({
      id: 'pipeline-velocity',
      label: 'Pipeline velocity',
      status: staleDeals.length >= 2 ? 'risk' : 'warn',
      detail: `${staleDeals.length} of ${openDeals.length} open ${openDeals.length === 1 ? 'deal' : 'deals'} stale`,
      impact: -penalty,
    })
  }

  // 4. Live Helpdesk support & SLA breaches
  if (!input.helpdeskAvailable) {
    factors.push({
      id: 'support-sla',
      label: 'Support & SLA',
      status: 'neutral',
      detail: 'Helpdesk not connected in workspace',
      impact: 0,
    })
  } else {
    const openTickets = input.tickets.filter(
      t => t.spec?.status !== 'resolved' && t.spec?.status !== 'closed',
    )
    const breached = openTickets.filter(t => !!t.status?.slaBreached)
    if (breached.length > 0) {
      const penalty = Math.min(25, breached.length * 15)
      score -= penalty
      factors.push({
        id: 'support-sla',
        label: 'Support & SLA',
        status: 'risk',
        detail: `${breached.length} SLA-breached ${breached.length === 1 ? 'ticket' : 'tickets'}`,
        impact: -penalty,
      })
    } else if (openTickets.length >= 3) {
      score -= 8
      factors.push({
        id: 'support-sla',
        label: 'Support & SLA',
        status: 'warn',
        detail: `${openTickets.length} open support tickets`,
        impact: -8,
      })
    } else {
      factors.push({
        id: 'support-sla',
        label: 'Support & SLA',
        status: 'good',
        detail: openTickets.length === 0 ? 'No open tickets' : `${openTickets.length} open, SLA healthy`,
        impact: 0,
      })
    }
  }

  const overallScore = Math.min(100, Math.max(0, Math.round(score)))
  const level: HealthRiskBreakdown['level'] =
    overallScore >= 75 ? 'healthy' : overallScore >= 50 ? 'watch' : 'at-risk'
  const levelLabel = level === 'healthy' ? 'Healthy' : level === 'watch' ? 'Watch' : 'Renewal Risk'

  return { overallScore, level, levelLabel, factors }
}

// Helper for bulk table selection toggles.
export function toggleSelection(current: readonly string[], name: string): string[] {
  const set = new Set(current)
  if (set.has(name)) {
    set.delete(name)
  } else {
    set.add(name)
  }
  return Array.from(set)
}

export function toggleSelectAll(current: readonly string[], visibleNames: readonly string[]): string[] {
  if (!visibleNames.length) return []
  const currentSet = new Set(current)
  const allSelected = visibleNames.every(n => currentSet.has(n))
  if (allSelected) {
    return current.filter(n => !visibleNames.includes(n))
  }
  for (const n of visibleNames) currentSet.add(n)
  return Array.from(currentSet)
}
