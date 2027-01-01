import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  connectionsRef,
  edgeClustersRef,
  incidentsRef,
  summaryEndpoint,
  timelineEndpoint,
  type EdgeClusterSummary,
  type Incident,
  type IncidentSummary,
  type OnCallConnection,
  type TimelineEvent,
} from './addon'
import type { OnCallContext } from './context'

export interface OnCallAPI {
  kube: KubeClient
  listIncidents(): Promise<Incident[]>
  getIncident(name: string): Promise<Incident>
  createIncident(inc: Incident): Promise<Incident>
  removeIncident(name: string, uid?: string): Promise<void>
  ackIncident(name: string, note?: string): Promise<{ incident: Incident; event: TimelineEvent }>
  escalateIncident(name: string, target: string, note?: string): Promise<{ incident: Incident; event: TimelineEvent }>
  resolveIncident(name: string, note: string, postmortemDraft?: string): Promise<{ incident: Incident; event: TimelineEvent }>
  addNote(name: string, message: string): Promise<{ event: TimelineEvent }>
  listConnections(): Promise<OnCallConnection[]>
  getConnection(name: string): Promise<OnCallConnection>
  createConnection(conn: OnCallConnection): Promise<OnCallConnection>
  removeConnection(name: string, uid?: string): Promise<void>
  listEdgeClusters(): Promise<EdgeClusterSummary[]>
  timeline(incidentUID?: string, limit?: number): Promise<{ incident: string; events: TimelineEvent[] }>
  summary(): Promise<IncidentSummary>
  watchIncidents(name?: string): WatchTarget
  watchConnections(name?: string): WatchTarget
}

export function oncallAPI(ctx: Pick<OnCallContext, 'fetch' | 'cluster'>): OnCallAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'oncall-portal' })

  const endpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value) params.set(key, value)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const callVerb = async <T>(name: string, verb: string, input: Record<string, unknown>): Promise<T> => {
    const path = kube.verbPath(incidentsRef, name, verb)
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(response)
  }

  return {
    kube,
    listIncidents: () => kube.listAll<Incident>(incidentsRef),
    getIncident: name => kube.get<Incident>(incidentsRef, name),
    createIncident: inc => kube.create<Incident>(incidentsRef, inc),
    async removeIncident(name, uid) {
      await kube.delete(incidentsRef, name, uid ? { preconditions: { uid } } : {})
    },
    ackIncident: (name, note) => callVerb(name, 'ack', note?.trim() ? { note: note.trim() } : {}),
    escalateIncident: (name, target, note) => callVerb(name, 'escalate', { target: target.trim(), ...(note?.trim() ? { note: note.trim() } : {}) }),
    resolveIncident: (name, note, postmortemDraft) =>
      callVerb(name, 'resolve', { note: note.trim(), ...(postmortemDraft?.trim() ? { postmortemDraft: postmortemDraft.trim() } : {}) }),
    addNote: (name, message) => callVerb(name, 'add-note', { message: message.trim() }),
    listConnections: () => kube.listAll<OnCallConnection>(connectionsRef),
    getConnection: name => kube.get<OnCallConnection>(connectionsRef, name),
    createConnection: conn => kube.create<OnCallConnection>(connectionsRef, conn),
    async removeConnection(name, uid) {
      await kube.delete(connectionsRef, name, uid ? { preconditions: { uid } } : {})
    },
    async listEdgeClusters() {
      try {
        return await kube.listAll<EdgeClusterSummary>(edgeClustersRef)
      } catch {
        return []
      }
    },
    timeline: (incidentUID, limit = 50) =>
      endpoint(timelineEndpoint, { incident: incidentUID, limit: String(limit) }),
    summary: () => endpoint(summaryEndpoint, {}),
    watchIncidents: name => ({ cluster: ctx.cluster, ref: incidentsRef, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    watchConnections: name => ({ cluster: ctx.cluster, ref: connectionsRef, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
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
