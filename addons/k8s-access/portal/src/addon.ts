// What this add-on is, for its pages: the API they read and write, and the
// name its custom element is defined under.

import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'access.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const accessPolicies: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'accesspolicies' }
export const accessGrants: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'accessgrants' }
export const edgeKubernetesClusters: KubeResourceRef = {
  group: 'edges.railgrid.ai',
  version: 'v1alpha1',
  resource: 'kubernetesclusters',
}

export const BUILD_NAME = 'k8s-access'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type RiskLevel = 'low' | 'medium' | 'high'
export type GrantPhase = 'Pending' | 'Active' | 'Expired' | 'Denied' | 'Revoked'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface AccessPolicy extends KubeObject {
  spec?: {
    displayName?: string
    clusterRef?: string
    namespace?: string
    roleName?: string
    maxDurationMinutes?: number
    riskLevel?: RiskLevel
  }
  status?: {
    activeGrants?: number
    clusterReachable?: boolean
    lastError?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface AccessGrant extends KubeObject {
  spec?: {
    policyRef?: string
    subject?: string
    durationMinutes?: number
    justification?: string
  }
  status?: {
    phase?: GrantPhase
    bindingName?: string
    approvedBy?: string
    approvedAt?: string
    expiresAt?: string
    revokedBy?: string
    revokedAt?: string
    decisionNote?: string
    lastError?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface EdgeKubernetesCluster extends KubeObject {
  status?: {
    connected?: boolean
  }
}

export function grantPhase(grant: AccessGrant): GrantPhase | 'Deleting' {
  if (grant.metadata.deletionTimestamp) return 'Deleting'
  return grant.status?.phase || 'Pending'
}

export function grantPhaseTone(phase: string): 'success' | 'warning' | 'danger' | 'muted' {
  switch (phase) {
    case 'Active':
      return 'success'
    case 'Pending':
      return 'warning'
    case 'Denied':
    case 'Revoked':
    case 'Deleting':
      return 'danger'
    case 'Expired':
    default:
      return 'muted'
  }
}

export function policyStatus(policy: AccessPolicy): 'Reachable' | 'Unreachable' | 'Pending' | 'Deleting' {
  if (policy.metadata.deletionTimestamp) return 'Deleting'
  const ready = policy.status?.conditions?.find(c => c.type === 'Ready')
  if (!ready) return 'Pending'
  return policy.status?.clusterReachable ? 'Reachable' : 'Unreachable'
}

export function policyScopeLabel(policy: AccessPolicy): string {
  const ns = policy.spec?.namespace?.trim()
  return ns ? ns : 'Cluster-wide'
}

export function policyMaxDuration(policy: AccessPolicy): number {
  const value = policy.spec?.maxDurationMinutes
  return value && value > 0 ? value : 60
}

export function riskLabel(level?: string): string {
  switch (level) {
    case 'high':
      return 'High'
    case 'medium':
      return 'Medium'
    default:
      return 'Low'
  }
}

export function formatTTL(expiresAt: string | undefined, nowMs: number): string {
  if (!expiresAt) return '—'
  const target = Date.parse(expiresAt)
  if (!Number.isFinite(target)) return '—'
  const remainingSec = Math.max(0, Math.floor((target - nowMs) / 1000))
  if (remainingSec <= 0) return 'Expired'
  const hours = Math.floor(remainingSec / 3600)
  const minutes = Math.floor((remainingSec % 3600) / 60)
  const seconds = remainingSec % 60
  if (hours > 0) return `${hours}h ${String(minutes).padStart(2, '0')}m ${String(seconds).padStart(2, '0')}s`
  return `${minutes}m ${String(seconds).padStart(2, '0')}s`
}

export function formatTimestamp(value?: string): string {
  if (!value) return '—'
  const parsed = Date.parse(value)
  if (!Number.isFinite(parsed)) return value
  return new Date(parsed).toLocaleString()
}

export function newPolicy(input: {
  name: string
  displayName: string
  clusterRef: string
  namespace?: string
  roleName: string
  maxDurationMinutes: number
  riskLevel: RiskLevel
}): AccessPolicy {
  const ns = input.namespace?.trim()
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'AccessPolicy',
    metadata: { name: input.name.trim() },
    spec: {
      displayName: input.displayName.trim(),
      clusterRef: input.clusterRef.trim(),
      ...(ns ? { namespace: ns } : {}),
      roleName: input.roleName.trim(),
      maxDurationMinutes: input.maxDurationMinutes,
      riskLevel: input.riskLevel,
    },
  }
}

export function newGrant(input: {
  name: string
  policyRef: string
  subject: string
  durationMinutes: number
  justification?: string
}): AccessGrant {
  const justification = input.justification?.trim()
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'AccessGrant',
    metadata: { name: input.name.trim() },
    spec: {
      policyRef: input.policyRef.trim(),
      subject: input.subject.trim(),
      durationMinutes: input.durationMinutes,
      ...(justification ? { justification } : {}),
    },
  }
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
