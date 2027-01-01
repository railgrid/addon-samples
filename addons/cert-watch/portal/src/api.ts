// Every request of the add-on's pages goes through ctx.fetch, which signs
// requests as the signed-in user and restricts them to the workspace API.

import { createKubeClient, type KubeClient } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import { watchedEndpoints, type CheckNowResult, type ProbeResult, type WatchedEndpoint } from './addon'
import type { CertWatchContext } from './context'

export interface CertWatchAPI {
  kube: KubeClient
  list(): Promise<WatchedEndpoint[]>
  get(name: string): Promise<WatchedEndpoint>
  create(endpoint: WatchedEndpoint): Promise<WatchedEndpoint>
  remove(name: string, uid?: string): Promise<void>
  checkNow(name: string): Promise<CheckNowResult>
  inspectChain(name: string): Promise<ProbeResult>
  watchTarget(name?: string): WatchTarget
}

export function certWatchAPI(ctx: Pick<CertWatchContext, 'fetch' | 'cluster'>): CertWatchAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'cert-watch-portal' })
  return {
    kube,
    list: () => kube.listAll<WatchedEndpoint>(watchedEndpoints),
    get: name => kube.get<WatchedEndpoint>(watchedEndpoints, name),
    create: endpoint => kube.create<WatchedEndpoint>(watchedEndpoints, endpoint),
    async remove(name, uid) {
      await kube.delete(watchedEndpoints, name, uid ? { preconditions: { uid } } : {})
    },
    async checkNow(name) {
      const response = await ctx.fetch(kube.verbPath(watchedEndpoints, name, 'check-now'), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify({ input: {} }),
      })
      return verbResult<CheckNowResult>(response)
    },
    async inspectChain(name) {
      const response = await ctx.fetch(kube.verbPath(watchedEndpoints, name, 'inspect-chain'), {
        method: 'GET',
        headers: { Accept: 'application/json' },
      })
      return verbResult<ProbeResult>(response)
    },
    watchTarget: name => ({
      cluster: ctx.cluster,
      ref: watchedEndpoints,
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
