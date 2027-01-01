import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'oncall.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const incidentsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'incidents' }
export const connectionsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'oncallconnections' }
export const edgeClustersRef: KubeResourceRef = { group: 'edges.railgrid.ai', version: 'v1alpha1', resource: 'kubernetesclusters' }

export const timelineEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'timeline' }
export const summaryEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'summary' }

export const BUILD_NAME = 'oncall'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type ProviderType = 'mock' | 'pagerduty' | 'grafana-oncall'
export type SeverityLevel = 'sev1' | 'sev2' | 'sev3' | 'sev4'
export type IncidentPhase = 'Triggered' | 'Acknowledged' | 'Resolved'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface OnCallConnection extends KubeObject {
  spec?: {
    displayName?: string
    provider?: ProviderType
    secretRef?: string
    serviceIDs?: string[]
    pollIntervalMinutes?: number
  }
  status?: {
    incidentCount?: number
    lastSyncedAt?: string
    lastError?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Incident extends KubeObject {
  spec?: {
    connectionRef?: string
    externalID?: string
    title?: string
    service?: string
    severity?: SeverityLevel
    summary?: string
    affectedEdge?: string
  }
  status?: {
    phase?: IncidentPhase
    acknowledgedBy?: string
    acknowledgedAt?: string
    resolvedBy?: string
    resolvedAt?: string
    postmortemDraft?: string
    lastError?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface TimelineEvent {
  id: string
  incidentUID: string
  eventType: string
  actor: string
  message: string
  createdAt: string
}

export interface IncidentSummary {
  total: number
  open: number
  byPhase: Record<string, number>
  bySeverity: Record<string, number>
}

export interface EdgeClusterSummary extends KubeObject {
  status?: {
    connected?: boolean
  }
}

export function incidentPhase(inc: Incident): IncidentPhase {
  return inc.status?.phase || 'Triggered'
}

export function severityTone(severity?: string): 'danger' | 'warning' | 'muted' {
  switch (severity) {
    case 'sev1':
      return 'danger'
    case 'sev2':
      return 'warning'
    default:
      return 'muted'
  }
}

export function phaseTone(phase: string): 'danger' | 'warning' | 'success' | 'muted' {
  switch (phase) {
    case 'Triggered':
      return 'danger'
    case 'Acknowledged':
      return 'warning'
    case 'Resolved':
      return 'success'
    default:
      return 'muted'
  }
}

export function connectionStatus(conn: OnCallConnection): 'Ready' | 'Pending' | 'Failed' | 'Deleting' {
  if (conn.metadata.deletionTimestamp) return 'Deleting'
  const ready = conn.status?.conditions?.find(c => c.type === 'Ready')
  if (ready?.status === 'True') return 'Ready'
  if (ready?.status === 'False') return 'Failed'
  return 'Pending'
}

export function newConnection(input: {
  name: string
  displayName?: string
  provider: ProviderType
  secretRef?: string
  serviceIDs?: string[]
  pollIntervalMinutes?: number
}): OnCallConnection {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'OnCallConnection',
    metadata: { name: input.name },
    spec: {
      displayName: input.displayName?.trim() || undefined,
      provider: input.provider,
      secretRef: input.secretRef?.trim() || undefined,
      serviceIDs: input.serviceIDs?.length ? input.serviceIDs : undefined,
      pollIntervalMinutes: input.pollIntervalMinutes ?? 5,
    },
  }
}

export function newIncident(input: {
  name: string
  connectionRef: string
  title: string
  service?: string
  severity: SeverityLevel
  summary?: string
  externalID?: string
  affectedEdge?: string
}): Incident {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Incident',
    metadata: { name: input.name },
    spec: {
      connectionRef: input.connectionRef.trim(),
      title: input.title.trim(),
      service: input.service?.trim() || undefined,
      severity: input.severity,
      summary: input.summary?.trim() || undefined,
      externalID: input.externalID?.trim() || undefined,
      affectedEdge: input.affectedEdge?.trim() || undefined,
    },
  }
}

export function demoConnection(): OnCallConnection {
  return newConnection({
    name: 'demo-mock',
    displayName: 'Demo Mock Provider',
    provider: 'mock',
    pollIntervalMinutes: 5,
  })
}

export function demoIncidents(connectionRef = 'demo-mock'): Incident[] {
  return [
    newIncident({
      name: 'demo-checkout-5xx',
      connectionRef,
      externalID: 'MOCK-1041',
      title: 'Elevated 5xx error rate on checkout-api',
      service: 'checkout-api',
      severity: 'sev1',
      summary: 'HTTP 502/503 responses exceeded 5% over the last 5 minutes after canary rollout.',
    }),
    newIncident({
      name: 'demo-orders-db-lag',
      connectionRef,
      externalID: 'MOCK-1042',
      title: 'Postgres replication lag exceeding 30s',
      service: 'orders-db',
      severity: 'sev2',
      summary: 'Read replica orders-db-r2 fell behind primary following batch backfill.',
    }),
    newIncident({
      name: 'demo-ingress-tls',
      connectionRef,
      externalID: 'MOCK-1043',
      title: 'Ingress TLS certificate expires in 7 days',
      service: 'edge-ingress',
      severity: 'sev3',
      summary: 'Automatic cert-manager renewal is retrying DNS-01 challenge for api.example.com.',
    }),
    newIncident({
      name: 'demo-ci-cache',
      connectionRef,
      externalID: 'MOCK-1044',
      title: 'Non-prod build cache hit ratio dropped below 60%',
      service: 'ci-runners',
      severity: 'sev4',
      summary: 'Cache eviction rate increased on shared runner pool; build times up ~18%.',
    }),
  ]
}

export function parseServiceIDs(text: string): string[] {
  return [...new Set(text.split(/[\n,]/).map(s => s.trim()).filter(Boolean))]
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
