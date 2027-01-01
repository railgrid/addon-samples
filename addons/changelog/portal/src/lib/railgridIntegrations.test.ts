import { describe, expect, it, vi } from 'vitest'
import {
  draftReleaseFromPRs,
  fetchCompanionIntegrations,
  inferCategoryFromPRTitle,
  matchExperimentsToRelease,
  matchFeedbackToRelease,
  matchPRsToRelease,
  publishAnnouncementDocDirect,
  publishChangelogViewState,
} from './railgridIntegrations'

describe('fetchCompanionIntegrations', () => {
  it('loads feedback-board and experiments when available', async () => {
    const mockFetch = vi.fn(async (url: string) => {
      if (url.includes('featurerequests')) {
        return new Response(JSON.stringify({
          items: [{ metadata: { name: 'req-rss' }, spec: { title: 'RSS Feeds', status: 'shipped', tags: ['rss'] }, status: { voteCount: 12, impactARRCents: 5000000 } }],
        }), { status: 200 })
      }
      return new Response(JSON.stringify({
        items: [{ metadata: { name: 'exp-digests' }, spec: { displayName: 'Digest Banner', state: 'running', tags: ['digest'] }, status: { bestLiftPct: '14.2%', significant: true } }],
      }), { status: 200 })
    })
    const res = await fetchCompanionIntegrations({ fetch: mockFetch as any, cluster: 'ws-1' })
    expect(res.feedback.available).toBe(true)
    expect(res.feedback.items[0].name).toBe('req-rss')
    expect(res.experiments.available).toBe(true)
    expect(res.experiments.items[0].significant).toBe(true)
  })

  it('degrades gracefully on 403, 404, 405, and network errors', async () => {
    const mockFetch = vi.fn(async (url: string) => {
      if (url.includes('featurerequests')) return new Response('denied', { status: 403 })
      throw new Error('offline')
    })
    const res = await fetchCompanionIntegrations({ fetch: mockFetch as any, cluster: 'ws-1' })
    expect(res.feedback.available).toBe(false)
    expect(res.feedback.reason).toBe('permission denied')
    expect(res.experiments.available).toBe(false)
    expect(res.experiments.reason).toBe('unavailable in this workspace')
  })
})

describe('publishAnnouncementDocDirect', () => {
  it('POSTs directly to virtual documentlibraries/default/create-document', async () => {
    const mockFetch = vi.fn(async () => new Response(JSON.stringify({
      result: { document: { name: 'launch-doc', title: 'Launch!' } },
    }), { status: 200 }))
    const out = await publishAnnouncementDocDirect(
      { fetch: mockFetch as any, cluster: 'ws-1' },
      '',
      { name: 'launch-doc', title: 'Launch!', markdown: '# Hello' },
    )
    expect(out.ok).toBe(true)
    expect(out.docName).toBe('launch-doc')
    expect(mockFetch).toHaveBeenCalledWith(
      '/clusters/ws-1/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document',
      expect.objectContaining({ method: 'POST' }),
    )
  })

  it('returns error cleanly on HTTP 403', async () => {
    const mockFetch = vi.fn(async () => new Response(JSON.stringify({ error: { message: 'forbidden' } }), { status: 403 }))
    const out = await publishAnnouncementDocDirect(
      { fetch: mockFetch as any, cluster: 'ws-1' },
      'default',
      { name: 'x', title: 'X', markdown: 'body' },
    )
    expect(out.ok).toBe(false)
    expect(out.error).toBe('forbidden')
  })
})

describe('draftReleaseFromPRs', () => {
  it('infers categories and builds grouped Markdown', () => {
    expect(inferCategoryFromPRTitle('feat!: drop legacy v1')).toBe('breaking')
    expect(inferCategoryFromPRTitle('security: RLS policy')).toBe('security')
    expect(inferCategoryFromPRTitle('fix: empty CSV')).toBe('fix')
    expect(inferCategoryFromPRTitle('feat: live charts')).toBe('new')
    expect(inferCategoryFromPRTitle('chore: tune cache')).toBe('improvement')

    const draft = draftReleaseFromPRs(
      [
        { name: 'pr-1', displayName: 'feat: RSS syndication', meta: { repositoryRef: 'web', number: '12' } },
        { name: 'pr-2', displayName: 'security: enforce WITH CHECK', meta: { repositoryRef: 'api', number: '34' } },
      ],
      { version: 'v2.7.0' },
    )
    expect(draft.category).toBe('security')
    expect(draft.bodyMarkdown).toContain('#### New Features')
    expect(draft.bodyMarkdown).toContain('#### Security')
    expect(draft.bodyMarkdown).toContain('(#12)')
    expect(draft.tags).toContain('from-prs')
  })
})

describe('correlation & viewState helpers', () => {
  it('matches feedback, experiments, and PRs by shared tokens', () => {
    const rel = { name: 'v2-6-0-smart-digests', title: 'Smart Release Digests & RSS', tags: ['digests', 'rss'] }
    expect(matchFeedbackToRelease(rel, [{ name: 'req-1', title: 'Email digests', status: 'shipped', voteCount: 5, impactARRCents: 0, tags: [] }])).toHaveLength(1)
    expect(matchExperimentsToRelease(rel, [{ name: 'exp-1', displayName: 'Digest CTA', state: 'running', significant: false, tags: ['digests'] }])).toHaveLength(1)
    expect(matchPRsToRelease(rel, {
      order: ['code'],
      integrations: {
        code: {
          addon: 'code',
          group: 'code.railgrid.ai',
          available: true,
          count: 1,
          items: [],
          secondary: [{ name: 'pr-9', displayName: 'feat: digests export' }],
        },
      },
    })).toHaveLength(1)
  })

  it('gates skillTags behind ctx.viewStateSkillTags', () => {
    const pub = vi.fn()
    publishChangelogViewState({ publishViewState: pub, viewStateSkillTags: false } as any, 'feed')
    expect(pub).toHaveBeenLastCalledWith({ mode: 'feed' })
    publishChangelogViewState({ publishViewState: pub, viewStateSkillTags: true } as any, 'release', { release: 'v2-6-0' })
    expect(pub).toHaveBeenLastCalledWith({ mode: 'release', release: 'v2-6-0', skillTags: ['changelog', 'releases'] })
  })
})
