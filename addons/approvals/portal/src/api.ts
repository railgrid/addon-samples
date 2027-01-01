import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  approvalPolicies,
  approvalRequests,
  auditEndpoint,
  inboxEndpoint,
  integrationsEndpoint,
  overviewEndpoint,
  type ApprovalPolicy,
  type ApprovalRequest,
  type CreateFollowupWorkItemInput,
  type CreateFollowupWorkItemResult,
  type Decision,
  type InboxItem,
  type IntegrationsResponse,
  type Overview,
  type PublishAuditDocInput,
  type PublishAuditDocResult,
  type StageEvaluation,
} from './addon'
import type { ApprovalsContext } from './context'

export interface InboxQuery {
  actor?: string
  state?: string
  category?: string
  priority?: string
  q?: string
}

export interface DecisionInput {
  actor?: string
  comment?: string
}

export interface ActionResponse {
  request: ApprovalRequest
  decision: Decision
  stageEvaluation?: StageEvaluation
  advanced: boolean
  completed: boolean
}

export interface ApprovalsAPI {
  kube: KubeClient
  overview(): Promise<Overview>
  integrations(): Promise<IntegrationsResponse>
  inbox(query?: InboxQuery): Promise<{ items: InboxItem[]; total: number }>
  audit(query?: { request?: string; q?: string; limit?: number }): Promise<{ decisions: Decision[]; total: number }>
  listPolicies(): Promise<ApprovalPolicy[]>
  getPolicy(name: string): Promise<ApprovalPolicy>
  createPolicy(policy: ApprovalPolicy): Promise<ApprovalPolicy>
  updatePolicy(policy: ApprovalPolicy): Promise<ApprovalPolicy>
  deletePolicy(name: string, uid?: string): Promise<void>
  listRequests(): Promise<ApprovalRequest[]>
  getRequest(name: string): Promise<ApprovalRequest>
  createRequest(req: ApprovalRequest): Promise<ApprovalRequest>
  deleteRequest(name: string, uid?: string): Promise<void>
  approve(name: string, input?: DecisionInput): Promise<ActionResponse>
  reject(name: string, input: DecisionInput): Promise<ActionResponse>
  escalate(name: string, input?: DecisionInput): Promise<ActionResponse>
  cancel(name: string, input?: DecisionInput): Promise<ActionResponse>
  publishAuditDoc(name: string, input?: PublishAuditDocInput): Promise<PublishAuditDocResult>
  createFollowupWorkItem(name: string, input?: CreateFollowupWorkItemInput): Promise<CreateFollowupWorkItemResult>
  watchRequests(name?: string): WatchTarget
  watchPolicies(): WatchTarget
}

export function approvalsAPI(ctx: Pick<ApprovalsContext, 'fetch' | 'cluster'>): ApprovalsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'approvals-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v) params.set(k, v)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return unwrapEnvelope<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(name: string, verb: string, input: unknown = {}): Promise<T> => {
    const path = `${kubeResourcePath(ctx.cluster, approvalRequests, { name })}/${verb}`
    return unwrapEnvelope<T>(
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
    overview: () => getEndpoint<Overview>(overviewEndpoint, {}),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint, {}),
    inbox: (query = {}) =>
      getEndpoint<{ items: InboxItem[]; total: number }>(inboxEndpoint, {
        actor: query.actor,
        state: query.state,
        category: query.category,
        priority: query.priority,
        q: query.q,
      }),
    audit: (query = {}) =>
      getEndpoint<{ decisions: Decision[]; total: number }>(auditEndpoint, {
        request: query.request,
        q: query.q,
        limit: query.limit ? String(query.limit) : undefined,
      }),
    listPolicies: () => kube.listAll<ApprovalPolicy>(approvalPolicies),
    getPolicy: name => kube.get<ApprovalPolicy>(approvalPolicies, name),
    createPolicy: policy => kube.create<ApprovalPolicy>(approvalPolicies, policy),
    updatePolicy: policy => kube.update<ApprovalPolicy>(approvalPolicies, policy),
    async deletePolicy(name, uid) {
      await kube.delete(approvalPolicies, name, uid ? { preconditions: { uid } } : {})
    },
    listRequests: () => kube.listAll<ApprovalRequest>(approvalRequests),
    getRequest: name => kube.get<ApprovalRequest>(approvalRequests, name),
    createRequest: req => kube.create<ApprovalRequest>(approvalRequests, req),
    async deleteRequest(name, uid) {
      await kube.delete(approvalRequests, name, uid ? { preconditions: { uid } } : {})
    },
    approve: (name, input = {}) => postVerb<ActionResponse>(name, 'approve', input),
    reject: (name, input) => postVerb<ActionResponse>(name, 'reject', input),
    escalate: (name, input = {}) => postVerb<ActionResponse>(name, 'escalate', input),
    cancel: (name, input = {}) => postVerb<ActionResponse>(name, 'cancel', input),
    publishAuditDoc: (name, input = {}) => postVerb<PublishAuditDocResult>(name, 'publish-audit-doc', input),
    createFollowupWorkItem: (name, input = {}) => postVerb<CreateFollowupWorkItemResult>(name, 'create-followup-workitem', input),
    watchRequests: name => ({
      cluster: ctx.cluster,
      ref: approvalRequests,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
    watchPolicies: () => ({ cluster: ctx.cluster, ref: approvalPolicies }),
  }
}

export async function unwrapEnvelope<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response; fall back to HTTP status line.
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
