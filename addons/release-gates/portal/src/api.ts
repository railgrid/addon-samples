// Every request of the add-on's pages goes through ctx.fetch, signed as the
// person using the page and scoped to /clusters/<ctx.cluster>/...

import { createKubeClient, type KubeClient } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  deployOverrides,
  freezeWindows,
  type DeployOverride,
  type FreezeWindow,
  type GateDecision,
} from './addon'
import type { ReleaseGatesContext } from './context'

export interface OverrideDecisionResult {
  name: string
  freezeRef: string
  environment: string
  service?: string
  phase: string
  approvedBy?: string
  approvedAt?: string
  expiresAt?: string
  decisionNote?: string
}

export interface ReleaseGatesAPI {
  kube: KubeClient
  listFreezes(): Promise<FreezeWindow[]>
  getFreeze(name: string): Promise<FreezeWindow>
  createFreeze(fw: FreezeWindow): Promise<FreezeWindow>
  removeFreeze(name: string, uid?: string): Promise<void>
  checkAllowed(freezeName: string, environment: string, service?: string): Promise<GateDecision>
  freezesWatchTarget(name?: string): WatchTarget

  listOverrides(): Promise<DeployOverride[]>
  getOverride(name: string): Promise<DeployOverride>
  createOverride(ovr: DeployOverride): Promise<DeployOverride>
  removeOverride(name: string, uid?: string): Promise<void>
  approveOverride(name: string, note?: string): Promise<OverrideDecisionResult>
  denyOverride(name: string, note: string): Promise<OverrideDecisionResult>
  revokeOverride(name: string, note?: string): Promise<OverrideDecisionResult>
  overridesWatchTarget(name?: string): WatchTarget
}

export function releaseGatesAPI(ctx: Pick<ReleaseGatesContext, 'fetch' | 'cluster'>): ReleaseGatesAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'release-gates-portal' })

  async function postVerb<T>(path: string, input: Record<string, unknown>): Promise<T> {
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ input }),
    })
    return verbResult<T>(response)
  }

  return {
    kube,
    listFreezes: () => kube.listAll<FreezeWindow>(freezeWindows),
    getFreeze: name => kube.get<FreezeWindow>(freezeWindows, name),
    createFreeze: fw => kube.create<FreezeWindow>(freezeWindows, fw),
    async removeFreeze(name, uid) {
      await kube.delete(freezeWindows, name, uid ? { preconditions: { uid } } : {})
    },
    checkAllowed: (freezeName, environment, service) =>
      postVerb<GateDecision>(kube.verbPath(freezeWindows, freezeName, 'check-allowed'), {
        environment,
        ...(service?.trim() ? { service: service.trim() } : {}),
      }),
    freezesWatchTarget: name => ({
      cluster: ctx.cluster,
      ref: freezeWindows,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),

    listOverrides: () => kube.listAll<DeployOverride>(deployOverrides),
    getOverride: name => kube.get<DeployOverride>(deployOverrides, name),
    createOverride: ovr => kube.create<DeployOverride>(deployOverrides, ovr),
    async removeOverride(name, uid) {
      await kube.delete(deployOverrides, name, uid ? { preconditions: { uid } } : {})
    },
    approveOverride: (name, note) =>
      postVerb<OverrideDecisionResult>(kube.verbPath(deployOverrides, name, 'approve'), {
        ...(note?.trim() ? { note: note.trim() } : {}),
      }),
    denyOverride: (name, note) =>
      postVerb<OverrideDecisionResult>(kube.verbPath(deployOverrides, name, 'deny'), {
        note: note.trim(),
      }),
    revokeOverride: (name, note) =>
      postVerb<OverrideDecisionResult>(kube.verbPath(deployOverrides, name, 'revoke'), {
        ...(note?.trim() ? { note: note.trim() } : {}),
      }),
    overridesWatchTarget: name => ({
      cluster: ctx.cluster,
      ref: deployOverrides,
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
