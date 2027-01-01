// Companion SaaS-killer cross-addon probes via ctx.fetch (never hardcoded into addon Uses).
// Gracefully treats 401/403/404/405/network errors as unavailable and caches per workspace.
import { createKubeClient, kubeResourcePath, type KubeResourceRef } from '@portal/portalkit/kube'
import type { AlignmentNode, CycleBrief } from '../addon'
import type { OKRsContext } from '../context'

export const WORKSUITE_GROUP = 'worksuite.railgrid.ai'
export const CRM_GROUP = 'crm.samples.railgrid.ai'
export const EXPERIMENTS_GROUP = 'experiments.samples.railgrid.ai'
export const HELPDESK_GROUP = 'helpdesk.samples.railgrid.ai'
const V1A1 = 'v1alpha1'

export const worksuiteDocLibrariesRef: KubeResourceRef = {
  group: WORKSUITE_GROUP,
  version: V1A1,
  resource: 'documentlibraries',
}
export const crmPipelineRef: KubeResourceRef = {
  group: CRM_GROUP,
  version: V1A1,
  resource: 'pipeline',
}
export const experimentsOverviewRef: KubeResourceRef = {
  group: EXPERIMENTS_GROUP,
  version: V1A1,
  resource: 'overview',
}
export const helpdeskMetricsRef: KubeResourceRef = {
  group: HELPDESK_GROUP,
  version: V1A1,
  resource: 'metrics',
}

export interface CrmSignal {
  available: boolean
  wonRevenueCents: number
  weightedPipelineCents: number
  openPipelineCents: number
  openDealCount: number
  wonDealCount: number
  winRate: number
  reason?: string
}

export interface ExperimentHighlight {
  name: string
  displayName: string
  state: string
  bestLiftPct: string
  significant: boolean
  srmWarning: boolean
  winningVariant?: string
}

export interface ExperimentsSignal {
  available: boolean
  runningExperiments: number
  concludedWinners: number
  significantResults: number
  totalExperiments: number
  srmAlerts: number
  highlights: ExperimentHighlight[]
  reason?: string
}

export interface HelpdeskSignal {
  available: boolean
  totalTickets: number
  openTickets: number
  breachedTickets: number
  slaAttainmentPct: number
  slaBreachRate: number
  avgCSAT: number | null
  ratedTickets: number
  reason?: string
}

export interface CompanionSignals {
  crm: CrmSignal
  experiments: ExperimentsSignal
  helpdesk: HelpdeskSignal
}

const unavailableCache = new Map<string, number>()
const UNAVAILABLE_TTL_MS = 60_000

export function resetCompanionCache(): void {
  unavailableCache.clear()
}

function cacheKey(cluster: string, group: string): string {
  return `${cluster}::${group}`
}

function isCachedUnavailable(cluster: string, group: string): boolean {
  const ts = unavailableCache.get(cacheKey(cluster, group))
  if (!ts) return false
  if (Date.now() - ts > UNAVAILABLE_TTL_MS) {
    unavailableCache.delete(cacheKey(cluster, group))
    return false
  }
  return true
}

function markUnavailable(cluster: string, group: string): void {
  unavailableCache.set(cacheKey(cluster, group), Date.now())
}

interface Envelope<T> {
  ok: boolean
  result?: T
  status?: number
  error?: string
}

async function parseEnvelope<T>(res: Response): Promise<Envelope<T>> {
  const text = await res.text()
  let body: { result?: T; error?: { message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response
  }
  if (!res.ok || body.error) {
    return {
      ok: false,
      status: res.status,
      error: body.error?.message || body.message || `HTTP ${res.status}`,
    }
  }
  return { ok: true, status: res.status, result: body.result }
}

async function safeGet<T>(
  ctx: Pick<OKRsContext, 'fetch' | 'cluster'>,
  group: string,
  ref: KubeResourceRef,
): Promise<{ ok: true; data: T } | { ok: false; reason: string }> {
  if (!ctx.cluster) return { ok: false, reason: 'No active workspace' }
  if (isCachedUnavailable(ctx.cluster, group)) {
    return { ok: false, reason: 'Not installed in this workspace' }
  }
  const path = kubeResourcePath(ctx.cluster, ref)
  try {
    const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } })
    if (res.status === 401 || res.status === 403 || res.status === 404 || res.status === 405 || res.status === 501) {
      markUnavailable(ctx.cluster, group)
      return {
        ok: false,
        reason: res.status === 403 ? 'Access restricted' : 'Not installed in this workspace',
      }
    }
    const parsed = await parseEnvelope<T>(res)
    if (!parsed.ok || parsed.result === undefined) {
      return { ok: false, reason: parsed.error || `HTTP ${res.status}` }
    }
    return { ok: true, data: parsed.result }
  } catch {
    markUnavailable(ctx.cluster, group)
    return { ok: false, reason: 'Unavailable' }
  }
}

export async function fetchCompanionSignals(ctx: Pick<OKRsContext, 'fetch' | 'cluster'>): Promise<CompanionSignals> {
  const [crmRes, expRes, hdRes] = await Promise.all([
    safeGet<{
      wonRevenueCents?: number
      weightedPipelineCents?: number
      openPipelineCents?: number
      openDealCount?: number
      wonDealCount?: number
      winRate?: number
    }>(ctx, CRM_GROUP, crmPipelineRef),
    safeGet<{
      runningExperiments?: number
      concludedWinners?: number
      significantResults?: number
      totalExperiments?: number
      srmAlerts?: number
      experiments?: Array<{
        name?: string
        displayName?: string
        state?: string
        bestLiftPct?: string
        significant?: boolean
        srmWarning?: boolean
        winningVariant?: string
      }>
    }>(ctx, EXPERIMENTS_GROUP, experimentsOverviewRef),
    safeGet<{
      totalTickets?: number
      openTickets?: number
      breachedTickets?: number
      slaBreachRate?: number
      avgCSAT?: number | null
      ratedTickets?: number
    }>(ctx, HELPDESK_GROUP, helpdeskMetricsRef),
  ])

  const crm: CrmSignal = crmRes.ok
    ? {
        available: true,
        wonRevenueCents: crmRes.data.wonRevenueCents ?? 0,
        weightedPipelineCents: crmRes.data.weightedPipelineCents ?? 0,
        openPipelineCents: crmRes.data.openPipelineCents ?? 0,
        openDealCount: crmRes.data.openDealCount ?? 0,
        wonDealCount: crmRes.data.wonDealCount ?? 0,
        winRate: crmRes.data.winRate ?? 0,
      }
    : {
        available: false,
        wonRevenueCents: 0,
        weightedPipelineCents: 0,
        openPipelineCents: 0,
        openDealCount: 0,
        wonDealCount: 0,
        winRate: 0,
        reason: crmRes.reason,
      }

  const experiments: ExperimentsSignal = expRes.ok
    ? {
        available: true,
        runningExperiments: expRes.data.runningExperiments ?? 0,
        concludedWinners: expRes.data.concludedWinners ?? 0,
        significantResults: expRes.data.significantResults ?? 0,
        totalExperiments: expRes.data.totalExperiments ?? 0,
        srmAlerts: expRes.data.srmAlerts ?? 0,
        highlights: (expRes.data.experiments ?? [])
          .filter(e => e.significant || e.state === 'concluded')
          .slice(0, 4)
          .map(e => ({
            name: e.name ?? '',
            displayName: e.displayName ?? e.name ?? 'Experiment',
            state: e.state ?? 'running',
            bestLiftPct: e.bestLiftPct ?? '',
            significant: !!e.significant,
            srmWarning: !!e.srmWarning,
            winningVariant: e.winningVariant,
          })),
      }
    : {
        available: false,
        runningExperiments: 0,
        concludedWinners: 0,
        significantResults: 0,
        totalExperiments: 0,
        srmAlerts: 0,
        highlights: [],
        reason: expRes.reason,
      }

  const breachRate = hdRes.ok ? (hdRes.data.slaBreachRate ?? 0) : 0
  const helpdesk: HelpdeskSignal = hdRes.ok
    ? {
        available: true,
        totalTickets: hdRes.data.totalTickets ?? 0,
        openTickets: hdRes.data.openTickets ?? 0,
        breachedTickets: hdRes.data.breachedTickets ?? 0,
        slaBreachRate: breachRate,
        slaAttainmentPct: Math.max(0, Math.min(100, Math.round((100 - breachRate) * 10) / 10)),
        avgCSAT: typeof hdRes.data.avgCSAT === 'number' ? hdRes.data.avgCSAT : null,
        ratedTickets: hdRes.data.ratedTickets ?? 0,
      }
    : {
        available: false,
        totalTickets: 0,
        openTickets: 0,
        breachedTickets: 0,
        slaAttainmentPct: 0,
        slaBreachRate: 0,
        avgCSAT: null,
        ratedTickets: 0,
        reason: hdRes.reason,
      }

  return { crm, experiments, helpdesk }
}

export function formatCompactCurrencyCents(cents: number): string {
  const dollars = cents / 100
  if (Math.abs(dollars) >= 1_000_000) return `$${(dollars / 1_000_000).toFixed(2)}M`
  if (Math.abs(dollars) >= 1_000) return `$${(dollars / 1_000).toFixed(0)}k`
  return `$${dollars.toFixed(0)}`
}

export interface SessionPublishResult {
  ok: boolean
  library: string
  document?: { name: string; title: string; uid?: string }
  status?: number
  error?: string
}

// Publishes a Worksuite document directly with the user's browser session via
// ctx.fetch to virtual documentlibraries/default/create-document (no pre-GET).
export async function publishWorksuiteDocWithSession(
  ctx: Pick<OKRsContext, 'fetch' | 'cluster'>,
  input: { library?: string; name?: string; title: string; markdown: string },
): Promise<SessionPublishResult> {
  const lib = (input.library || 'default').trim() || 'default'
  if (!ctx.cluster) {
    return { ok: false, library: lib, error: 'No active workspace selected.' }
  }
  const slug =
    input.name?.trim() ||
    `okr-qbr-${input.title
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 40) || 'readout'}-${Math.random().toString(36).slice(2, 6)}`
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'okrs-portal' })
  const path = kube.verbPath(worksuiteDocLibrariesRef, lib, 'create-document')
  try {
    const res = await ctx.fetch(path, {
      method: 'POST',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify({
        input: {
          name: slug,
          title: input.title,
          markdown: input.markdown,
        },
      }),
    })
    const parsed = await parseEnvelope<{ document?: { name: string; title: string; uid?: string } }>(res)
    if (!parsed.ok) {
      return {
        ok: false,
        library: lib,
        status: res.status,
        error: parsed.error || `Worksuite returned HTTP ${res.status}.`,
      }
    }
    const doc = parsed.result?.document ?? { name: slug, title: input.title }
    return { ok: true, library: lib, status: res.status, document: doc }
  } catch (e) {
    return {
      ok: false,
      library: lib,
      error: e instanceof Error ? e.message : String(e),
    }
  }
}

export function downloadMarkdownFile(filename: string, markdown: string): void {
  const blob = new Blob([markdown], { type: 'text/markdown;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename.endsWith('.md') ? filename : `${filename}.md`
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function buildClientCycleQbrMarkdown(cycle: CycleBrief | undefined, tree: AlignmentNode[], signals?: CompanionSignals | null): string {
  const title = cycle?.displayName || 'OKR Cycle'
  const lines: string[] = [
    `# QBR OKR Readout — ${title}`,
    '',
    `_Period: ${cycle?.startsAt ?? '—'} to ${cycle?.endsAt ?? '—'} · Average Progress: ${cycle?.avgProgressPct ?? 0}% · Elapsed Pace: ${cycle?.elapsedPct ?? 0}%_`,
    '',
  ]
  if (signals && (signals.crm.available || signals.experiments.available || signals.helpdesk.available)) {
    lines.push('## Live Railgrid Signals', '')
    if (signals.crm.available) {
      lines.push(`- **CRM:** Won ARR ${formatCompactCurrencyCents(signals.crm.wonRevenueCents)} · Weighted Pipeline ${formatCompactCurrencyCents(signals.crm.weightedPipelineCents)} · Win Rate ${signals.crm.winRate}%`)
    }
    if (signals.experiments.available) {
      lines.push(`- **Experiments:** ${signals.experiments.significantResults} significant results · ${signals.experiments.runningExperiments} running`)
    }
    if (signals.helpdesk.available) {
      const csat = signals.helpdesk.avgCSAT !== null ? `${signals.helpdesk.avgCSAT.toFixed(2)}/5` : '—'
      lines.push(`- **Helpdesk:** SLA Attainment ${signals.helpdesk.slaAttainmentPct}% · CSAT ${csat}`)
    }
    lines.push('')
  }
  lines.push('## Alignment Tree', '')
  const walk = (nodes: AlignmentNode[], depth: number) => {
    for (const n of nodes) {
      const pad = '  '.repeat(depth)
      lines.push(`${pad}- **${n.title}** (${n.level}, \`${n.state}\`) — **${n.progressPct}%** · ${n.confidence} confidence`)
      for (const kr of n.keyResults) {
        lines.push(`${pad}  - KR: ${kr.title} — **${kr.progressPct}%** (\`${kr.status}\`, ${kr.confidence} conf)`)
      }
      if (n.children.length) walk(n.children, depth + 1)
    }
  }
  walk(tree, 0)
  return lines.join('\n') + '\n'
}

// Match a Key Result title against live companion signals to show a crisp inline hint.
export function signalHintForKR(title: string, signals: CompanionSignals | null | undefined): string | null {
  if (!signals) return null
  const lower = title.toLowerCase()
  if (signals.crm.available && (lower.includes('arr') || lower.includes('revenue') || lower.includes('pipeline') || lower.includes('annual') || lower.includes('deal'))) {
    return `CRM: ${formatCompactCurrencyCents(signals.crm.wonRevenueCents)} won · ${formatCompactCurrencyCents(signals.crm.weightedPipelineCents)} wtd pipe`
  }
  if (signals.experiments.available && (lower.includes('activation') || lower.includes('conversion') || lower.includes('onboarding') || lower.includes('experiment') || lower.includes('checkout'))) {
    const top = signals.experiments.highlights.find(h => h.significant)
    if (top) return `Exp: ${top.bestLiftPct} (${top.displayName})`
    return `Exp: ${signals.experiments.significantResults} significant wins`
  }
  if (signals.helpdesk.available && (lower.includes('csat') || lower.includes('sla') || lower.includes('support') || lower.includes('ticket') || lower.includes('latency') || lower.includes('reliability'))) {
    const csat = signals.helpdesk.avgCSAT !== null ? ` · CSAT ${signals.helpdesk.avgCSAT.toFixed(1)}` : ''
    return `Helpdesk: ${signals.helpdesk.slaAttainmentPct}% SLA${csat}`
  }
  return null
}
