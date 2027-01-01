import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  digestEndpoint,
  itemsEndpoint,
  watchSources,
  type MarketDigest,
  type PollResult,
  type RadarItem,
  type WatchSource,
} from './addon'
import type { MarketRadarContext } from './context'

export interface ItemsQuery {
  category?: string
  source?: string
  q?: string
  sinceDays?: number
}

export interface ItemsResponse {
  sinceDays: number
  category: string
  source: string
  q: string
  items: RadarItem[]
}

export interface MarketRadarAPI {
  kube: KubeClient
  listSources(): Promise<WatchSource[]>
  getSource(name: string): Promise<WatchSource>
  createSource(source: WatchSource): Promise<WatchSource>
  updateSource(source: WatchSource): Promise<WatchSource>
  removeSource(name: string, uid?: string): Promise<void>
  pollNow(name: string): Promise<PollResult>
  items(query?: ItemsQuery): Promise<ItemsResponse>
  digest(sinceDays?: number): Promise<MarketDigest>
  watchTarget(name?: string): WatchTarget
}

export function marketRadarAPI(ctx: Pick<MarketRadarContext, 'fetch' | 'cluster'>): MarketRadarAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'market-radar-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value) params.set(key, value)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  return {
    kube,
    listSources: () => kube.listAll<WatchSource>(watchSources),
    getSource: name => kube.get<WatchSource>(watchSources, name),
    createSource: source => kube.create<WatchSource>(watchSources, source),
    updateSource: source => kube.update<WatchSource>(watchSources, source),
    async removeSource(name, uid) {
      await kube.delete(watchSources, name, uid ? { preconditions: { uid } } : {})
    },
    async pollNow(name) {
      const path = kube.verbPath(watchSources, name, 'poll-now')
      const response = await ctx.fetch(path, {
        method: 'POST',
        headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
        body: JSON.stringify({ input: {} }),
      })
      return endpointResult<PollResult>(response)
    },
    items: (query = {}) =>
      getEndpoint<ItemsResponse>(itemsEndpoint, {
        category: query.category,
        source: query.source,
        q: query.q,
        sinceDays: query.sinceDays ? String(query.sinceDays) : undefined,
      }),
    digest: sinceDays =>
      getEndpoint<MarketDigest>(digestEndpoint, {
        sinceDays: sinceDays ? String(sinceDays) : undefined,
      }),
    watchTarget: name => ({
      cluster: ctx.cluster,
      ref: watchSources,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON error body: fall through to HTTP status text.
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
