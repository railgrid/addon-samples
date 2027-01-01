import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'observability.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const telemetrySources: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'telemetrysources' }
export const silenceRequests: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'silencerequests' }

export const monitorsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'monitors' }
export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }

export const BUILD_NAME = 'observability'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type ProviderKind = 'mock' | 'prometheus' | 'datadog'
export type SilencePhase = 'PendingApproval' | 'Active' | 'Expired' | 'Rejected' | 'Revoked'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface TelemetrySource extends KubeObject {
  spec?: {
    displayName?: string
    provider?: ProviderKind
    baseURL?: string
    secretRef?: string
    pollIntervalMinutes?: number
  }
  status?: {
    monitorCount?: number
    firingCount?: number
    lastSyncedAt?: string
    lastError?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface SilenceRequest extends KubeObject {
  spec?: {
    sourceRef?: string
    monitorID?: string
    monitorName?: string
    durationMinutes?: number
    reason?: string
    requester?: string
  }
  status?: {
    phase?: SilencePhase
    externalSilenceID?: string
    approvedBy?: string
    approvedAt?: string
    expiresAt?: string
    decisionNote?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Monitor {
  id: string
  sourceUID: string
  sourceName: string
  monitorID: string
  name: string
  state: 'OK' | 'Warn' | 'Alert' | string
  service: string
  query: string
  message: string
  updatedAt: string
}

export interface Overview {
  counts: {
    total: number
    alert: number
    warn: number
    ok: number
  }
  activeSilences: number
  firing: Monitor[]
}

export interface QueryPoint {
  timestamp: string
  value: number
}

export interface QuerySeries {
  metric: string
  labels?: Record<string, string>
  points: QueryPoint[]
}

export interface LogEntry {
  timestamp: string
  level: string
  service: string
  message: string
}

export interface QueryResult {
  provider: string
  kind: 'metrics' | 'logs'
  query: string
  rangeMinutes: number
  series?: QuerySeries[]
  logs?: LogEntry[]
  summary: string
}

export function sourceStatus(source: TelemetrySource): 'Ready' | 'Pending' | 'Failed' | 'Deleting' {
  if (source.metadata.deletionTimestamp) return 'Deleting'
  const ready = source.status?.conditions?.find(c => c.type === 'Ready')
  const current = (source.status?.observedGeneration ?? 0) >= (source.metadata.generation ?? 0)
  if (ready?.status === 'True' && current) return 'Ready'
  return ready?.status === 'False' ? 'Failed' : 'Pending'
}

export function silencePhase(sr: SilenceRequest): SilencePhase {
  return sr.status?.phase || 'PendingApproval'
}

export function silenceTone(phase: SilencePhase): 'success' | 'warning' | 'danger' | 'muted' {
  switch (phase) {
    case 'Active':
      return 'success'
    case 'PendingApproval':
      return 'warning'
    case 'Rejected':
      return 'danger'
    default:
      return 'muted'
  }
}

export function monitorTone(state: string): 'success' | 'warning' | 'danger' | 'muted' {
  switch (state.toLowerCase()) {
    case 'alert':
    case 'firing':
      return 'danger'
    case 'warn':
    case 'warning':
      return 'warning'
    case 'ok':
      return 'success'
    default:
      return 'muted'
  }
}

export function newTelemetrySource(input: {
  name: string
  displayName?: string
  provider: ProviderKind
  baseURL?: string
  secretRef?: string
  pollIntervalMinutes?: number
}): TelemetrySource {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'TelemetrySource',
    metadata: { name: input.name },
    spec: {
      displayName: input.displayName?.trim() || undefined,
      provider: input.provider,
      baseURL: input.baseURL?.trim() || undefined,
      secretRef: input.secretRef?.trim() || undefined,
      pollIntervalMinutes: input.pollIntervalMinutes ?? 5,
    },
  }
}

export function newDemoTelemetrySource(name = 'demo-telemetry'): TelemetrySource {
  return newTelemetrySource({
    name,
    displayName: 'Demo Telemetry (Mock)',
    provider: 'mock',
    pollIntervalMinutes: 5,
  })
}

export function newSilenceRequest(input: {
  name: string
  sourceRef: string
  monitorID: string
  monitorName?: string
  durationMinutes?: number
  reason: string
  requester?: string
}): SilenceRequest {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'SilenceRequest',
    metadata: { name: input.name },
    spec: {
      sourceRef: input.sourceRef,
      monitorID: input.monitorID,
      monitorName: input.monitorName,
      durationMinutes: input.durationMinutes ?? 30,
      reason: input.reason,
      requester: input.requester || 'console',
    },
  }
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
