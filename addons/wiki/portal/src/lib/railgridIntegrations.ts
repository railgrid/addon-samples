// Companion cross-addon integration helpers (addon-runbooks via ctx.fetch),
// Worksuite browser-session fallback publishing, formula-safe RFC 4180 CSV
// export, Markdown download/copy utilities, and view-state skill tag publishing.

import { estimateReadingMinutes, type DocPage, type Space } from '../addon'
import type { WikiContext } from '../context'

export const RUNBOOKS_GROUP = 'runbooks.samples.railgrid.ai'
export const RUNBOOKS_VERSION = 'v1alpha1'
export const WORKSUITE_GROUP = 'worksuite.railgrid.ai'
export const WORKSUITE_VERSION = 'v1alpha1'

export interface RunbookRecord {
  name: string
  title: string
  service: string
  owner?: string
  severity?: string
  category?: string
  description?: string
  tags: string[]
  active: boolean
  stepCount: number
}

export interface RunbooksDirectory {
  available: boolean
  reason?: string
  runbooks: RunbookRecord[]
}

export interface SessionPublishInput {
  library?: string
  slug: string
  title: string
  markdown: string
}

export interface SessionPublishResult {
  ok: boolean
  documentName?: string
  title?: string
  error?: string
}

interface RawKubeList {
  items?: Array<{
    metadata?: { name?: string }
    spec?: Record<string, unknown>
  }>
}

function asStr(v: unknown): string {
  return typeof v === 'string' ? v.trim() : ''
}

function asStrArray(v: unknown): string[] {
  if (!Array.isArray(v)) return []
  return v.map(item => asStr(item)).filter(Boolean)
}

const runbooksCache = new Map<string, { at: number; data: RunbooksDirectory }>()
const CACHE_TTL_MS = 30_000

export function resetRunbooksCache(): void {
  runbooksCache.clear()
}

/**
 * Probes companion addon-runbooks (runbooks.samples.railgrid.ai) through the
 * signed-in user's ctx.fetch so wiki docs can correlate operational runbooks.
 * Degrades cleanly to { available: false } on 401/403/404/network errors.
 */
export async function probeRunbooksDirectory(
  ctx: Pick<WikiContext, 'fetch' | 'cluster'>,
  options?: { force?: boolean },
): Promise<RunbooksDirectory> {
  if (!ctx.cluster) {
    return { available: false, reason: 'No workspace selected', runbooks: [] }
  }
  const cached = runbooksCache.get(ctx.cluster)
  if (!options?.force && cached && Date.now() - cached.at < CACHE_TTL_MS) {
    return cached.data
  }
  const path = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/${RUNBOOKS_GROUP}/${RUNBOOKS_VERSION}/runbooks`
  try {
    const res = await ctx.fetch(path, {
      method: 'GET',
      credentials: 'same-origin',
      headers: { Accept: 'application/json' },
    })
    if (!res.ok) {
      const data: RunbooksDirectory = {
        available: false,
        reason: res.status === 403 || res.status === 401 ? 'Runbooks access forbidden' : 'Runbooks not bound in this workspace',
        runbooks: [],
      }
      runbooksCache.set(ctx.cluster, { at: Date.now(), data })
      return data
    }
    const json = (await res.json()) as RawKubeList
    const items = Array.isArray(json.items) ? json.items : []
    const runbooks: RunbookRecord[] = items
      .map((item): RunbookRecord | null => {
        const spec = item.spec ?? {}
        const name = asStr(item.metadata?.name)
        if (!name) return null
        const steps = Array.isArray(spec.steps) ? spec.steps : []
        return {
          name,
          title: asStr(spec.title) || name,
          service: asStr(spec.service),
          owner: asStr(spec.owner) || undefined,
          severity: asStr(spec.severity) || undefined,
          category: asStr(spec.category) || undefined,
          description: asStr(spec.description) || undefined,
          tags: asStrArray(spec.tags),
          active: spec.active !== false,
          stepCount: steps.length,
        }
      })
      .filter((r): r is RunbookRecord => r !== null)
      .sort((a, b) => a.title.localeCompare(b.title))

    const data: RunbooksDirectory = { available: true, runbooks }
    runbooksCache.set(ctx.cluster, { at: Date.now(), data })
    return data
  } catch {
    const data: RunbooksDirectory = { available: false, reason: 'Runbooks unavailable', runbooks: [] }
    runbooksCache.set(ctx.cluster, { at: Date.now(), data })
    return data
  }
}

/**
 * Matches operational runbooks to a wiki DocPage by title, slug, space, tags,
 * or explicit mentions inside the Markdown body.
 */
export function correlateRunbooksForPage(page: DocPage | null | undefined, runbooks: readonly RunbookRecord[]): RunbookRecord[] {
  if (!page || !runbooks.length) return []
  const hay = [
    page.metadata.name,
    page.spec?.title ?? '',
    page.spec?.spaceRef ?? '',
    page.spec?.summary ?? '',
    ...(page.spec?.tags ?? []),
    (page.spec?.bodyMarkdown ?? '').slice(0, 4000),
  ]
    .join(' ')
    .toLowerCase()

  const scored: Array<{ rb: RunbookRecord; score: number }> = []
  for (const rb of runbooks) {
    let score = 0
    const nameTok = rb.name.toLowerCase()
    if (nameTok && hay.includes(nameTok)) score += 6
    if (rb.service && hay.includes(rb.service.toLowerCase())) score += 4
    if (rb.category && hay.includes(rb.category.toLowerCase())) score += 2
    for (const tag of rb.tags) {
      if (tag.length >= 3 && hay.includes(tag.toLowerCase())) score += 2
    }
    const pageTags = (page.spec?.tags ?? []).map(t => t.toLowerCase())
    if (pageTags.includes('sre') || pageTags.includes('incident') || pageTags.includes('runbook')) {
      score += 1
    }
    if (score > 0) scored.push({ rb, score })
  }
  return scored
    .sort((a, b) => b.score - a.score || a.rb.title.localeCompare(b.rb.title))
    .slice(0, 5)
    .map(entry => entry.rb)
}

/**
 * Fallback direct publish to Worksuite using the signed-in browser session
 * (ctx.fetch) when the add-on backend identity cannot invoke create-document.
 */
export async function publishWorksuiteDocWithSession(
  ctx: Pick<WikiContext, 'fetch' | 'cluster'>,
  input: SessionPublishInput,
): Promise<SessionPublishResult> {
  if (!ctx.cluster) {
    return { ok: false, error: 'No workspace selected.' }
  }
  const lib = (input.library || 'default').trim() || 'default'
  const path = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/${WORKSUITE_GROUP}/${WORKSUITE_VERSION}/documentlibraries/${encodeURIComponent(lib)}/create-document`
  try {
    const res = await ctx.fetch(path, {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        input: {
          name: input.slug,
          title: input.title,
          markdown: input.markdown,
        },
      }),
    })
    const text = await res.text()
    let body: {
      result?: { document?: { name?: string; title?: string } }
      error?: { message?: string }
      message?: string
    } = {}
    try {
      body = text ? JSON.parse(text) : {}
    } catch {
      // Fallback to status text below.
    }
    if (!res.ok || body.error) {
      return {
        ok: false,
        error: body.error?.message || body.message || `Worksuite returned ${res.status} ${res.statusText}`.trim(),
      }
    }
    return {
      ok: true,
      documentName: body.result?.document?.name || input.slug,
      title: body.result?.document?.title || input.title,
    }
  } catch (err) {
    return {
      ok: false,
      error: err instanceof Error ? err.message : String(err),
    }
  }
}

/**
 * Formula-safe RFC 4180 CSV cell escaping. Neutralizes leading =, +, -, @,
 * tab, CR, LF, and whitespace-prefixed formulas so spreadsheet apps never execute cells.
 */
export function csvCell(value: unknown): string {
  const raw = value === null || value === undefined ? '' : String(value)
  const neutralized = /^[\s]*[=+\-@\t\r\n]/.test(raw) ? `'${raw}` : raw
  if (/[",\r\n]/.test(neutralized)) {
    return `"${neutralized.replace(/"/g, '""')}"`
  }
  return neutralized
}

export function buildPagesCsv(pages: readonly DocPage[], spaces: readonly Space[]): string {
  const spaceMap = new Map(spaces.map(s => [s.metadata.name, s.spec?.displayName || s.metadata.name]))
  const header = ['Name', 'Title', 'Space', 'State', 'Version', 'ReadingMinutes', 'Views', 'Author', 'Pinned', 'Tags', 'Summary', 'LastEditedAt']
  const lines = [header.map(csvCell).join(',')]
  for (const p of pages) {
    const row = [
      p.metadata.name,
      p.spec?.title || p.metadata.name,
      spaceMap.get(p.spec?.spaceRef ?? '') || p.spec?.spaceRef || '',
      p.spec?.state || 'draft',
      p.status?.currentVersion ?? 0,
      estimateReadingMinutes(p.spec?.bodyMarkdown),
      p.status?.viewCount ?? 0,
      p.spec?.author || '',
      p.spec?.pinned ? 'yes' : 'no',
      (p.spec?.tags ?? []).join('; '),
      p.spec?.summary || '',
      p.status?.lastEditedAt || p.metadata.creationTimestamp || '',
    ]
    lines.push(row.map(csvCell).join(','))
  }
  return lines.join('\r\n') + '\r\n'
}

export function buildPageMarkdownExport(page: DocPage): string {
  const lines: string[] = []
  const title = page.spec?.title || page.metadata.name
  lines.push(`# ${title}`)
  lines.push('')
  lines.push(`- **Slug:** \`${page.metadata.name}\``)
  lines.push(`- **Space:** \`${page.spec?.spaceRef || 'unassigned'}\``)
  lines.push(`- **State:** ${page.spec?.state || 'draft'}`)
  if (page.spec?.author) lines.push(`- **Author:** ${page.spec.author}`)
  if (page.spec?.tags?.length) lines.push(`- **Tags:** ${page.spec.tags.join(', ')}`)
  if (page.spec?.summary) {
    lines.push('')
    lines.push(`> ${page.spec.summary}`)
  }
  lines.push('')
  lines.push('---')
  lines.push('')
  lines.push((page.spec?.bodyMarkdown ?? '').trim() || '_No content yet._')
  lines.push('')
  return lines.join('\n')
}

export function downloadTextFile(filename: string, content: string, mime = 'text/plain;charset=utf-8'): void {
  const blob = new Blob([content], { type: mime })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // Fallback below.
  }
  try {
    const area = document.createElement('textarea')
    area.value = text
    area.setAttribute('readonly', '')
    area.style.position = 'fixed'
    area.style.opacity = '0'
    document.body.appendChild(area)
    area.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(area)
    return ok
  } catch {
    return false
  }
}

/**
 * Publishes bounded live editor/reader view state so the Workspace Assistant
 * can activate the wiki-knowledge skill. Always gates skillTags strictly on
 * ctx.viewStateSkillTags === true so older hosts never drop the view state.
 */
export function publishWikiViewState(
  ctx: WikiContext | null | undefined,
  mode: 'pages' | 'detail' | 'spaces' | 'edit',
  detail?: { pageName?: string; spaceRef?: string },
): void {
  if (!ctx || typeof ctx.publishViewState !== 'function') return
  const payload: Record<string, unknown> = {
    mode,
    ...(detail?.pageName ? { selection: { page: detail.pageName, ...(detail.spaceRef ? { space: detail.spaceRef } : {}) } } : {}),
  }
  if (ctx.viewStateSkillTags === true) {
    payload.skillTags = ['wiki', 'docs']
  }
  ctx.publishViewState(payload as Parameters<NonNullable<WikiContext['publishViewState']>>[0])
}
