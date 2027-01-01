// API schema and UI helpers for the flags add-on.

import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'flags.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const flags: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'flags' }

export const BUILD_NAME = 'flags'

export const DEFAULT_ENVIRONMENTS = ['production', 'staging', 'development'] as const

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export interface EnvironmentRule {
  name: string
  enabled: boolean
  rolloutPercent: number
  allowList?: string[]
  denyList?: string[]
}

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface Flag extends KubeObject {
  spec?: {
    displayName?: string
    key?: string
    description?: string
    defaultValue?: boolean
    killSwitch?: boolean
    environments?: EnvironmentRule[]
    tags?: string[]
  }
  status?: {
    activeEnvironments?: number
    lastEvaluatedAt?: string
    lastToggledBy?: string
    lastToggledAt?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface EvaluationResult {
  key: string
  environment: string
  value: boolean
  reason: string
  matchedRule?: string
  bucket: number
}

export type FlagState = 'Ready' | 'Pending' | 'Deleting' | 'Kill Switch'

export function flagStatus(flag: Flag): FlagState {
  if (flag.metadata.deletionTimestamp) return 'Deleting'
  if (flag.spec?.killSwitch) return 'Kill Switch'
  const ready = flag.status?.conditions?.find(c => c.type === 'Ready')
  const current = (flag.status?.observedGeneration ?? 0) >= (flag.metadata.generation ?? 0)
  return ready?.status === 'True' && current ? 'Ready' : 'Pending'
}

export function activeEnvironmentCount(flag: Flag): number {
  if (flag.spec?.killSwitch) return 0
  return (flag.spec?.environments ?? []).filter(rule => rule.enabled).length
}

export function environmentRuleFor(flag: Flag, environment: string): EnvironmentRule | undefined {
  const target = environment.trim().toLowerCase()
  return (flag.spec?.environments ?? []).find(rule => rule.name.trim().toLowerCase() === target)
}

export function knownEnvironments(items: Flag[]): string[] {
  const seen = new Set<string>()
  const ordered: string[] = []
  const add = (env: string) => {
    const trimmed = env.trim()
    if (!trimmed) return
    const key = trimmed.toLowerCase()
    if (!seen.has(key)) {
      seen.add(key)
      ordered.push(trimmed)
    }
  }
  for (const env of DEFAULT_ENVIRONMENTS) add(env)
  for (const flag of items) {
    for (const rule of flag.spec?.environments ?? []) {
      add(rule.name)
    }
  }
  return ordered
}

export function parseSubjectList(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const part of raw.split(/[\n,]+/)) {
    const trimmed = part.trim()
    if (trimmed && !seen.has(trimmed)) {
      seen.add(trimmed)
      out.push(trimmed)
    }
  }
  return out
}

export function formatSubjectList(list?: string[]): string {
  return (list ?? []).join(', ')
}

export function formatReason(reason: string): string {
  switch (reason) {
    case 'kill_switch':
      return 'Kill switch'
    case 'deny_list':
      return 'Deny list'
    case 'allow_list':
      return 'Allow list'
    case 'env_disabled':
      return 'Env disabled'
    case 'rollout_in':
      return 'Rollout (in)'
    case 'rollout_out':
      return 'Rollout (out)'
    case 'default':
      return 'Default value'
    default:
      return reason
  }
}

export function newFlag(input: {
  name: string
  key: string
  displayName?: string
  description?: string
  defaultValue: boolean
  killSwitch?: boolean
  tags?: string[]
  environments?: EnvironmentRule[]
}): Flag {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Flag',
    metadata: { name: input.name },
    spec: {
      key: input.key,
      ...(input.displayName ? { displayName: input.displayName } : {}),
      ...(input.description ? { description: input.description } : {}),
      defaultValue: input.defaultValue,
      killSwitch: Boolean(input.killSwitch),
      ...(input.tags && input.tags.length ? { tags: input.tags } : {}),
      environments: input.environments ?? [],
    },
  }
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
