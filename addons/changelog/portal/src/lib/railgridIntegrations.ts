import {
  slugify,
  type IntegrationResource,
  type IntegrationsResponse,
  type ReleaseCategory,
} from '../addon'
import type { ChangelogContext } from '../context'

export interface FeedbackSummary {
  name: string
  title: string
  status: string
  voteCount: number
  impactARRCents: number
  tags: string[]
}

export interface ExperimentSummary {
  name: string
  displayName: string
  state: string
  featureFlagKey?: string
  bestLiftPct?: string
  significant: boolean
  tags: string[]
}

export interface CompanionIntegrations {
  feedback: {
    available: boolean
    items: FeedbackSummary[]
    reason?: string
  }
  experiments: {
    available: boolean
    items: ExperimentSummary[]
    reason?: string
  }
}

export function emptyCompanions(): CompanionIntegrations {
  return {
    feedback: { available: false, items: [], reason: 'not checked' },
    experiments: { available: false, items: [], reason: 'not checked' },
  }
}

async function fetchOptionalList(
  ctx: Pick<ChangelogContext, 'fetch' | 'cluster'>,
  path: string,
): Promise<{ ok: boolean; items: Array<Record<string, any>>; reason?: string }> {
  if (!ctx.cluster) return { ok: false, items: [], reason: 'no workspace selected' }
  try {
    const res = await ctx.fetch(`/clusters/${encodeURIComponent(ctx.cluster)}${path}`, {
      method: 'GET',
      headers: { Accept: 'application/json' },
    })
    if (!res.ok) {
      if (res.status === 401 || res.status === 403) {
        return { ok: false, items: [], reason: 'permission denied' }
      }
      if (res.status === 404 || res.status === 405) {
        return { ok: false, items: [], reason: 'not bound in this workspace' }
      }
      return { ok: false, items: [], reason: `HTTP ${res.status}` }
    }
    const body = await res.json()
    const items = Array.isArray(body?.items) ? body.items : []
    return { ok: true, items }
  } catch {
    return { ok: false, items: [], reason: 'unavailable in this workspace' }
  }
}

export async function fetchCompanionIntegrations(
  ctx: Pick<ChangelogContext, 'fetch' | 'cluster'>,
): Promise<CompanionIntegrations> {
  const [fbRes, expRes] = await Promise.all([
    fetchOptionalList(ctx, '/apis/feedback.samples.railgrid.ai/v1alpha1/featurerequests'),
    fetchOptionalList(ctx, '/apis/experiments.samples.railgrid.ai/v1alpha1/experiments'),
  ])

  const feedbackItems: FeedbackSummary[] = fbRes.ok
    ? fbRes.items
        .map(raw => ({
          name: String(raw?.metadata?.name || ''),
          title: String(raw?.spec?.title || raw?.metadata?.name || ''),
          status: String(raw?.spec?.status || 'open').toLowerCase(),
          voteCount: Number(raw?.status?.voteCount || 0),
          impactARRCents: Number(raw?.status?.impactARRCents || 0),
          tags: Array.isArray(raw?.spec?.tags) ? raw.spec.tags.map((t: unknown) => String(t).toLowerCase()) : [],
        }))
        .filter(item => !!item.name)
    : []

  const experimentItems: ExperimentSummary[] = expRes.ok
    ? expRes.items
        .map(raw => ({
          name: String(raw?.metadata?.name || ''),
          displayName: String(raw?.spec?.displayName || raw?.metadata?.name || ''),
          state: String(raw?.spec?.state || 'draft').toLowerCase(),
          featureFlagKey: raw?.spec?.featureFlagKey ? String(raw.spec.featureFlagKey) : undefined,
          bestLiftPct: raw?.status?.bestLiftPct ? String(raw.status.bestLiftPct) : undefined,
          significant: raw?.status?.significant === true,
          tags: Array.isArray(raw?.spec?.tags) ? raw.spec.tags.map((t: unknown) => String(t).toLowerCase()) : [],
        }))
        .filter(item => !!item.name)
    : []

  return {
    feedback: {
      available: fbRes.ok,
      items: feedbackItems,
      reason: fbRes.ok ? undefined : fbRes.reason,
    },
    experiments: {
      available: expRes.ok,
      items: experimentItems,
      reason: expRes.ok ? undefined : expRes.reason,
    },
  }
}

export interface DirectPublishResult {
  ok: boolean
  docName?: string
  title?: string
  error?: string
}

/**
 * Fallback calling Worksuite directly with the signed-in user's session via ctx.fetch.
 * Uses the virtual `documentlibraries/default/create-document` verb directly.
 */
export async function publishAnnouncementDocDirect(
  ctx: Pick<ChangelogContext, 'fetch' | 'cluster'>,
  library: string,
  payload: { name: string; title: string; markdown: string },
): Promise<DirectPublishResult> {
  if (!ctx.cluster) return { ok: false, error: 'No workspace selected.' }
  const lib = encodeURIComponent(library.trim() || 'default')
  const url = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/${lib}/create-document`
  try {
    const res = await ctx.fetch(url, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ input: payload }),
    })
    const text = await res.text()
    let body: { result?: { document?: { name?: string; title?: string } }; error?: { message?: string }; message?: string } = {}
    try {
      body = text ? JSON.parse(text) : {}
    } catch {
      // non-JSON body
    }
    if (!res.ok || body.error) {
      return {
        ok: false,
        error: body.error?.message || body.message || `Worksuite returned HTTP ${res.status} ${res.statusText}`.trim(),
      }
    }
    return {
      ok: true,
      docName: body.result?.document?.name || payload.name,
      title: body.result?.document?.title || payload.title,
    }
  } catch (err) {
    return {
      ok: false,
      error: err instanceof Error ? err.message : String(err),
    }
  }
}

export function inferCategoryFromPRTitle(title: string): ReleaseCategory {
  const lower = title.toLowerCase().trim()
  if (lower.includes('breaking') || lower.startsWith('feat!:') || lower.startsWith('fix!:') || lower.includes('deprecat')) {
    return 'breaking'
  }
  if (lower.startsWith('sec') || lower.includes('cve') || lower.includes('security') || lower.includes('rls') || lower.includes('auth')) {
    return 'security'
  }
  if (lower.startsWith('fix') || lower.startsWith('bug') || lower.includes('hotfix')) {
    return 'fix'
  }
  if (lower.startsWith('feat') || lower.startsWith('add ') || lower.includes('launch') || lower.includes('new ')) {
    return 'new'
  }
  return 'improvement'
}

export interface DraftFromPRsResult {
  name: string
  title: string
  summary: string
  category: ReleaseCategory
  tags: string[]
  bodyMarkdown: string
}

export function draftReleaseFromPRs(
  prs: IntegrationResource[],
  opts: { version?: string; title?: string } = {},
): DraftFromPRsResult {
  const rank: Record<ReleaseCategory, number> = {
    breaking: 5,
    security: 4,
    new: 3,
    fix: 2,
    improvement: 1,
  }
  const buckets: Record<ReleaseCategory, IntegrationResource[]> = {
    new: [],
    improvement: [],
    fix: [],
    security: [],
    breaking: [],
  }
  let topCat: ReleaseCategory = 'improvement'
  const tags = new Set<string>(['from-prs'])

  for (const pr of prs) {
    const label = pr.displayName || pr.name
    const cat = inferCategoryFromPRTitle(label)
    buckets[cat].push(pr)
    if (rank[cat] > rank[topCat]) topCat = cat
    if (pr.meta?.repositoryRef) {
      tags.add(slugify(pr.meta.repositoryRef).slice(0, 24))
    }
  }

  const version = (opts.version || '').trim()
  const title = (opts.title || '').trim() || (
    prs.length === 1
      ? (prs[0].displayName || prs[0].name)
      : version
        ? `${version} Release Highlights (${prs.length} PRs)`
        : `Release Highlights (${prs.length} PRs)`
  )
  const summary = `Drafted from ${prs.length} workspace pull request${prs.length === 1 ? '' : 's'}.`

  const sections: Array<{ key: ReleaseCategory; heading: string }> = [
    { key: 'new', heading: 'New Features' },
    { key: 'improvement', heading: 'Improvements' },
    { key: 'fix', heading: 'Fixes' },
    { key: 'security', heading: 'Security' },
    { key: 'breaking', heading: 'Breaking Changes' },
  ]
  const lines: string[] = ['### Highlights', '']
  for (const sec of sections) {
    if (!buckets[sec.key].length) continue
    lines.push(`#### ${sec.heading}`)
    for (const pr of buckets[sec.key]) {
      const prTitle = pr.displayName || pr.name
      const num = pr.meta?.number && pr.meta.number !== '0' ? ` (#${pr.meta.number})` : ''
      const repo = pr.meta?.repositoryRef ? ` — \`${pr.meta.repositoryRef}\`` : ''
      lines.push(`- **${prTitle}**${num}${repo}`)
    }
    lines.push('')
  }

  const prefix = version ? `${version}-` : 'rel-'
  return {
    name: slugify(prefix + title) || 'release-draft',
    title,
    summary,
    category: topCat,
    tags: [...tags].filter(Boolean).slice(0, 12),
    bodyMarkdown: lines.join('\n').trim(),
  }
}

const STOP_WORDS = new Set(['the', 'and', 'for', 'with', 'from', 'into', 'this', 'that', 'new', 'fix', 'feat', 'release', 'notes', 'preview'])

function tokensFor(text: string, tags: string[] = []): string[] {
  return [...new Set(
    [text, ...tags]
      .join(' ')
      .toLowerCase()
      .split(/[^a-z0-9]+/)
      .filter(t => t.length >= 4 && !STOP_WORDS.has(t)),
  )]
}

export function matchFeedbackToRelease(
  release: { name: string; title?: string; tags?: string[] },
  items: FeedbackSummary[],
): FeedbackSummary[] {
  if (!items.length) return []
  const tokens = tokensFor(`${release.name} ${release.title || ''}`, release.tags)
  if (!tokens.length) return []
  return items.filter(it => {
    const hay = `${it.name} ${it.title} ${it.tags.join(' ')}`.toLowerCase()
    return tokens.some(tok => hay.includes(tok))
  })
}

export function matchExperimentsToRelease(
  release: { name: string; title?: string; tags?: string[] },
  items: ExperimentSummary[],
): ExperimentSummary[] {
  if (!items.length) return []
  const tokens = tokensFor(`${release.name} ${release.title || ''}`, release.tags)
  if (!tokens.length) return []
  return items.filter(it => {
    const hay = `${it.name} ${it.displayName} ${it.featureFlagKey || ''} ${it.tags.join(' ')}`.toLowerCase()
    return tokens.some(tok => hay.includes(tok))
  })
}

export function matchPRsToRelease(
  release: { name: string; title?: string; tags?: string[] },
  integrations: IntegrationsResponse | null,
): IntegrationResource[] {
  const prs = integrations?.integrations?.code?.secondary ?? []
  if (!prs.length) return []
  const tokens = tokensFor(`${release.name} ${release.title || ''}`, release.tags)
  if (!tokens.length) return []
  return prs.filter(pr => {
    const hay = `${pr.name} ${pr.displayName || ''} ${pr.subtitle || ''} ${pr.meta?.branch || ''}`.toLowerCase()
    return tokens.some(tok => hay.includes(tok))
  })
}

export function publishChangelogViewState(
  ctx: ChangelogContext | null | undefined,
  mode: string,
  extra?: Record<string, string>,
): void {
  if (!ctx || typeof ctx.publishViewState !== 'function') return
  const payload: Record<string, unknown> = {
    mode,
    ...(extra ?? {}),
  }
  if (ctx.viewStateSkillTags === true) {
    payload.skillTags = ['changelog', 'releases']
  }
  ctx.publishViewState(payload as any)
}
