// Every request of the add-on's pages goes through ctx.fetch so kcp signs it
// as the console user and scopes it strictly to ctx.cluster.
import { createKubeClient, isKubeAlreadyExists, type KubeClient } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  demoMockIssues,
  errorIssues,
  errorSources,
  newErrorSource,
  type ErrorIssue,
  type ErrorSource,
  type TriageLogResponse,
  type TriageVerbResponse,
} from './addon'
import type { ErrorTriageContext } from './context'

export interface ErrorTriageAPI {
  kube: KubeClient
  listIssues(): Promise<ErrorIssue[]>
  getIssue(name: string): Promise<ErrorIssue>
  removeIssue(name: string, uid?: string): Promise<void>
  assign(name: string, input: { assignee: string; note?: string }): Promise<TriageVerbResponse>
  resolve(name: string, input: { note?: string; linkedPR?: string }): Promise<TriageVerbResponse>
  ignore(name: string, input: { note: string }): Promise<TriageVerbResponse>
  reopen(name: string, input: { note?: string }): Promise<TriageVerbResponse>
  triageLog(name: string, limit?: number): Promise<TriageLogResponse>
  listSources(): Promise<ErrorSource[]>
  getSource(name: string): Promise<ErrorSource>
  createSource(source: ErrorSource): Promise<ErrorSource>
  removeSource(name: string, uid?: string): Promise<void>
  seedDemoMockSource(sourceName?: string): Promise<{ sourceName: string; seededCount: number }>
  watchIssues(name?: string): WatchTarget
  watchSources(name?: string): WatchTarget
}

export function errorTriageAPI(ctx: Pick<ErrorTriageContext, 'fetch' | 'cluster'>): ErrorTriageAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'error-triage-portal' })

  const verb = async <T>(
    name: string,
    verbName: string,
    init: RequestInit,
    query?: Record<string, number | undefined>,
  ): Promise<T> => {
    const response = await ctx.fetch(kube.verbPath(errorIssues, name, verbName, { query }), {
      ...init,
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    })
    return verbResult<T>(response)
  }

  return {
    kube,
    listIssues: () => kube.listAll<ErrorIssue>(errorIssues),
    getIssue: name => kube.get<ErrorIssue>(errorIssues, name),
    async removeIssue(name, uid) {
      await kube.delete(errorIssues, name, uid ? { preconditions: { uid } } : {})
    },
    assign: (name, input) =>
      verb<TriageVerbResponse>(name, 'assign', { method: 'POST', body: JSON.stringify({ input }) }),
    resolve: (name, input) =>
      verb<TriageVerbResponse>(name, 'resolve', { method: 'POST', body: JSON.stringify({ input }) }),
    ignore: (name, input) =>
      verb<TriageVerbResponse>(name, 'ignore', { method: 'POST', body: JSON.stringify({ input }) }),
    reopen: (name, input) =>
      verb<TriageVerbResponse>(name, 'reopen', { method: 'POST', body: JSON.stringify({ input }) }),
    triageLog: (name, limit) =>
      verb<TriageLogResponse>(name, 'triage-log', { method: 'GET' }, { limit }),

    listSources: () => kube.listAll<ErrorSource>(errorSources),
    getSource: name => kube.get<ErrorSource>(errorSources, name),
    createSource: source => kube.create<ErrorSource>(errorSources, source),
    async removeSource(name, uid) {
      await kube.delete(errorSources, name, uid ? { preconditions: { uid } } : {})
    },

    async seedDemoMockSource(sourceName = 'demo-mock') {
      const source = newErrorSource({
        name: sourceName,
        displayName: 'Demo Production Errors (Mock)',
        provider: 'mock',
        pollIntervalMinutes: 5,
      })
      try {
        await kube.create<ErrorSource>(errorSources, source)
      } catch (e) {
        if (!isKubeAlreadyExists(e)) throw e
      }
      let seededCount = 0
      for (const issue of demoMockIssues(sourceName)) {
        try {
          await kube.create<ErrorIssue>(errorIssues, issue)
          seededCount += 1
        } catch (e) {
          if (!isKubeAlreadyExists(e)) throw e
        }
      }
      return { sourceName, seededCount }
    },

    watchIssues: name => ({
      cluster: ctx.cluster,
      ref: errorIssues,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
    watchSources: name => ({
      cluster: ctx.cluster,
      ref: errorSources,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
  }
}

export async function verbResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response falls through to status text.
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
