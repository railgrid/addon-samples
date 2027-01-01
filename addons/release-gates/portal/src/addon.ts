// What this add-on is, for its pages: the API they read and write, and the
// name its custom element is defined under.

import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'releases.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const freezeWindows: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'freezewindows' }
export const deployOverrides: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'deployoverrides' }

export const BUILD_NAME = 'release-gates'

export const DEFAULT_OVERRIDE_DURATION_MINUTES = 60
export const MAX_OVERRIDE_DURATION_MINUTES = 240

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export type FreezePhase = 'Scheduled' | 'Active' | 'Ended' | 'Invalid' | 'Pending' | 'Deleting'
export type OverridePhase = 'Pending' | 'Approved' | 'Expired' | 'Denied' | 'Revoked' | 'Deleting'

export interface FreezeWindow extends KubeObject {
  spec?: {
    displayName?: string
    environments?: string[]
    services?: string[]
    startsAt?: string
    endsAt?: string
    reason?: string
    owner?: string
  }
  status?: {
    active?: boolean
    phase?: 'Scheduled' | 'Active' | 'Ended'
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface DeployOverride extends KubeObject {
  spec?: {
    freezeRef?: string
    environment?: string
    service?: string
    requester?: string
    justification?: string
    durationMinutes?: number
  }
  status?: {
    phase?: 'Pending' | 'Approved' | 'Expired' | 'Denied' | 'Revoked'
    approvedBy?: string
    approvedAt?: string
    expiresAt?: string
    decisionNote?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface GateDecision {
  allowed: boolean
  blockedByFreeze?: string
  overriddenBy?: string
  reason: string
}

export function freezePhase(fw: FreezeWindow, nowMs = Date.now()): FreezePhase {
  if (fw.metadata.deletionTimestamp) return 'Deleting'
  const ready = fw.status?.conditions?.find(c => c.type === 'Ready')
  if (ready?.status === 'False' && ready.reason === 'InvalidWindow') return 'Invalid'
  if (fw.status?.phase) return fw.status.phase
  const start = fw.spec?.startsAt ? Date.parse(fw.spec.startsAt) : NaN
  const end = fw.spec?.endsAt ? Date.parse(fw.spec.endsAt) : NaN
  if (Number.isNaN(start) || Number.isNaN(end)) return 'Pending'
  if (end <= start) return 'Invalid'
  if (nowMs < start) return 'Scheduled'
  if (nowMs >= end) return 'Ended'
  return 'Active'
}

export function freezeIsActive(fw: FreezeWindow, nowMs = Date.now()): boolean {
  if (fw.metadata.deletionTimestamp) return false
  const start = fw.spec?.startsAt ? Date.parse(fw.spec.startsAt) : NaN
  const end = fw.spec?.endsAt ? Date.parse(fw.spec.endsAt) : NaN
  if (!Number.isNaN(start) && !Number.isNaN(end) && end > start) {
    return nowMs >= start && nowMs < end
  }
  return fw.status?.active === true
}

export function overridePhase(ovr: DeployOverride): OverridePhase {
  if (ovr.metadata.deletionTimestamp) return 'Deleting'
  return ovr.status?.phase ?? 'Pending'
}

export function overrideIsActive(ovr: DeployOverride, nowMs = Date.now()): boolean {
  if (ovr.metadata.deletionTimestamp) return false
  if (ovr.status?.phase !== 'Approved') return false
  if (!ovr.status.expiresAt) return true
  const expires = Date.parse(ovr.status.expiresAt)
  return Number.isNaN(expires) || nowMs < expires
}

export function overrideBucket(ovr: DeployOverride, nowMs = Date.now()): 'pending' | 'active' | 'history' {
  const phase = overridePhase(ovr)
  if (phase === 'Pending') return 'pending'
  if (phase === 'Approved' && overrideIsActive(ovr, nowMs)) return 'active'
  return 'history'
}

export function phaseTone(phase: string): 'success' | 'warning' | 'danger' | 'muted' {
  switch (phase) {
    case 'Active':
    case 'Approved':
      return 'success'
    case 'Pending':
    case 'Scheduled':
      return 'warning'
    case 'Denied':
    case 'Invalid':
      return 'danger'
    default:
      return 'muted'
  }
}

export function newFreezeWindow(input: {
  name: string
  displayName?: string
  environments: string[]
  services?: string[]
  startsAt: string
  endsAt: string
  reason?: string
  owner?: string
}): FreezeWindow {
  const services = (input.services ?? []).map(s => s.trim()).filter(Boolean)
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FreezeWindow',
    metadata: { name: input.name.trim() },
    spec: {
      ...(input.displayName?.trim() ? { displayName: input.displayName.trim() } : {}),
      environments: input.environments.map(e => e.trim()).filter(Boolean),
      ...(services.length ? { services } : {}),
      startsAt: input.startsAt,
      endsAt: input.endsAt,
      ...(input.reason?.trim() ? { reason: input.reason.trim() } : {}),
      ...(input.owner?.trim() ? { owner: input.owner.trim() } : {}),
    },
  }
}

export function newDeployOverride(input: {
  name: string
  freezeRef: string
  environment: string
  service?: string
  requester?: string
  justification: string
  durationMinutes?: number
}): DeployOverride {
  const duration = input.durationMinutes && input.durationMinutes > 0
    ? input.durationMinutes
    : DEFAULT_OVERRIDE_DURATION_MINUTES
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'DeployOverride',
    metadata: { name: input.name.trim() },
    spec: {
      freezeRef: input.freezeRef.trim(),
      environment: input.environment.trim(),
      ...(input.service?.trim() ? { service: input.service.trim() } : {}),
      ...(input.requester?.trim() ? { requester: input.requester.trim() } : {}),
      justification: input.justification.trim(),
      durationMinutes: duration,
    },
  }
}

export function splitList(raw: string): string[] {
  return raw
    .split(',')
    .map(part => part.trim())
    .filter(Boolean)
}

export function formatTimestamp(iso: string | undefined): string {
  if (!iso) return '—'
  const ms = Date.parse(iso)
  if (Number.isNaN(ms)) return iso
  return new Date(ms).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}

export function toDatetimeLocal(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function fromDatetimeLocal(value: string): string | null {
  if (!value) return null
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return null
  return d.toISOString()
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
