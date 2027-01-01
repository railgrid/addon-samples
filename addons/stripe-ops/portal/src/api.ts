import { createKubeClient, type KubeClient } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  refundRequests,
  stripeConnections,
  type ApproveResult,
  type CustomerLookupResult,
  type RefundAuditEvent,
  type RefundRequest,
  type RejectResult,
  type StripeConnection,
} from './addon'
import type { StripeOpsContext } from './context'

export interface StripeOpsAPI {
  kube: KubeClient
  connections: {
    list(): Promise<StripeConnection[]>
    get(name: string): Promise<StripeConnection>
    create(conn: StripeConnection): Promise<StripeConnection>
    remove(name: string, uid?: string): Promise<void>
    lookupCustomer(name: string, query: string): Promise<CustomerLookupResult>
    watchTarget(name?: string): WatchTarget
  }
  refunds: {
    list(): Promise<RefundRequest[]>
    get(name: string): Promise<RefundRequest>
    create(req: RefundRequest): Promise<RefundRequest>
    remove(name: string, uid?: string): Promise<void>
    approveAndIssue(name: string, note?: string): Promise<ApproveResult>
    reject(name: string, note: string): Promise<RejectResult>
    auditEvents(name: string): Promise<RefundAuditEvent[]>
    watchTarget(name?: string): WatchTarget
  }
}

export function stripeOpsAPI(ctx: Pick<StripeOpsContext, 'fetch' | 'cluster'>): StripeOpsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'stripe-ops-portal' })

  const callVerb = async <T>(
    ref: typeof stripeConnections | typeof refundRequests,
    name: string,
    verbName: string,
    init: RequestInit,
  ): Promise<T> => {
    const response = await ctx.fetch(kube.verbPath(ref, name, verbName), {
      ...init,
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    })
    return verbResult<T>(response)
  }

  return {
    kube,
    connections: {
      list: () => kube.listAll<StripeConnection>(stripeConnections),
      get: name => kube.get<StripeConnection>(stripeConnections, name),
      create: conn => kube.create<StripeConnection>(stripeConnections, conn),
      async remove(name, uid) {
        await kube.delete(stripeConnections, name, uid ? { preconditions: { uid } } : {})
      },
      lookupCustomer: (name, query) =>
        callVerb<CustomerLookupResult>(stripeConnections, name, 'lookup-customer', {
          method: 'POST',
          body: JSON.stringify({ input: { query } }),
        }),
      watchTarget: name => ({
        cluster: ctx.cluster,
        ref: stripeConnections,
        ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
      }),
    },
    refunds: {
      list: () => kube.listAll<RefundRequest>(refundRequests),
      get: name => kube.get<RefundRequest>(refundRequests, name),
      create: req => kube.create<RefundRequest>(refundRequests, req),
      async remove(name, uid) {
        await kube.delete(refundRequests, name, uid ? { preconditions: { uid } } : {})
      },
      approveAndIssue: (name, note = '') =>
        callVerb<ApproveResult>(refundRequests, name, 'approve-and-issue', {
          method: 'POST',
          body: JSON.stringify({ input: { note } }),
        }),
      reject: (name, note) =>
        callVerb<RejectResult>(refundRequests, name, 'reject', {
          method: 'POST',
          body: JSON.stringify({ input: { note } }),
        }),
      async auditEvents(name) {
        const res = await callVerb<{ events?: RefundAuditEvent[] }>(refundRequests, name, 'audit-events', {
          method: 'GET',
        })
        return res?.events ?? []
      },
      watchTarget: name => ({
        cluster: ctx.cluster,
        ref: refundRequests,
        ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
      }),
    },
  }
}

export async function verbResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Fall back to HTTP status text.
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
