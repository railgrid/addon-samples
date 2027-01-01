import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  monitorsEndpoint,
  overviewEndpoint,
  silenceRequests,
  telemetrySources,
  type Monitor,
  type Overview,
  type QueryResult,
  type SilenceRequest,
  type TelemetrySource,
} from './addon'
import type { ObservabilityContext } from './context'

export interface MonitorFilter {
  state?: string
  service?: string
  q?: string
  limit?: number
}

export interface QueryPayload {
  kind: 'metrics' | 'logs'
  query: string
  rangeMinutes?: number
}

export interface ObservabilityAPI {
  kube: KubeClient
  listSources(): Promise<TelemetrySource[]>
  getSource(name: string): Promise<TelemetrySource>
  createSource(source: TelemetrySource): Promise<TelemetrySource>
  deleteSource(name: string, uid?: string): Promise<void>
  querySource(name: string, input: QueryPayload): Promise<QueryResult>
  listSilences(): Promise<SilenceRequest[]>
  getSilence(name: string): Promise<SilenceRequest>
  createSilence(sr: SilenceRequest): Promise<SilenceRequest>
  deleteSilence(name: string, uid?: string): Promise<void>
  approveSilence(name: string, note?: string): Promise<SilenceRequest>
  rejectSilence(name: string, note: string): Promise<SilenceRequest>
  revokeSilence(name: string, note?: string): Promise<SilenceRequest>
  monitors(filter?: MonitorFilter): Promise<{ monitors: Monitor[] }>
  overview(): Promise<Overview>
  sourcesWatchTarget(name?: string): WatchTarget
  silencesWatchTarget(name?: string): WatchTarget
}

export function observabilityAPI(ctx: Pick<ObservabilityContext, 'fetch' | 'cluster'>): ObservabilityAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'observability-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | number | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined && String(value) !== '') params.set(key, String(value))
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const callVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, input: unknown): Promise<T> => {
    const path = kube.verbPath(ref, name, verb)
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(response)
  }

  return {
    kube,
    listSources: () => kube.listAll<TelemetrySource>(telemetrySources),
    getSource: name => kube.get<TelemetrySource>(telemetrySources, name),
    createSource: source => kube.create<TelemetrySource>(telemetrySources, source),
    async deleteSource(name, uid) {
      await kube.delete(telemetrySources, name, uid ? { preconditions: { uid } } : {})
    },
    querySource: (name, input) => callVerb<QueryResult>(telemetrySources, name, 'query', input),
    listSilences: () => kube.listAll<SilenceRequest>(silenceRequests),
    getSilence: name => kube.get<SilenceRequest>(silenceRequests, name),
    createSilence: sr => kube.create<SilenceRequest>(silenceRequests, sr),
    async deleteSilence(name, uid) {
      await kube.delete(silenceRequests, name, uid ? { preconditions: { uid } } : {})
    },
    approveSilence: (name, note) => callVerb<SilenceRequest>(silenceRequests, name, 'approve', { note: note ?? '' }),
    rejectSilence: (name, note) => callVerb<SilenceRequest>(silenceRequests, name, 'reject', { note }),
    revokeSilence: (name, note) => callVerb<SilenceRequest>(silenceRequests, name, 'revoke', { note: note ?? '' }),
    monitors: (filter = {}) => getEndpoint(monitorsEndpoint, {
      state: filter.state,
      service: filter.service,
      q: filter.q,
      limit: filter.limit,
    }),
    overview: () => getEndpoint(overviewEndpoint, {}),
    sourcesWatchTarget: name => ({ cluster: ctx.cluster, ref: telemetrySources, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    silencesWatchTarget: name => ({ cluster: ctx.cluster, ref: silenceRequests, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response: fall through to HTTP status text.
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
