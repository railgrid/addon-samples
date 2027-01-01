// Every network request goes strictly through ctx.fetch so credentials stay
// managed by the host Console. Every verb POST wraps its payload in {"input": ...}.

import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  engagementEndpoint,
  feedEndpoint,
  integrationsEndpoint,
  newProductArea,
  newReleaseNote,
  overviewEndpoint,
  productAreasRef,
  releaseNotesRef,
  type AnnouncementDocInput,
  type AnnouncementDocResult,
  type EngagementResponse,
  type FeedResponse,
  type IntegrationsResponse,
  type OverviewResponse,
  type ProductArea,
  type ReactionEmoji,
  type ReactionSummary,
  type ReleaseNote,
  type SubscriberItem,
  type ViewSource,
} from './addon'
import type { ChangelogContext } from './context'

export interface FeedQuery {
  state?: string
  category?: string
  area?: string
  audience?: string
  q?: string
  limit?: number
}

export interface EngagementQuery {
  days?: number
  limit?: number
  area?: string
}

export interface ReactResult {
  releaseName: string
  emoji: ReactionEmoji
  added: boolean
  reactionCount: number
  reactions: ReactionSummary[]
}

export interface RecordViewResult {
  releaseName: string
  viewCount: number
}

export interface SubscribeResult {
  subscriber: SubscriberItem
  created: boolean
}

export interface ChangelogAPI {
  kube: KubeClient
  listAreas(): Promise<ProductArea[]>
  createArea(area: ProductArea): Promise<ProductArea>
  updateArea(area: ProductArea): Promise<ProductArea>
  removeArea(name: string, uid?: string): Promise<void>
  listReleases(): Promise<ReleaseNote[]>
  getRelease(name: string): Promise<ReleaseNote>
  createRelease(rn: ReleaseNote): Promise<ReleaseNote>
  updateRelease(rn: ReleaseNote): Promise<ReleaseNote>
  removeRelease(name: string, uid?: string): Promise<void>
  overview(): Promise<OverviewResponse>
  integrations(): Promise<IntegrationsResponse>
  feed(query?: FeedQuery): Promise<FeedResponse>
  engagement(query?: EngagementQuery): Promise<EngagementResponse>
  feedUrl(format: 'rss' | 'atom', query?: FeedQuery): string
  publish(name: string, publishedAt?: string): Promise<{ releaseNote: ReleaseNote }>
  unpublish(name: string): Promise<{ releaseNote: ReleaseNote }>
  publishAnnouncementDoc(name: string, input?: AnnouncementDocInput): Promise<AnnouncementDocResult>
  react(name: string, emoji: ReactionEmoji, mode?: 'toggle' | 'add', actor?: string): Promise<ReactResult>
  recordView(name: string, source?: ViewSource, viewer?: string): Promise<RecordViewResult>
  subscribe(targetAreaName: string, email: string, opts?: { allAreas?: boolean; active?: boolean }): Promise<SubscribeResult>
  seedDemo(): Promise<{ areasCreated: number; releasesCreated: number }>
  watchReleases(): WatchTarget
  watchAreas(): WatchTarget
}

export function changelogAPI(ctx: Pick<ChangelogContext, 'fetch' | 'cluster'>): ChangelogAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'changelog-portal' })

  const buildPath = (ref: KubeResourceRef, name?: string, query?: Record<string, string | number | undefined>) => {
    const params = new URLSearchParams()
    if (query) {
      for (const [k, v] of Object.entries(query)) {
        if (v !== undefined && v !== '') params.set(k, String(v))
      }
    }
    const qs = params.toString()
    return kubeResourcePath(ctx.cluster, ref, name ? { name } : undefined) + (qs ? `?${qs}` : '')
  }

  const getEndpoint = async <T>(ref: KubeResourceRef, query?: Record<string, string | number | undefined>): Promise<T> => {
    const res = await ctx.fetch(buildPath(ref, undefined, query), {
      method: 'GET',
      headers: { Accept: 'application/json' },
    })
    return endpointResult<T>(res)
  }

  const postVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, input: Record<string, unknown>): Promise<T> => {
    const url = `${kubeResourcePath(ctx.cluster, ref, { name })}/${verb}`
    const res = await ctx.fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(res)
  }

  const api: ChangelogAPI = {
    kube,
    listAreas: () => kube.listAll<ProductArea>(productAreasRef),
    createArea: area => kube.create<ProductArea>(productAreasRef, area),
    updateArea: area => kube.update<ProductArea>(productAreasRef, area),
    async removeArea(name, uid) {
      await kube.delete(productAreasRef, name, uid ? { preconditions: { uid } } : {})
    },
    listReleases: () => kube.listAll<ReleaseNote>(releaseNotesRef),
    getRelease: name => kube.get<ReleaseNote>(releaseNotesRef, name),
    createRelease: rn => kube.create<ReleaseNote>(releaseNotesRef, rn),
    updateRelease: rn => kube.update<ReleaseNote>(releaseNotesRef, rn),
    async removeRelease(name, uid) {
      await kube.delete(releaseNotesRef, name, uid ? { preconditions: { uid } } : {})
    },
    overview: () => getEndpoint<OverviewResponse>(overviewEndpoint),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint),
    feed: (query = {}) =>
      getEndpoint<FeedResponse>(feedEndpoint, {
        state: query.state,
        category: query.category,
        area: query.area,
        audience: query.audience,
        q: query.q,
        limit: query.limit,
      }),
    engagement: (query = {}) =>
      getEndpoint<EngagementResponse>(engagementEndpoint, {
        days: query.days,
        limit: query.limit,
        area: query.area,
      }),
    feedUrl: (format, query = {}) =>
      buildPath(feedEndpoint, undefined, {
        format,
        state: query.state ?? 'published',
        category: query.category,
        area: query.area,
        audience: query.audience,
      }),
    publish: (name, publishedAt) =>
      postVerb<{ releaseNote: ReleaseNote }>(releaseNotesRef, name, 'publish', publishedAt ? { publishedAt } : {}),
    unpublish: name => postVerb<{ releaseNote: ReleaseNote }>(releaseNotesRef, name, 'unpublish', {}),
    publishAnnouncementDoc: (name, input = {}) =>
      postVerb<AnnouncementDocResult>(releaseNotesRef, name, 'publish-announcement-doc', { ...input }),
    react: (name, emoji, mode = 'toggle', actor) =>
      postVerb<ReactResult>(releaseNotesRef, name, 'react', { emoji, mode, ...(actor ? { actor } : {}) }),
    recordView: (name, source = 'console', viewer) =>
      postVerb<RecordViewResult>(releaseNotesRef, name, 'record-view', { source, ...(viewer ? { viewer } : {}) }),
    subscribe: (targetAreaName, email, opts = {}) =>
      postVerb<SubscribeResult>(productAreasRef, targetAreaName, 'subscribe', {
        email,
        ...(opts.allAreas ? { allAreas: true } : {}),
        ...(opts.active !== undefined ? { active: opts.active } : {}),
      }),
    watchReleases: () => ({ cluster: ctx.cluster, ref: releaseNotesRef }),
    watchAreas: () => ({ cluster: ctx.cluster, ref: productAreasRef }),

    async seedDemo() {
      const now = Date.now()
      const daysAgo = (d: number) => new Date(now - d * 86400_000).toISOString().replace(/\.\d{3}Z$/, 'Z')

      const demoAreas: ProductArea[] = [
        newProductArea('core-platform', {
          displayName: 'Core Platform',
          description: 'Runtime reliability, performance, authentication, and workspace controls.',
          owner: 'platform-team',
          colorToken: 'accent',
          tags: ['infra', 'security'],
        }),
        newProductArea('ai-workflows', {
          displayName: 'AI Workflows',
          description: 'Copilot orchestration, MCP integrations, and automated release digests.',
          owner: 'applied-ai',
          colorToken: 'info',
          tags: ['ai', 'automation'],
        }),
        newProductArea('developer-api', {
          displayName: 'Developer API',
          description: 'Public REST/gRPC endpoints, SDK releases, webhooks, and RSS/Atom feeds.',
          owner: 'dx-team',
          colorToken: 'success',
          tags: ['api', 'sdk'],
        }),
      ]

      const existingAreas = new Set((await api.listAreas()).map(a => a.metadata.name))
      let areasCreated = 0
      for (const area of demoAreas) {
        if (!existingAreas.has(area.metadata.name)) {
          await api.createArea(area)
          areasCreated++
        }
      }

      const demoReleases: ReleaseNote[] = [
        newReleaseNote('v2-6-0-smart-release-digests', {
          title: 'Smart Release Digests & RSS/Atom Feeds',
          summary: 'Automatically group announcements by month and syndicate updates to any reader with native RSS 2.0 and Atom feeds.',
          bodyMarkdown: [
            '### Highlights',
            '- **Month-grouped feed:** Published releases automatically group into clean chronological sections.',
            '- **Native RSS & Atom:** Share `?format=rss` or `?format=atom` with zero third-party SaaS connectors.',
            '- **Pinned announcements:** Highlight major launches at the top of every feed view.',
            '',
            '```bash',
            'curl -s "$WORKSPACE/apis/changelog.samples.railgrid.ai/v1alpha1/feed?format=rss"',
            '```',
          ].join('\n'),
          category: 'new',
          version: 'v2.6.0',
          productAreaRef: 'ai-workflows',
          author: 'Maya Lin',
          state: 'published',
          publishedAt: daysAgo(1),
          pinned: true,
          audience: 'public',
          tags: ['rss', 'atom', 'launch'],
        }),
        newReleaseNote('v2-5-2-forced-rls-hardening', {
          title: 'Workspace Isolation with Forced Row-Level Security',
          summary: 'Subscribers, reactions, and view analytics are now enforced at the PostgreSQL layer with WITH CHECK policies.',
          bodyMarkdown: [
            'Every table (`changelog_subscribers`, `changelog_reactions`, `changelog_views`) now enforces `FORCE ROW LEVEL SECURITY` scoped to the active workspace.',
            '',
            '- Unscoped queries return zero rows for non-superuser roles.',
            '- Cross-workspace writes are rejected by Postgres before commit.',
            '- Deleting a `ReleaseNote` atomically purges its reactions and views via finalizer.',
          ].join('\n'),
          category: 'security',
          version: 'v2.5.2',
          productAreaRef: 'core-platform',
          author: 'Devon Brooks',
          state: 'published',
          publishedAt: daysAgo(4),
          pinned: false,
          audience: 'public',
          tags: ['security', 'postgres', 'rls'],
        }),
        newReleaseNote('v2-5-0-interactive-reactions', {
          title: 'Interactive Emoji Reactions & Live Engagement Charts',
          summary: 'Collect instant reader sentiment with five reaction toggles and track 14-day view trends right inside the Console.',
          bodyMarkdown: [
            'Readers can now react to any release with `🚀`, `❤️`, `🎉`, `👀`, and `👍` directly from the feed or detail page.',
            '',
            '### What improved',
            '- Atomic reaction deduplication per actor and emoji.',
            '- 14-day views and reactions SVG trendline in the **Engagement** tab.',
            '- Top Releases leaderboard ranked by views and engagement rate.',
          ].join('\n'),
          category: 'improvement',
          version: 'v2.5.0',
          productAreaRef: 'core-platform',
          author: 'Elena Morales',
          state: 'published',
          publishedAt: daysAgo(8),
          pinned: false,
          audience: 'public',
          tags: ['engagement', 'analytics'],
        }),
        newReleaseNote('v2-4-4-webhook-retry-fix', {
          title: 'Fixed Duplicate Pagination on Filtered Feeds',
          summary: 'Resolved an edge case where switching product area filters retained stale page counts during concurrent updates.',
          bodyMarkdown: [
            'Filtered feed queries now reset cursors atomically when `category`, `area`, or `state` changes.',
            '',
            'Also improves XML escaping for release titles containing `&` or `<` in Atom feeds.',
          ].join('\n'),
          category: 'fix',
          version: 'v2.4.4',
          productAreaRef: 'developer-api',
          author: 'Sam Patel',
          state: 'published',
          publishedAt: daysAgo(12),
          pinned: false,
          audience: 'public',
          tags: ['bugfix', 'api'],
        }),
        newReleaseNote('v3-0-0-beta-schema', {
          title: 'Preview: ReleaseNote v1beta1 Structured Changelogs',
          summary: 'Draft announcement covering the upcoming migration guide and deprecation window for legacy query parameters.',
          bodyMarkdown: [
            '### Upcoming Changes (Draft)',
            '> This note is still in draft and hidden from the public feed.',
            '',
            '- Adds structured `highlights[]` alongside `bodyMarkdown`.',
            '- Deprecates legacy single-area query aliases in favor of `area`.',
          ].join('\n'),
          category: 'breaking',
          version: 'v3.0.0-beta.1',
          productAreaRef: 'developer-api',
          author: 'Maya Lin',
          state: 'draft',
          publishedAt: daysAgo(0),
          pinned: false,
          audience: 'beta',
          tags: ['beta', 'migration'],
        }),
      ]

      const existingReleases = new Set((await api.listReleases()).map(r => r.metadata.name))
      let releasesCreated = 0
      for (const rn of demoReleases) {
        if (!existingReleases.has(rn.metadata.name)) {
          await api.createRelease(rn)
          releasesCreated++
        }
      }

      // Seed realistic subscribers, reactions, and views idempotently.
      await Promise.allSettled([
        api.subscribe('core-platform', 'alex.chen@acme.dev', { allAreas: true }),
        api.subscribe('core-platform', 'priya.nair@acme.dev'),
        api.subscribe('ai-workflows', 'jordan.kim@acme.dev'),
        api.subscribe('developer-api', 'taylor.reed@acme.dev'),
        api.react('v2-6-0-smart-release-digests', 'rocket', 'add', 'maya@acme.dev'),
        api.react('v2-6-0-smart-release-digests', 'celebrate', 'add', 'alex@acme.dev'),
        api.react('v2-6-0-smart-release-digests', 'heart', 'add', 'priya@acme.dev'),
        api.react('v2-5-2-forced-rls-hardening', 'thumbsup', 'add', 'devon@acme.dev'),
        api.react('v2-5-2-forced-rls-hardening', 'eyes', 'add', 'taylor@acme.dev'),
        api.react('v2-5-0-interactive-reactions', 'heart', 'add', 'elena@acme.dev'),
        api.react('v2-5-0-interactive-reactions', 'rocket', 'add', 'jordan@acme.dev'),
        api.react('v2-4-4-webhook-retry-fix', 'thumbsup', 'add', 'sam@acme.dev'),
      ])
      if (releasesCreated > 0) {
        await Promise.allSettled([
          api.recordView('v2-6-0-smart-release-digests', 'feed', 'reader-1'),
          api.recordView('v2-6-0-smart-release-digests', 'console', 'reader-2'),
          api.recordView('v2-6-0-smart-release-digests', 'widget', 'reader-3'),
          api.recordView('v2-5-2-forced-rls-hardening', 'feed', 'reader-1'),
          api.recordView('v2-5-2-forced-rls-hardening', 'console', 'reader-4'),
          api.recordView('v2-5-0-interactive-reactions', 'feed', 'reader-2'),
          api.recordView('v2-5-0-interactive-reactions', 'mcp', 'assistant'),
          api.recordView('v2-4-4-webhook-retry-fix', 'console', 'reader-5'),
        ])
      }

      return { areasCreated, releasesCreated }
    },
  }

  return api
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON error body: fall back to status line.
  }
  if (!response.ok || body.error) {
    const message = body.error?.message || body.message || `${response.status} ${response.statusText}`.trim()
    throw new Error(message)
  }
  return body.result as T
}

export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  return String(error)
}
