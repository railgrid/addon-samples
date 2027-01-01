// Cross-addon companion discovery via ctx.fetch:
// - addon-helpdesk (helpdesk.samples.railgrid.ai): correlated open/urgent support ticket spikes
// - addon-runbooks (runbooks.samples.railgrid.ai): correlated mitigation runbooks
import type { StatusIncident } from '../addon'
import type { StatuspageContext } from '../context'

export interface HelpdeskTicketLite {
  name: string
  subject: string
  priority: string
  status: string
  requesterEmail: string
  slaBreached: boolean
  tags: string[]
  createdAt: string
}

export interface HelpdeskDirectory {
  available: boolean
  reason?: string
  tickets: HelpdeskTicketLite[]
  openCount: number
  urgentCount: number
  breachedCount: number
}

export interface RunbookLite {
  name: string
  title: string
  service: string
  severity: string
  category: string
  owner: string
  tags: string[]
  stepCount: number
  executionCount: number
  successRateBps: number
}

export interface RunbooksDirectory {
  available: boolean
  reason?: string
  runbooks: RunbookLite[]
}

export interface CorrelatedTicketSpike {
  available: boolean
  matchedCount: number
  openCount: number
  urgentCount: number
  breachedCount: number
  tickets: HelpdeskTicketLite[]
  isSpike: boolean
}

function unavailableHttpReason(status: number): string {
  if (status === 404) return 'not bound in this workspace'
  if (status === 401 || status === 403) return 'permission not granted'
  return `HTTP ${status}`
}

async function listClusterItems(
  ctx: Pick<StatuspageContext, 'fetch' | 'cluster'>,
  group: string,
  version: string,
  resource: string,
): Promise<{ ok: true; items: Array<Record<string, any>> } | { ok: false; reason: string }> {
  try {
    const path = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/${group}/${version}/${resource}`
    const res = await ctx.fetch(path, {
      method: 'GET',
      headers: { Accept: 'application/json' },
    })
    if (!res.ok) {
      return { ok: false, reason: unavailableHttpReason(res.status) }
    }
    const body = (await res.json()) as { items?: Array<Record<string, any>> }
    return { ok: true, items: Array.isArray(body?.items) ? body.items : [] }
  } catch (err) {
    return { ok: false, reason: err instanceof Error ? err.message : 'unavailable' }
  }
}

export async function loadHelpdeskDirectory(
  ctx: Pick<StatuspageContext, 'fetch' | 'cluster'>,
): Promise<HelpdeskDirectory> {
  const res = await listClusterItems(ctx, 'helpdesk.samples.railgrid.ai', 'v1alpha1', 'tickets')
  if (!res.ok) {
    return {
      available: false,
      reason: res.reason,
      tickets: [],
      openCount: 0,
      urgentCount: 0,
      breachedCount: 0,
    }
  }
  const tickets: HelpdeskTicketLite[] = res.items.map(raw => ({
    name: String(raw?.metadata?.name ?? ''),
    subject: String(raw?.spec?.subject ?? raw?.metadata?.name ?? ''),
    priority: String(raw?.spec?.priority ?? 'normal'),
    status: String(raw?.spec?.status ?? 'open'),
    requesterEmail: String(raw?.spec?.requesterEmail ?? ''),
    slaBreached: Boolean(raw?.status?.slaBreached),
    tags: Array.isArray(raw?.spec?.tags) ? raw.spec.tags.map(String) : [],
    createdAt: String(raw?.metadata?.creationTimestamp ?? ''),
  })).filter(t => t.name)

  const openCount = tickets.filter(t => t.status === 'open' || t.status === 'pending').length
  const urgentCount = tickets.filter(t => (t.status === 'open' || t.status === 'pending') && (t.priority === 'urgent' || t.priority === 'high')).length
  const breachedCount = tickets.filter(t => t.slaBreached).length
  return {
    available: true,
    tickets,
    openCount,
    urgentCount,
    breachedCount,
  }
}

export async function loadRunbooksDirectory(
  ctx: Pick<StatuspageContext, 'fetch' | 'cluster'>,
): Promise<RunbooksDirectory> {
  const res = await listClusterItems(ctx, 'runbooks.samples.railgrid.ai', 'v1alpha1', 'runbooks')
  if (!res.ok) {
    return { available: false, reason: res.reason, runbooks: [] }
  }
  const runbooks: RunbookLite[] = res.items.map(raw => ({
    name: String(raw?.metadata?.name ?? ''),
    title: String(raw?.spec?.title ?? raw?.metadata?.name ?? ''),
    service: String(raw?.spec?.service ?? ''),
    severity: String(raw?.spec?.severity ?? 'sev2'),
    category: String(raw?.spec?.category ?? 'incident'),
    owner: String(raw?.spec?.owner ?? ''),
    tags: Array.isArray(raw?.spec?.tags) ? raw.spec.tags.map(String) : [],
    stepCount: Number(raw?.status?.stepCount ?? 0),
    executionCount: Number(raw?.status?.executionCount ?? 0),
    successRateBps: Number(raw?.status?.successRateBps ?? 0),
  })).filter(r => r.name)
  return { available: true, runbooks }
}

const STOP_WORDS = new Set(['the', 'and', 'for', 'with', 'from', 'into', 'that', 'this', 'elevated', 'brief', 'issue', 'error', 'errors', 'spike', 'delays'])

function extractKeywords(incident: StatusIncident): Set<string> {
  const tokens = new Set<string>()
  const addText = (s?: string) => {
    if (!s) return
    for (const part of s.toLowerCase().split(/[^a-z0-9]+/)) {
      if (part.length >= 3 && !STOP_WORDS.has(part)) tokens.add(part)
    }
  }
  addText(incident.metadata.name)
  addText(incident.spec?.title)
  for (const c of incident.spec?.affectedComponents ?? []) addText(c)
  return tokens
}

export function correlateHelpdeskTickets(
  dir: HelpdeskDirectory | null,
  incident: StatusIncident,
): CorrelatedTicketSpike {
  if (!dir || !dir.available) {
    return {
      available: false,
      matchedCount: 0,
      openCount: 0,
      urgentCount: 0,
      breachedCount: 0,
      tickets: [],
      isSpike: false,
    }
  }
  const keywords = extractKeywords(incident)
  const startedMs = Date.parse(incident.spec?.startedAt || incident.metadata.creationTimestamp || '')
  const windowStart = Number.isFinite(startedMs) ? startedMs - 60 * 60_000 : NaN
  const resolvedMs = Date.parse(incident.spec?.resolvedAt || '')
  const windowEnd = Number.isFinite(resolvedMs) ? resolvedMs + 2 * 60 * 60_000 : Infinity

  const matched = dir.tickets.filter(ticket => {
    const hay = `${ticket.name} ${ticket.subject} ${ticket.tags.join(' ')}`.toLowerCase()
    for (const kw of keywords) {
      if (hay.includes(kw)) return true
    }
    if (Number.isFinite(windowStart)) {
      const createdMs = Date.parse(ticket.createdAt)
      if (Number.isFinite(createdMs) && createdMs >= windowStart && createdMs <= windowEnd) {
        return ticket.priority === 'urgent' || ticket.priority === 'high' || ticket.status === 'open'
      }
    }
    return false
  })

  const openCount = matched.filter(t => t.status === 'open' || t.status === 'pending').length
  const urgentCount = matched.filter(t => t.priority === 'urgent' || t.priority === 'high').length
  const breachedCount = matched.filter(t => t.slaBreached).length
  return {
    available: true,
    matchedCount: matched.length,
    openCount,
    urgentCount,
    breachedCount,
    tickets: matched,
    isSpike: urgentCount >= 2 || matched.length >= 3 || breachedCount >= 1,
  }
}

export function correlateRunbooks(
  dir: RunbooksDirectory | null,
  incident: StatusIncident,
): RunbookLite[] {
  if (!dir || !dir.available) return []
  const keywords = extractKeywords(incident)
  const components = new Set((incident.spec?.affectedComponents ?? []).map(c => c.toLowerCase()))

  const scored = dir.runbooks.map(rb => {
    let score = 0
    const service = rb.service.toLowerCase()
    if (components.has(service)) score += 10
    for (const comp of components) {
      if (service && (comp.includes(service) || service.includes(comp))) score += 6
    }
    const hay = `${rb.name} ${rb.title} ${rb.service} ${rb.tags.join(' ')}`.toLowerCase()
    for (const kw of keywords) {
      if (hay.includes(kw)) score += 2
    }
    return { rb, score }
  })

  return scored
    .filter(x => x.score > 0)
    .sort((a, b) => b.score - a.score || a.rb.title.localeCompare(b.rb.title))
    .map(x => x.rb)
    .slice(0, 6)
}

export function runbookHref(ctx: Pick<StatuspageContext, 'cluster'>, runbookName: string): string {
  return `/clusters/${encodeURIComponent(ctx.cluster)}/addons/runbooks/runbooks/${encodeURIComponent(runbookName)}`
}

export function helpdeskTicketHref(ctx: Pick<StatuspageContext, 'cluster'>, ticketName: string): string {
  return `/clusters/${encodeURIComponent(ctx.cluster)}/addons/helpdesk/tickets/${encodeURIComponent(ticketName)}`
}
