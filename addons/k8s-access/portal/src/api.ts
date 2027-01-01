// Every request of the k8s-access add-on goes through ctx.fetch so kcp signs
// calls as the active console user.

import { createKubeClient, type KubeClient } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  accessGrants,
  accessPolicies,
  edgeKubernetesClusters,
  type AccessGrant,
  type AccessPolicy,
  type EdgeKubernetesCluster,
} from './addon'
import type { K8sAccessContext } from './context'

export interface GrantSummaryResult {
  name: string
  policyRef: string
  subject: string
  durationMinutes: number
  phase: string
  bindingName?: string
  approvedBy?: string
  approvedAt?: string
  expiresAt?: string
  remainingMinutes?: number
  revokedBy?: string
  revokedAt?: string
  decisionNote?: string
}

export interface K8sAccessAPI {
  kube: KubeClient
  listPolicies(): Promise<AccessPolicy[]>
  getPolicy(name: string): Promise<AccessPolicy>
  createPolicy(policy: AccessPolicy): Promise<AccessPolicy>
  removePolicy(name: string, uid?: string): Promise<void>
  watchPolicies(name?: string): WatchTarget

  listGrants(): Promise<AccessGrant[]>
  getGrant(name: string): Promise<AccessGrant>
  createGrant(grant: AccessGrant): Promise<AccessGrant>
  removeGrant(name: string, uid?: string): Promise<void>
  approveGrant(name: string, note?: string): Promise<GrantSummaryResult>
  denyGrant(name: string, note: string): Promise<GrantSummaryResult>
  revokeGrant(name: string, note?: string): Promise<GrantSummaryResult>
  watchGrants(name?: string): WatchTarget

  listEdgeClusters(): Promise<EdgeKubernetesCluster[]>
}

export function k8sAccessAPI(ctx: Pick<K8sAccessContext, 'fetch' | 'cluster'>): K8sAccessAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'k8s-access-portal' })

  async function callGrantVerb(name: string, verb: 'approve' | 'deny' | 'revoke', note?: string): Promise<GrantSummaryResult> {
    const response = await ctx.fetch(kube.verbPath(accessGrants, name, verb), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ input: note !== undefined ? { note } : {} }),
    })
    return verbResult<GrantSummaryResult>(response)
  }

  return {
    kube,
    listPolicies: () => kube.listAll<AccessPolicy>(accessPolicies),
    getPolicy: name => kube.get<AccessPolicy>(accessPolicies, name),
    createPolicy: policy => kube.create<AccessPolicy>(accessPolicies, policy),
    async removePolicy(name, uid) {
      await kube.delete(accessPolicies, name, uid ? { preconditions: { uid } } : {})
    },
    watchPolicies: name => ({
      cluster: ctx.cluster,
      ref: accessPolicies,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),

    listGrants: () => kube.listAll<AccessGrant>(accessGrants),
    getGrant: name => kube.get<AccessGrant>(accessGrants, name),
    createGrant: grant => kube.create<AccessGrant>(accessGrants, grant),
    async removeGrant(name, uid) {
      await kube.delete(accessGrants, name, uid ? { preconditions: { uid } } : {})
    },
    approveGrant: (name, note) => callGrantVerb(name, 'approve', note),
    denyGrant: (name, note) => callGrantVerb(name, 'deny', note),
    revokeGrant: (name, note) => callGrantVerb(name, 'revoke', note),
    watchGrants: name => ({
      cluster: ctx.cluster,
      ref: accessGrants,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),

    async listEdgeClusters() {
      try {
        return await kube.listAll<EdgeKubernetesCluster>(edgeKubernetesClusters)
      } catch {
        // Gracefully degrade when edges add-on is not bound or 0 clusters exist.
        return []
      }
    },
  }
}

export async function verbResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Not JSON: use HTTP status line.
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
