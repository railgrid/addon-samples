import { createKubeClient, kubeResourcePath, kubeVerbPath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  analyticsSources,
  savedInsights,
  snapshotsEndpoint,
  summaryEndpoint,
  type AnalyticsSource,
  type InsightSnapshot,
  type QueryInput,
  type QueryResult,
  type SavedInsight,
} from './addon'
import type { AnalyticsContext } from './context'

export interface AnalyticsAPI {
  kube: KubeClient
  listSources(): Promise<AnalyticsSource[]>
  getSource(name: string): Promise<AnalyticsSource>
  createSource(source: AnalyticsSource): Promise<AnalyticsSource>
  removeSource(name: string, uid?: string): Promise<void>
  runQuery(sourceName: string, input: QueryInput): Promise<QueryResult>

  listInsights(): Promise<SavedInsight[]>
  getInsight(name: string): Promise<SavedInsight>
  createInsight(insight: SavedInsight): Promise<SavedInsight>
  removeInsight(name: string, uid?: string): Promise<void>
  refreshInsight(name: string): Promise<InsightSnapshot>

  snapshots(insightUid?: string, limit?: number): Promise<{ snapshots: InsightSnapshot[] }>
  summary(): Promise<{ insights: InsightSnapshot[] }>

  watchSources(name?: string): WatchTarget
  watchInsights(name?: string): WatchTarget
}

export function analyticsAPI(ctx: Pick<AnalyticsContext, 'fetch' | 'cluster'>): AnalyticsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'analytics-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value) params.set(key, value)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref, {}) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, input?: unknown): Promise<T> => {
    const path = kubeVerbPath(ctx.cluster, ref, name, verb)
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify(input === undefined ? {} : { input }),
    })
    return endpointResult<T>(response)
  }

  return {
    kube,
    listSources: () => kube.listAll<AnalyticsSource>(analyticsSources),
    getSource: name => kube.get<AnalyticsSource>(analyticsSources, name),
    createSource: source => kube.create<AnalyticsSource>(analyticsSources, source),
    async removeSource(name, uid) {
      await kube.delete(analyticsSources, name, uid ? { preconditions: { uid } } : {})
    },
    runQuery: (sourceName, input) => postVerb<QueryResult>(analyticsSources, sourceName, 'run-query', input),

    listInsights: () => kube.listAll<SavedInsight>(savedInsights),
    getInsight: name => kube.get<SavedInsight>(savedInsights, name),
    createInsight: insight => kube.create<SavedInsight>(savedInsights, insight),
    async removeInsight(name, uid) {
      await kube.delete(savedInsights, name, uid ? { preconditions: { uid } } : {})
    },
    refreshInsight: name => postVerb<InsightSnapshot>(savedInsights, name, 'refresh'),

    snapshots: (insightUid, limit = 30) => getEndpoint(snapshotsEndpoint, { insight: insightUid, limit: String(limit) }),
    summary: () => getEndpoint(summaryEndpoint, {}),

    watchSources: name => ({ cluster: ctx.cluster, ref: analyticsSources, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    watchInsights: name => ({ cluster: ctx.cluster, ref: savedInsights, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Not JSON: fall back to HTTP status text.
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
