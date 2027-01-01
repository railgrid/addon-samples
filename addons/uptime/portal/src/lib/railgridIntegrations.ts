// Cross-addon companion discovery, Worksuite session fallback, and formula-safe
// RFC 4180 CSV utilities for addon-uptime.
//
// Companion add-ons discovered via ctx.fetch:
// - statuspage (statuspage.samples.railgrid.ai): correlated incidents
// - runbooks (runbooks.samples.railgrid.ai): correlated remediation runbooks
import type { MonitorSummary, UptimeMonitor } from '../addon'
import type { UptimeContext } from '../context'

export interface StatusIncidentLite {
  name: string
  title: string
  impact: string
  status: string
  affectedComponents: string[]
  startedAt: string
}

export interface StatuspageDirectory {
  available: boolean
  reason?: string
  incidents: StatusIncidentLite[]
  activeCount: number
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

function unavailableHttpReason(status: number): string {
  if (status === 404) return 'not bound in this workspace'
  if (status === 401 || status === 403) return 'permission not granted'
  return `HTTP ${status}`
}

async function listClusterItems(
  ctx: Pick<UptimeContext, 'fetch' | 'cluster'>,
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

export async function loadStatuspageDirectory(
  ctx: Pick<UptimeContext, 'fetch' | 'cluster'>,
): Promise<StatuspageDirectory> {
  const res = await listClusterItems(ctx, 'statuspage.samples.railgrid.ai', 'v1alpha1', 'statusincidents')
  if (!res.ok) {
    return { available: false, reason: res.reason, incidents: [], activeCount: 0 }
  }
  const incidents: StatusIncidentLite[] = res.items
    .map(raw => ({
      name: String(raw?.metadata?.name ?? ''),
      title: String(raw?.spec?.title ?? raw?.metadata?.name ?? ''),
      impact: String(raw?.spec?.impact ?? 'minor'),
      status: String(raw?.spec?.status ?? 'investigating'),
      affectedComponents: Array.isArray(raw?.spec?.affectedComponents)
        ? raw.spec.affectedComponents.map(String)
        : [],
      startedAt: String(raw?.spec?.startedAt ?? raw?.metadata?.creationTimestamp ?? ''),
    }))
    .filter(inc => inc.name)
  const activeCount = incidents.filter(inc => inc.status !== 'resolved').length
  return { available: true, incidents, activeCount }
}

export async function loadRunbooksDirectory(
  ctx: Pick<UptimeContext, 'fetch' | 'cluster'>,
): Promise<RunbooksDirectory> {
  const res = await listClusterItems(ctx, 'runbooks.samples.railgrid.ai', 'v1alpha1', 'runbooks')
  if (!res.ok) {
    return { available: false, reason: res.reason, runbooks: [] }
  }
  const runbooks: RunbookLite[] = res.items
    .map(raw => ({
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
    }))
    .filter(rb => rb.name)
  return { available: true, runbooks }
}

const STOP_WORDS = new Set([
  'the', 'and', 'for', 'with', 'from', 'into', 'that', 'this',
  'http', 'https', 'tcp', 'dns', 'ssl', 'tls', 'prod', 'edge', 'check', 'probe', 'service',
])

export function extractMonitorKeywords(input: {
  name?: string
  displayName?: string
  target?: string
  tags?: string[]
}): Set<string> {
  const tokens = new Set<string>()
  const addText = (s?: string) => {
    if (!s) return
    for (const part of s.toLowerCase().split(/[^a-z0-9]+/)) {
      if (part.length >= 3 && !STOP_WORDS.has(part)) tokens.add(part)
    }
  }
  addText(input.name)
  addText(input.displayName)
  for (const t of input.tags ?? []) addText(t)
  if (input.target) {
    const cleaned = input.target.replace(/^https?:\/\//i, '').split('/')[0]
    addText(cleaned)
  }
  return tokens
}

export function correlateStatusIncidents(
  dir: StatuspageDirectory | null,
  monitor: UptimeMonitor | MonitorSummary,
): StatusIncidentLite[] {
  if (!dir || !dir.available) return []
  const meta = 'metadata' in monitor
    ? {
        name: monitor.metadata.name,
        displayName: monitor.spec?.displayName,
        target: monitor.spec?.target,
        tags: monitor.spec?.tags,
      }
    : {
        name: monitor.name,
        displayName: monitor.displayName,
        target: monitor.target,
        tags: monitor.tags,
      }
  const keywords = extractMonitorKeywords(meta)
  if (keywords.size === 0) return []
  return dir.incidents
    .filter(inc => {
      const hay = `${inc.name} ${inc.title} ${inc.affectedComponents.join(' ')}`.toLowerCase()
      for (const kw of keywords) {
        if (hay.includes(kw)) return true
      }
      return false
    })
    .sort((a, b) => {
      const aActive = a.status !== 'resolved' ? 0 : 1
      const bActive = b.status !== 'resolved' ? 0 : 1
      if (aActive !== bActive) return aActive - bActive
      return b.startedAt.localeCompare(a.startedAt)
    })
    .slice(0, 6)
}

export function correlateRunbooks(
  dir: RunbooksDirectory | null,
  monitor: UptimeMonitor | MonitorSummary,
): RunbookLite[] {
  if (!dir || !dir.available) return []
  const meta = 'metadata' in monitor
    ? {
        name: monitor.metadata.name,
        displayName: monitor.spec?.displayName,
        target: monitor.spec?.target,
        tags: monitor.spec?.tags,
      }
    : {
        name: monitor.name,
        displayName: monitor.displayName,
        target: monitor.target,
        tags: monitor.tags,
      }
  const keywords = extractMonitorKeywords(meta)
  if (keywords.size === 0) return []
  return dir.runbooks
    .map(rb => {
      let score = 0
      const service = rb.service.toLowerCase()
      for (const kw of keywords) {
        if (service && (service === kw || service.includes(kw))) score += 6
        const hay = `${rb.name} ${rb.title} ${rb.tags.join(' ')}`.toLowerCase()
        if (hay.includes(kw)) score += 2
      }
      return { rb, score }
    })
    .filter(x => x.score > 0)
    .sort((a, b) => b.score - a.score || a.rb.title.localeCompare(b.rb.title))
    .map(x => x.rb)
    .slice(0, 6)
}

export function statuspageIncidentHref(ctx: Pick<UptimeContext, 'cluster'>, incidentName: string): string {
  return `/clusters/${encodeURIComponent(ctx.cluster)}/addons/statuspage/incidents/${encodeURIComponent(incidentName)}`
}

export function runbookHref(ctx: Pick<UptimeContext, 'cluster'>, runbookName: string): string {
  return `/clusters/${encodeURIComponent(ctx.cluster)}/addons/runbooks/runbooks/${encodeURIComponent(runbookName)}`
}

export function worksuiteDocumentHref(ctx: Pick<UptimeContext, 'cluster'>, docName: string): string {
  return `/clusters/${encodeURIComponent(ctx.cluster)}/addons/worksuite/documents/${encodeURIComponent(docName)}`
}

export function factoryWorkItemHref(ctx: Pick<UptimeContext, 'cluster'>, workItemName: string): string {
  return `/clusters/${encodeURIComponent(ctx.cluster)}/addons/factory/workitems/${encodeURIComponent(workItemName)}`
}

// Publish a Worksuite Document directly with the signed-in user's session via
// virtual documentlibraries/{library}/create-document (no pre-GET).
export async function publishWorksuiteDocumentWithSession(
  ctx: Pick<UptimeContext, 'fetch' | 'cluster'>,
  input: { library?: string; name?: string; title: string; markdown: string },
): Promise<{ document: string; title: string; library: string }> {
  const library = (input.library || 'default').trim() || 'default'
  const path = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/${encodeURIComponent(library)}/create-document`
  const res = await ctx.fetch(path, {
    method: 'POST',
    headers: {
      Accept: 'application/json',
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({
      input: {
        name: input.name || undefined,
        title: input.title,
        markdown: input.markdown,
      },
    }),
  })
  const text = await res.text()
  let parsed: { result?: { document?: { name?: string; title?: string } }; error?: { message?: string }; message?: string } = {}
  try {
    parsed = text ? JSON.parse(text) : {}
  } catch {
    // non-JSON response handled below
  }
  if (!res.ok || parsed.error) {
    throw new Error(parsed.error?.message || parsed.message || `Worksuite create-document failed (HTTP ${res.status})`)
  }
  return {
    document: parsed.result?.document?.name || input.name || 'document',
    title: parsed.result?.document?.title || input.title,
    library,
  }
}

// Formula-safe RFC 4180 CSV escaping.
// Neutralizes spreadsheet formula injection by prefixing values that start with
// =, +, -, @, \t, \r, \n, or leading whitespace with a single quote (').
const FORMULA_PREFIX_RE = /^[=+\-@\t\r\n\s]/

export function csvCell(raw: unknown): string {
  const str = raw === null || raw === undefined ? '' : String(raw)
  const neutralized = str.length > 0 && FORMULA_PREFIX_RE.test(str) ? `'${str}` : str
  if (/[",\r\n]/.test(neutralized)) {
    return `"${neutralized.replace(/"/g, '""')}"`
  }
  return neutralized
}

export function buildCSV(headers: string[], rows: unknown[][]): string {
  const lines = [headers.map(csvCell).join(',')]
  for (const row of rows) {
    lines.push(row.map(csvCell).join(','))
  }
  return `${lines.join('\r\n')}\r\n`
}

export function downloadTextFile(filename: string, content: string, mimeType = 'text/plain;charset=utf-8'): void {
  const blob = new Blob([content], { type: mimeType })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.style.display = 'none'
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
