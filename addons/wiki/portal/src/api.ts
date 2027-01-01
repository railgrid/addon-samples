import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  docpages,
  integrationsEndpoint,
  overviewEndpoint,
  revisionsEndpoint,
  searchEndpoint,
  spaces,
  type DocPage,
  type IntegrationsResponse,
  type OverviewResponse,
  type PageStats,
  type Revision,
  type RevisionsResponse,
  type SearchHit,
  type Space,
  type ViewSource,
  type WorksuiteExportInput,
  type WorksuiteExportResult,
} from './addon'
import type { WikiContext } from './context'

export interface SaveRevisionInput {
  title?: string
  summary?: string
  bodyMarkdown: string
  changeNote?: string
  spaceRef?: string
}

export interface SearchQuery {
  q?: string
  space?: string
  limit?: number
}

export interface SearchResponse {
  query: string
  space: string
  count: number
  hits: SearchHit[]
}

export interface WikiAPI {
  kube: KubeClient
  listSpaces(): Promise<Space[]>
  getSpace(name: string): Promise<Space>
  createSpace(space: Space): Promise<Space>
  updateSpace(space: Space): Promise<Space>
  deleteSpace(name: string, uid?: string): Promise<void>
  listPages(): Promise<DocPage[]>
  getPage(name: string): Promise<DocPage>
  createPage(page: DocPage): Promise<DocPage>
  updatePage(page: DocPage): Promise<DocPage>
  deletePage(name: string, uid?: string): Promise<void>
  saveRevision(name: string, input: SaveRevisionInput): Promise<{ page: DocPage; revision: Revision; stats: PageStats }>
  publishPage(name: string, input?: { changeNote?: string }): Promise<{ page: DocPage }>
  revertRevision(name: string, version: number): Promise<{ page: DocPage; revision: Revision; stats: PageStats }>
  archivePage(name: string, archived?: boolean): Promise<{ page: DocPage }>
  recordView(name: string, source?: ViewSource): Promise<{ viewCount: number }>
  exportToWorksuite(name: string, input?: WorksuiteExportInput): Promise<WorksuiteExportResult>
  integrations(): Promise<IntegrationsResponse>
  overview(): Promise<OverviewResponse>
  search(query?: SearchQuery): Promise<SearchResponse>
  revisions(page: string, opts?: { versionA?: number; versionB?: number; limit?: number }): Promise<RevisionsResponse>
  watchPages(name?: string): WatchTarget
  watchSpaces(name?: string): WatchTarget
}

export function wikiAPI(ctx: Pick<WikiContext, 'fetch' | 'cluster'>): WikiAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'wiki-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | number | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined && value !== '') params.set(key, String(value))
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return envelopeResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, input: Record<string, unknown>): Promise<T> => {
    const path = kube.verbPath(ref, name, verb)
    return envelopeResult<T>(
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
    listSpaces: () => kube.listAll<Space>(spaces),
    getSpace: name => kube.get<Space>(spaces, name),
    createSpace: space => kube.create<Space>(spaces, space),
    updateSpace: space => kube.update<Space>(spaces, space),
    async deleteSpace(name, uid) {
      await kube.delete(spaces, name, uid ? { preconditions: { uid } } : {})
    },
    listPages: () => kube.listAll<DocPage>(docpages),
    getPage: name => kube.get<DocPage>(docpages, name),
    createPage: page => kube.create<DocPage>(docpages, page),
    updatePage: page => kube.update<DocPage>(docpages, page),
    async deletePage(name, uid) {
      await kube.delete(docpages, name, uid ? { preconditions: { uid } } : {})
    },
    saveRevision: (name, input) => postVerb(docpages, name, 'save-revision', { ...input }),
    publishPage: (name, input = {}) => postVerb(docpages, name, 'publish', { ...input }),
    revertRevision: (name, version) => postVerb(docpages, name, 'revert-revision', { version }),
    archivePage: (name, archived) => postVerb(docpages, name, 'archive', archived === undefined ? {} : { archived }),
    recordView: (name, source = 'console') => postVerb(docpages, name, 'record-view', { source }),
    exportToWorksuite: (name, input = {}) => postVerb(docpages, name, 'export-to-worksuite', { ...input }),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint, {}),
    overview: () => getEndpoint<OverviewResponse>(overviewEndpoint, {}),
    search: (query = {}) => getEndpoint<SearchResponse>(searchEndpoint, { q: query.q, space: query.space, limit: query.limit }),
    revisions: (page, opts = {}) =>
      getEndpoint<RevisionsResponse>(revisionsEndpoint, {
        page,
        versionA: opts.versionA,
        versionB: opts.versionB,
        limit: opts.limit,
      }),
    watchPages: name => ({ cluster: ctx.cluster, ref: docpages, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    watchSpaces: name => ({ cluster: ctx.cluster, ref: spaces, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
  }
}

export async function envelopeResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON error bodies fall back to HTTP status text.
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
