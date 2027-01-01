import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  analyticsEndpoint,
  linkCollections,
  overviewEndpoint,
  resolveEndpoint,
  shortLinks,
  type AnalyticsResponse,
  type ArchiveResult,
  type LinkCollection,
  type OverviewResponse,
  type PinResult,
  type RecordClickInput,
  type RecordClickResult,
  type ResolveResponse,
  type ShortLink,
} from './addon'
import type { GoLinksContext } from './context'

export interface GoLinksAPI {
  kube: KubeClient
  listLinks(): Promise<ShortLink[]>
  getLink(name: string): Promise<ShortLink>
  createLink(link: ShortLink): Promise<ShortLink>
  updateLink(link: ShortLink): Promise<ShortLink>
  removeLink(name: string, uid?: string): Promise<void>
  listCollections(): Promise<LinkCollection[]>
  getCollection(name: string): Promise<LinkCollection>
  createCollection(col: LinkCollection): Promise<LinkCollection>
  updateCollection(col: LinkCollection): Promise<LinkCollection>
  removeCollection(name: string, uid?: string): Promise<void>
  overview(): Promise<OverviewResponse>
  resolve(slug: string): Promise<ResolveResponse>
  analytics(query?: { link?: string; days?: number }): Promise<AnalyticsResponse>
  recordClick(name: string, input?: RecordClickInput): Promise<RecordClickResult>
  setArchived(name: string, archived?: boolean): Promise<ArchiveResult>
  setPinned(name: string, pinned?: boolean): Promise<PinResult>
  watchLinks(name?: string): WatchTarget
  watchCollections(): WatchTarget
}

export function goLinksAPI(ctx: Pick<GoLinksContext, 'fetch' | 'cluster'>): GoLinksAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'go-links-portal' })

  const endpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | number | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined && value !== '') params.set(key, String(value))
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const verb = async <T>(name: string, verbName: string, input: Record<string, unknown> = {}): Promise<T> => {
    const path = `${kubeResourcePath(ctx.cluster, shortLinks, { name })}/${verbName}`
    return endpointResult<T>(
      await ctx.fetch(path, {
        method: 'POST',
        headers: {
          Accept: 'application/json',
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ input }),
      }),
    )
  }

  return {
    kube,
    listLinks: () => kube.listAll<ShortLink>(shortLinks),
    getLink: name => kube.get<ShortLink>(shortLinks, name),
    createLink: link => kube.create<ShortLink>(shortLinks, link),
    updateLink: link => kube.update<ShortLink>(shortLinks, link),
    async removeLink(name, uid) {
      await kube.delete(shortLinks, name, uid ? { preconditions: { uid } } : {})
    },
    listCollections: () => kube.listAll<LinkCollection>(linkCollections),
    getCollection: name => kube.get<LinkCollection>(linkCollections, name),
    createCollection: col => kube.create<LinkCollection>(linkCollections, col),
    updateCollection: col => kube.update<LinkCollection>(linkCollections, col),
    async removeCollection(name, uid) {
      await kube.delete(linkCollections, name, uid ? { preconditions: { uid } } : {})
    },
    overview: () => endpoint<OverviewResponse>(overviewEndpoint),
    resolve: slug => endpoint<ResolveResponse>(resolveEndpoint, { slug }),
    analytics: (query = {}) => endpoint<AnalyticsResponse>(analyticsEndpoint, { link: query.link, days: query.days }),
    recordClick: (name, input = {}) => verb<RecordClickResult>(name, 'record-click', { ...input }),
    setArchived: (name, archived) => verb<ArchiveResult>(name, 'archive', archived === undefined ? {} : { archived }),
    setPinned: (name, pinned) => verb<PinResult>(name, 'pin', pinned === undefined ? {} : { pinned }),
    watchLinks: name => ({
      cluster: ctx.cluster,
      ref: shortLinks,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
    watchCollections: () => ({ cluster: ctx.cluster, ref: linkCollections }),
  }
}

export class EndpointError extends Error {
  readonly status: number
  readonly code?: string

  constructor(message: string, status: number, code?: string) {
    super(message)
    this.name = 'EndpointError'
    this.status = status
    this.code = code
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Not JSON: fall back to status line.
  }
  if (!response.ok || body.error) {
    const message = body.error?.message || body.message || `${response.status} ${response.statusText}`.trim()
    throw new EndpointError(message, response.status, body.error?.code)
  }
  return body.result as T
}

export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  return String(error)
}
