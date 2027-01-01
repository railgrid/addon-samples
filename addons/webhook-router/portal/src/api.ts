// Every request from webhook-router pages goes through ctx.fetch against the
// active workspace cluster. Never call global fetch here.
import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  deliveriesEndpoint,
  statsEndpoint,
  webhookEndpoints,
  type DeliverResult,
  type DeliveryStats,
  type ReplayReceipt,
  type SimulateResult,
  type WebhookDelivery,
  type WebhookEndpoint,
} from './addon'
import type { WebhookRouterContext } from './context'

export interface DeliveriesQuery {
  endpoint?: string
  eventType?: string
  verified?: 'true' | 'false' | ''
  limit?: number
}

export interface DeliverRequest {
  eventType: string
  headers?: Record<string, string>
  signature?: string
  payload: unknown
}

export interface WebhookRouterAPI {
  kube: KubeClient
  list(): Promise<WebhookEndpoint[]>
  get(name: string): Promise<WebhookEndpoint>
  create(endpoint: WebhookEndpoint): Promise<WebhookEndpoint>
  remove(name: string, uid?: string): Promise<void>
  deliveries(query?: DeliveriesQuery): Promise<{ deliveries: WebhookDelivery[] }>
  stats(): Promise<DeliveryStats>
  deliver(endpoint: string, input: DeliverRequest): Promise<DeliverResult>
  replay(endpoint: string, deliveryID: string): Promise<ReplayReceipt>
  simulate(endpoint: string, eventType?: string): Promise<SimulateResult>
  watchTarget(name?: string): WatchTarget
}

export function webhookRouterAPI(ctx: Pick<WebhookRouterContext, 'fetch' | 'cluster'>): WebhookRouterAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'webhook-router-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value) params.set(key, value)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(name: string, verb: string, input: unknown): Promise<T> => {
    const path = kube.verbPath(webhookEndpoints, name, verb)
    return endpointResult<T>(
      await ctx.fetch(path, {
        method: 'POST',
        headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
        body: JSON.stringify({ input }),
      }),
    )
  }

  return {
    kube,
    list: () => kube.listAll<WebhookEndpoint>(webhookEndpoints),
    get: name => kube.get<WebhookEndpoint>(webhookEndpoints, name),
    create: endpoint => kube.create<WebhookEndpoint>(webhookEndpoints, endpoint),
    async remove(name, uid) {
      await kube.delete(webhookEndpoints, name, uid ? { preconditions: { uid } } : {})
    },
    deliveries: (query = {}) =>
      getEndpoint(deliveriesEndpoint, {
        endpoint: query.endpoint?.trim() || undefined,
        eventType: query.eventType?.trim() || undefined,
        verified: query.verified || undefined,
        limit: query.limit ? String(query.limit) : undefined,
      }),
    stats: () => getEndpoint(statsEndpoint),
    deliver: (endpoint, input) => postVerb(endpoint, 'deliver', input),
    replay: (endpoint, deliveryID) => postVerb(endpoint, 'replay', { deliveryID }),
    simulate: (endpoint, eventType) => postVerb(endpoint, 'simulate', eventType?.trim() ? { eventType: eventType.trim() } : {}),
    watchTarget: name => ({
      cluster: ctx.cluster,
      ref: webhookEndpoints,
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
    // Non-JSON response: fall back to status line.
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
