// Companion cross-addon integration helpers (addon-statuspage via ctx.fetch),
// Edge & Infrastructure target correlation, copyable SRE diagnostic commands,
// and formula-safe RFC 4180 CSV & Markdown/YAML file export utilities.

import type {
  CodePRSummary,
  EdgeTargetSummary,
  HistoryItem,
  InfraInstanceSummary,
  IntegrationsResponse,
  TargetKind,
} from '../addon'
import type { RunbooksContext } from '../context'

export const STATUSPAGE_GROUP = 'statuspage.samples.railgrid.ai'
export const STATUSPAGE_VERSION = 'v1alpha1'

export interface StatuspageComponentRecord {
  name: string
  displayName: string
  group?: string
  status: string
  activeIncidents?: number
}

export interface StatuspageIncidentRecord {
  name: string
  title: string
  impact: string
  status: string
  affectedComponents: string[]
  startedAt?: string
  resolvedAt?: string
  durationMinutes?: number
  updateCount?: number
}

export interface StatuspageDirectory {
  available: boolean
  reason?: string
  components: StatuspageComponentRecord[]
  incidents: StatuspageIncidentRecord[]
}

export interface CorrelatedTarget {
  kind: TargetKind
  name: string
  label: string
  subtitle: string
  status: string
  healthy: boolean
  hostname?: string
  agentVersion?: string
  template?: string
  url?: string
  score: number
}

export interface DiagnosticCommand {
  id: string
  label: string
  command: string
  description: string
}

interface RawKubeList {
  items?: Array<{
    metadata?: { name?: string; creationTimestamp?: string }
    spec?: Record<string, unknown>
    status?: Record<string, unknown>
  }>
}

function asString(v: unknown): string | undefined {
  return typeof v === 'string' && v.trim() ? v.trim() : undefined
}

function asNumber(v: unknown): number | undefined {
  return typeof v === 'number' && Number.isFinite(v) ? v : undefined
}

function asStringArray(v: unknown): string[] {
  if (!Array.isArray(v)) return []
  return v.map(x => asString(x)).filter((x): x is string => Boolean(x))
}

async function listStatuspageResource(
  ctx: Pick<RunbooksContext, 'fetch' | 'cluster'>,
  resource: string,
): Promise<{ ok: boolean; status: number; items: NonNullable<RawKubeList['items']> }> {
  const path = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/${STATUSPAGE_GROUP}/${STATUSPAGE_VERSION}/${resource}`
  try {
    const res = await ctx.fetch(path, {
      method: 'GET',
      credentials: 'same-origin',
      headers: { Accept: 'application/json' },
    })
    if (!res.ok) return { ok: false, status: res.status, items: [] }
    const data = (await res.json()) as RawKubeList
    return { ok: true, status: res.status, items: Array.isArray(data.items) ? data.items : [] }
  } catch {
    return { ok: false, status: 0, items: [] }
  }
}

const statuspageCache = new Map<string, { at: number; data: StatuspageDirectory }>()
const CACHE_TTL_MS = 30_000

export function resetStatuspageCache(): void {
  statuspageCache.clear()
}

/**
 * Probes companion addon-statuspage (statuspage.samples.railgrid.ai) through
 * ctx.fetch so Runbooks can correlate active incidents with services & edges.
 * Degrades cleanly to { available: false } on 404/403/network error.
 */
export async function probeStatuspageDirectory(
  ctx: Pick<RunbooksContext, 'fetch' | 'cluster'>,
  options?: { force?: boolean },
): Promise<StatuspageDirectory> {
  if (!ctx.cluster) {
    return { available: false, reason: 'No workspace selected', components: [], incidents: [] }
  }
  const cached = statuspageCache.get(ctx.cluster)
  if (!options?.force && cached && Date.now() - cached.at < CACHE_TTL_MS) {
    return cached.data
  }

  const [incidentsRes, componentsRes] = await Promise.all([
    listStatuspageResource(ctx, 'statusincidents'),
    listStatuspageResource(ctx, 'servicecomponents'),
  ])

  if (!incidentsRes.ok && !componentsRes.ok) {
    const result: StatuspageDirectory = {
      available: false,
      reason:
        incidentsRes.status === 403 || componentsRes.status === 403
          ? 'Statuspage access forbidden'
          : 'Statuspage add-on not bound in workspace',
      components: [],
      incidents: [],
    }
    statuspageCache.set(ctx.cluster, { at: Date.now(), data: result })
    return result
  }

  const components: StatuspageComponentRecord[] = componentsRes.items
    .map(item => {
      const name = item.metadata?.name ?? ''
      const spec = item.spec ?? {}
      const status = item.status ?? {}
      return {
        name,
        displayName: asString(spec.displayName) ?? name,
        group: asString(spec.group),
        status: asString(spec.status) ?? 'operational',
        activeIncidents: asNumber(status.activeIncidents),
      }
    })
    .filter(c => c.name)

  const incidents: StatuspageIncidentRecord[] = incidentsRes.items
    .map(item => {
      const name = item.metadata?.name ?? ''
      const spec = item.spec ?? {}
      const status = item.status ?? {}
      return {
        name,
        title: asString(spec.title) ?? name,
        impact: asString(spec.impact) ?? 'minor',
        status: asString(spec.status) ?? 'investigating',
        affectedComponents: asStringArray(spec.affectedComponents),
        startedAt: asString(spec.startedAt) ?? item.metadata?.creationTimestamp,
        resolvedAt: asString(spec.resolvedAt),
        durationMinutes: asNumber(status.durationMinutes),
        updateCount: asNumber(status.updateCount),
      }
    })
    .filter(inc => inc.name)

  const result: StatuspageDirectory = { available: true, components, incidents }
  statuspageCache.set(ctx.cluster, { at: Date.now(), data: result })
  return result
}

function tokenize(raw: string | undefined): string[] {
  if (!raw) return []
  return raw
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter(tok => tok.length >= 3 && !STOPWORDS.has(tok))
}

const STOPWORDS = new Set(['the', 'and', 'for', 'prod', 'staging', 'dev', 'service', 'api', 'app', 'runbook'])

/**
 * Finds active (non-resolved) Statuspage incidents correlated with a runbook's
 * service, Edge/Infra target name, incidentRef, or tags.
 */
export function correlateStatuspageIncidents(
  dir: StatuspageDirectory | null | undefined,
  opts: {
    service?: string
    targetName?: string
    incidentRef?: string
    tags?: string[]
  },
): StatuspageIncidentRecord[] {
  if (!dir?.available) return []
  const active = dir.incidents.filter(inc => inc.status.toLowerCase() !== 'resolved')
  if (active.length === 0) return []

  const compByName = new Map(dir.components.map(c => [c.name.toLowerCase(), c]))
  const tokens = new Set<string>([
    ...tokenize(opts.service),
    ...tokenize(opts.targetName),
    ...tokenize(opts.incidentRef),
    ...(opts.tags ?? []).flatMap(t => tokenize(t)),
  ])
  const serviceLower = (opts.service ?? '').trim().toLowerCase()
  const targetLower = (opts.targetName ?? '').trim().toLowerCase()
  const refLower = (opts.incidentRef ?? '').trim().toLowerCase()

  const scored = active.map(inc => {
    let score = 0
    const compNames = inc.affectedComponents.flatMap(name => {
      const rec = compByName.get(name.toLowerCase())
      return [name, rec?.displayName ?? '', rec?.group ?? '']
    })
    const hay = [inc.name, inc.title, ...compNames].join(' ').toLowerCase()

    if (refLower && (inc.name.toLowerCase() === refLower || hay.includes(refLower))) score += 10
    if (serviceLower && hay.includes(serviceLower)) score += 6
    if (targetLower && hay.includes(targetLower)) score += 5
    for (const tok of tokens) {
      if (hay.includes(tok)) score += 2
    }
    return { inc, score }
  })

  return scored
    .filter(s => s.score > 0)
    .sort((a, b) => b.score - a.score)
    .map(s => s.inc)
}

function edgeToTarget(e: EdgeTargetSummary, score: number): CorrelatedTarget {
  const kindText =
    e.kind === 'kubernetescluster'
      ? 'Kubernetes Cluster'
      : e.kind === 'linuxserver'
        ? 'Linux Server'
        : e.kind === 'macosserver'
          ? 'macOS Server'
          : 'Windows Server'
  return {
    kind: e.kind,
    name: e.name,
    label: e.name,
    subtitle: e.hostname ? `${kindText} · ${e.hostname}` : kindText,
    status: e.connected ? 'Connected' : e.phase || 'Disconnected',
    healthy: e.connected,
    hostname: e.hostname,
    agentVersion: e.agentVersion,
    url: e.url,
    score,
  }
}

function infraToTarget(inst: InfraInstanceSummary, score: number): CorrelatedTarget {
  return {
    kind: 'instance',
    name: inst.name,
    label: inst.name,
    subtitle: inst.template ? `Infra Instance · ${inst.template}` : 'Infrastructure Instance',
    status: inst.ready ? 'Ready' : inst.phase || 'Pending',
    healthy: inst.ready,
    template: inst.template,
    url: inst.url,
    score,
  }
}

/**
 * Returns all discovered Edge & Infrastructure resources scored and sorted by
 * relevance to a runbook or execution's bound target, service, category, and tags.
 */
export function buildTargetCatalog(
  integrations: IntegrationsResponse | null | undefined,
  opts?: {
    targetKind?: string
    targetName?: string
    service?: string
    category?: string
    tags?: string[]
  },
): CorrelatedTarget[] {
  if (!integrations) return []
  const tokens = new Set<string>([
    ...tokenize(opts?.service),
    ...tokenize(opts?.category),
    ...(opts?.tags ?? []).flatMap(t => tokenize(t)),
  ])
  const pinnedKind = (opts?.targetKind ?? '').trim().toLowerCase()
  const pinnedName = (opts?.targetName ?? '').trim().toLowerCase()

  const results: CorrelatedTarget[] = []

  if (integrations.edges?.available) {
    for (const edge of integrations.edges.targets ?? []) {
      let score = edge.connected ? 2 : 0
      const hay = `${edge.name} ${edge.hostname ?? ''} ${edge.kind}`.toLowerCase()
      if (pinnedName && edge.name.toLowerCase() === pinnedName && (!pinnedKind || edge.kind === pinnedKind)) {
        score += 100
      }
      if (opts?.category === 'incident' || opts?.category === 'deployment') {
        if (edge.kind === 'kubernetescluster') score += 2
      }
      for (const tok of tokens) {
        if (hay.includes(tok)) score += 4
      }
      results.push(edgeToTarget(edge, score))
    }
  }

  if (integrations.infrastructure?.available) {
    for (const inst of integrations.infrastructure.instances ?? []) {
      let score = inst.ready ? 2 : 0
      const hay = `${inst.name} ${inst.template ?? ''}`.toLowerCase()
      if (pinnedName && inst.name.toLowerCase() === pinnedName && (!pinnedKind || pinnedKind === 'instance')) {
        score += 100
      }
      if (opts?.category === 'database' && (hay.includes('postgres') || hay.includes('db') || hay.includes('redis') || hay.includes('mysql'))) {
        score += 5
      }
      for (const tok of tokens) {
        if (hay.includes(tok)) score += 4
      }
      results.push(infraToTarget(inst, score))
    }
  }

  return results.sort((a, b) => {
    if (b.score !== a.score) return b.score - a.score
    if (a.healthy !== b.healthy) return a.healthy ? -1 : 1
    return a.name.localeCompare(b.name)
  })
}

/**
 * Generates copyable SRE diagnostic commands tailored to an Edge cluster/server
 * or Infrastructure instance.
 */
export function buildDiagnosticCommands(target: CorrelatedTarget | null | undefined, service?: string): DiagnosticCommand[] {
  const svc = (service || 'default').replace(/[^a-zA-Z0-9._-]/g, '') || 'default'
  if (!target) {
    return [
      {
        id: 'generic-health',
        label: 'Check service health',
        command: `kubectl get pods -A -l app=${svc} -o wide`,
        description: 'Inspect pod readiness and restarts across namespaces.',
      },
      {
        id: 'generic-events',
        label: 'Recent warning events',
        command: 'kubectl get events -A --field-selector type=Warning --sort-by=.lastTimestamp | tail -n 20',
        description: 'Surface recent cluster warnings and scheduling failures.',
      },
    ]
  }
  const safeName = target.name.replace(/[^a-zA-Z0-9._-]/g, '') || 'target'
  switch (target.kind) {
    case 'kubernetescluster':
      return [
        {
          id: 'k8s-unhealthy-pods',
          label: 'Unhealthy pods',
          command: `kubectl --context ${safeName} get pods -A --field-selector=status.phase!=Running,status.phase!=Succeeded`,
          description: `List CrashLoopBackOff, Pending, or Failed pods on cluster ${safeName}.`,
        },
        {
          id: 'k8s-node-pressure',
          label: 'Node health & top',
          command: `kubectl --context ${safeName} top nodes && kubectl --context ${safeName} get nodes -o wide`,
          description: 'Check CPU/memory saturation and node Ready conditions.',
        },
        {
          id: 'k8s-rollout-logs',
          label: 'Tail service logs',
          command: `kubectl --context ${safeName} logs -l app=${svc} --tail=100 --since=10m`,
          description: `Stream recent error logs for ${svc}.`,
        },
      ]
    case 'linuxserver':
      return [
        {
          id: 'linux-units',
          label: 'Failed systemd units',
          command: `railgrid edge ssh ${safeName} -- "systemctl --failed --no-pager && uptime"`,
          description: `Verify service health and load average on ${target.hostname || safeName}.`,
        },
        {
          id: 'linux-journal',
          label: 'Journald errors (15m)',
          command: `railgrid edge ssh ${safeName} -- "journalctl -p err --since '15 min ago' -n 50 --no-pager"`,
          description: 'Inspect recent kernel and daemon errors.',
        },
        {
          id: 'linux-disk-mem',
          label: 'Disk & memory pressure',
          command: `railgrid edge ssh ${safeName} -- "df -hT && free -m && ss -tulpn | head -n 25"`,
          description: 'Check filesystem utilization, free memory, and listening sockets.',
        },
      ]
    case 'macosserver':
      return [
        {
          id: 'mac-launchctl',
          label: 'Launchd & load check',
          command: `railgrid edge ssh ${safeName} -- "uptime && vm_stat && df -h /"`,
          description: `Check load, memory pressure, and disk space on ${safeName}.`,
        },
        {
          id: 'mac-logs',
          label: 'Recent system errors',
          command: `railgrid edge ssh ${safeName} -- "log show --predicate 'messageType == error' --last 10m | tail -n 40"`,
          description: 'Inspect unified macOS error logs over the last 10 minutes.',
        },
      ]
    case 'windowsserver':
      return [
        {
          id: 'win-services',
          label: 'Stopped auto services',
          command: `railgrid edge ssh ${safeName} -- "powershell -Command \\"Get-Service | Where-Object { \\$_.StartType -eq 'Automatic' -and \\$_.Status -ne 'Running' }\\""`,
          description: `List critical Windows services not running on ${safeName}.`,
        },
        {
          id: 'win-events',
          label: 'System error events',
          command: `railgrid edge ssh ${safeName} -- "powershell -Command \\"Get-WinEvent -LogName System -MaxEvents 25 | Where-Object LevelDisplayName -eq 'Error'\\""`,
          description: 'Inspect recent Windows System event log errors.',
        },
      ]
    case 'instance':
      return [
        {
          id: 'infra-describe',
          label: 'Inspect instance status',
          command: `kubectl get instance.infrastructure.railgrid.ai ${safeName} -o yaml`,
          description: `Check conditions, network phase, and template version for ${safeName}.`,
        },
        {
          id: 'infra-probe',
          label: 'Endpoint reachability',
          command: target.url
            ? `curl -fsS -o /dev/null -w "HTTP %{http_code} in %{time_total}s\\n" ${target.url}`
            : `railgrid infra status ${safeName}`,
          description: `Verify live readiness and response latency for ${target.template || 'instance'}.`,
        },
      ]
  }
}

/**
 * Matches Code PullRequests relevant to a runbook's service, name, or tags.
 */
export function matchCodePullRequests(
  integrations: IntegrationsResponse | null | undefined,
  opts: { service?: string; runbookName?: string; tags?: string[] },
): CodePRSummary[] {
  if (!integrations?.code?.available) return []
  const prs = integrations.code.pullRequests ?? []
  if (prs.length === 0) return []
  const tokens = new Set<string>([
    ...tokenize(opts.service),
    ...tokenize(opts.runbookName),
    ...(opts.tags ?? []).flatMap(t => tokenize(t)),
  ])
  if (tokens.size === 0) return prs.slice(0, 3)

  const scored = prs.map(pr => {
    let score = 0
    const hay = `${pr.name} ${pr.title ?? ''} ${pr.branch ?? ''} ${pr.repositoryRef ?? ''}`.toLowerCase()
    for (const tok of tokens) {
      if (hay.includes(tok)) score += 3
    }
    if (!pr.merged) score += 1
    return { pr, score }
  })

  const matched = scored.filter(s => s.score > 1).sort((a, b) => b.score - a.score).slice(0, 4).map(s => s.pr)
  return matched.length > 0 ? matched : prs.slice(0, 3)
}

/**
 * Formula-safe RFC 4180 CSV cell escaping (CWE-1236).
 * Neutralizes leading =, +, -, @, \t, \r, \n and leading whitespace before any
 * formula trigger character with a leading single quote, then applies RFC 4180
 * quoting when commas, double quotes, CR, or LF are present.
 */
export function escapeCSVCell(raw: string | number | boolean | null | undefined): string {
  const value = raw === null || raw === undefined ? '' : String(raw)
  let safe = value
  if (safe.length > 0) {
    const first = safe[0]
    const trimmed = safe.replace(/^\s+/, '')
    if (
      first === '=' ||
      first === '+' ||
      first === '-' ||
      first === '@' ||
      first === '\t' ||
      first === '\r' ||
      first === '\n' ||
      /^\s+[=+\-@\t\r\n]/.test(safe) ||
      (trimmed.length > 0 && (trimmed[0] === '=' || trimmed[0] === '+' || trimmed[0] === '-' || trimmed[0] === '@'))
    ) {
      safe = `'${safe}`
    }
  }
  if (/[",\r\n]/.test(safe)) {
    return `"${safe.replace(/"/g, '""')}"`
  }
  return safe
}

export function buildHistoryCSV(rows: HistoryItem[]): string {
  const headers = [
    'Execution',
    'Runbook',
    'Title',
    'Service',
    'Severity',
    'Category',
    'Environment',
    'State',
    'IncidentRef',
    'TriggeredBy',
    'ProgressBps',
    'DurationSeconds',
    'StartedAt',
    'FinishedAt',
    'Summary',
  ]
  const lines = [headers.join(',')]
  for (const r of rows) {
    lines.push(
      [
        r.name,
        r.runbookRef,
        r.title,
        r.service,
        r.severity,
        r.category,
        r.environment,
        r.state,
        r.incidentRef ?? '',
        r.triggeredBy,
        r.progressBps,
        r.durationSeconds,
        r.startedAt,
        r.finishedAt ?? '',
        r.summary ?? '',
      ]
        .map(escapeCSVCell)
        .join(','),
    )
  }
  return `${lines.join('\r\n')}\r\n`
}

export function downloadTextFile(content: string, filename: string, mimeType = 'text/plain;charset=utf-8'): void {
  const blob = new Blob([content], { type: mimeType })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}
