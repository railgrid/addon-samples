// Every request of the flags add-on's pages goes through ctx.fetch.

import { createKubeClient, type KubeClient } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import { flags, type EvaluationResult, type Flag } from './addon'
import type { FlagsContext } from './context'

export interface EvaluateInput {
  environment: string
  subject?: string
}

export interface ToggleInput {
  environment: string
  enabled: boolean
  rolloutPercent?: number
  note?: string
}

export interface ToggleResult {
  flag: string
  key: string
  environment: string
  enabled: boolean
  rolloutPercent: number
  activeEnvironments: number
  lastToggledBy: string
  lastToggledAt: string
  note?: string
}

export interface KillSwitchInput {
  active: boolean
  note?: string
}

export interface KillSwitchResult {
  flag: string
  key: string
  killSwitch: boolean
  activeEnvironments: number
  lastToggledBy: string
  lastToggledAt: string
  note?: string
}

export interface FlagsAPI {
  kube: KubeClient
  list(): Promise<Flag[]>
  get(name: string): Promise<Flag>
  create(flag: Flag): Promise<Flag>
  update(flag: Flag): Promise<Flag>
  remove(name: string, uid?: string): Promise<void>
  evaluate(name: string, input: EvaluateInput): Promise<EvaluationResult>
  toggle(name: string, input: ToggleInput): Promise<ToggleResult>
  killSwitch(name: string, input: KillSwitchInput): Promise<KillSwitchResult>
  watchTarget(name?: string): WatchTarget
}

export function flagsAPI(ctx: Pick<FlagsContext, 'fetch' | 'cluster'>): FlagsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'flags-portal' })
  return {
    kube,
    list: () => kube.listAll<Flag>(flags),
    get: name => kube.get<Flag>(flags, name),
    create: flag => kube.create<Flag>(flags, flag),
    update: flag => kube.update<Flag>(flags, flag),
    async remove(name, uid) {
      await kube.delete(flags, name, uid ? { preconditions: { uid } } : {})
    },
    async evaluate(name, input) {
      const response = await ctx.fetch(kube.verbPath(flags, name, 'evaluate'), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify({ input }),
      })
      return verbResult<EvaluationResult>(response)
    },
    async toggle(name, input) {
      const response = await ctx.fetch(kube.verbPath(flags, name, 'toggle'), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify({ input }),
      })
      return verbResult<ToggleResult>(response)
    },
    async killSwitch(name, input) {
      const response = await ctx.fetch(kube.verbPath(flags, name, 'kill-switch'), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify({ input }),
      })
      return verbResult<KillSwitchResult>(response)
    },
    watchTarget: name => ({ cluster: ctx.cluster, ref: flags, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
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
