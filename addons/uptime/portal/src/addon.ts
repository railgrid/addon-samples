import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'uptime.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const monitorsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'uptimemonitors' }
export const policiesRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'alertpolicies' }
export const windowsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'maintenancewindows' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const checksEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'checks' }
export const slaEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'sla' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const AnnotationSLADoc = `${GROUP}/sla-report-doc`
export const AnnotationSLADocTitle = `${GROUP}/sla-report-title`
export const AnnotationFactoryWorkItem = `${GROUP}/factory-workitem`
export const AnnotationFactoryPipeline = `${GROUP}/factory-pipeline`

export const BUILD_NAME = 'uptime'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type CheckType = 'http' | 'tcp' | 'dns' | 'ssl' | 'heartbeat'
export type MonitorState = 'up' | 'degraded' | 'down' | 'paused' | 'unknown'
export type AlertSeverity = 'warning' | 'critical'
export type MaintenanceStatus = 'scheduled' | 'active' | 'completed' | 'cancelled'
export type CheckStatus = 'up' | 'degraded' | 'down'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface UptimeMonitor extends KubeObject {
  spec?: {
    displayName: string
    checkType: CheckType
    target: string
    method?: string
    expectedStatus?: number
    timeoutSeconds?: number
    intervalSeconds?: number
    region?: string
    paused?: boolean
    alertPolicyRef?: string
    tags?: string[]
  }
  status?: {
    state?: MonitorState
    uptime24h?: string
    uptime30d?: string
    p50LatencyMs?: number
    p95LatencyMs?: number
    lastStatusCode?: number
    lastCheckedAt?: string
    consecutiveFailures?: number
    sslDaysRemaining?: number
    acknowledged?: boolean
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface AlertPolicy extends KubeObject {
  spec?: {
    displayName: string
    failureThreshold?: number
    recoveryThreshold?: number
    latencyBudgetMs?: number
    severity: AlertSeverity
    escalationNote?: string
  }
  status?: {
    monitorCount?: number
    firingCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface MaintenanceWindow extends KubeObject {
  spec?: {
    displayName: string
    description?: string
    monitorRefs?: string[]
    startsAt: string
    endsAt: string
    status: MaintenanceStatus
  }
  status?: {
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface CheckRecord {
  id: string
  monitorUID: string
  monitorName: string
  region: string
  status: CheckStatus
  statusCode: number
  latencyMs: number
  sslDaysRemaining?: number
  errorMessage?: string
  checkedAt: string
}

export interface MonitorSummary {
  name: string
  uid: string
  displayName: string
  checkType: CheckType
  target: string
  region: string
  paused: boolean
  alertPolicyRef?: string
  tags?: string[]
  state: MonitorState
  uptime24h: string
  uptime30d: string
  p50LatencyMs: number
  p95LatencyMs: number
  p99LatencyMs?: number
  lastStatusCode: number
  lastCheckedAt?: string
  consecutiveFailures: number
  sslDaysRemaining?: number
  acknowledged: boolean
  inMaintenance: boolean
  recentChecks: CheckStatus[]
}

export interface OverviewResponse {
  generatedAt: string
  avgUptime30d: string
  monitorsTotal: number
  monitorsUp: number
  monitorsDegraded: number
  monitorsDown: number
  monitorsPaused: number
  monitorsUnknown: number
  avgP95LatencyMs: number
  avgP99LatencyMs?: number
  firingAlerts: number
  monitors: MonitorSummary[]
}

export interface SLAMonitorEntry {
  monitorUID: string
  monitorName: string
  totalChecks: number
  upChecks: number
  degradedChecks: number
  downChecks: number
  uptimePct: number
  uptime: string
  p50LatencyMs: number
  p95LatencyMs: number
  p99LatencyMs?: number
  avgLatencyMs: number
}

export interface SLAReport {
  generatedAt: string
  days: number
  from: string
  to: string
  overallUptime: string
  totalChecks: number
  monitors: SLAMonitorEntry[]
}

export function monitorTone(state?: string): 'success' | 'warning' | 'danger' | 'muted' {
  switch ((state ?? '').toLowerCase()) {
    case 'up':
      return 'success'
    case 'degraded':
      return 'warning'
    case 'down':
      return 'danger'
    default:
      return 'muted'
  }
}

export function sslBadgeTone(days?: number): 'success' | 'warning' | 'danger' | 'muted' {
  if (days === undefined || days === null) return 'muted'
  if (days <= 7) return 'danger'
  if (days <= 21) return 'warning'
  return 'success'
}

export function newMonitor(input: {
  name: string
  displayName: string
  checkType: CheckType
  target: string
  method?: string
  expectedStatus?: number
  timeoutSeconds?: number
  intervalSeconds?: number
  region?: string
  alertPolicyRef?: string
  tags?: string[]
}): UptimeMonitor {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'UptimeMonitor',
    metadata: { name: input.name.trim() },
    spec: {
      displayName: input.displayName.trim(),
      checkType: input.checkType,
      target: input.target.trim(),
      method: input.method?.trim() || (input.checkType === 'http' ? 'GET' : undefined),
      expectedStatus: input.expectedStatus || (input.checkType === 'http' ? 200 : undefined),
      timeoutSeconds: input.timeoutSeconds || 10,
      intervalSeconds: input.intervalSeconds || 60,
      region: input.region?.trim() || 'us-east-1',
      alertPolicyRef: input.alertPolicyRef?.trim() || undefined,
      tags: input.tags?.length ? input.tags : undefined,
    },
  }
}

export function newAlertPolicy(input: {
  name: string
  displayName: string
  failureThreshold: number
  recoveryThreshold: number
  latencyBudgetMs: number
  severity: AlertSeverity
  escalationNote?: string
}): AlertPolicy {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'AlertPolicy',
    metadata: { name: input.name.trim() },
    spec: {
      displayName: input.displayName.trim(),
      failureThreshold: input.failureThreshold,
      recoveryThreshold: input.recoveryThreshold,
      latencyBudgetMs: input.latencyBudgetMs,
      severity: input.severity,
      escalationNote: input.escalationNote?.trim() || undefined,
    },
  }
}

export function newMaintenanceWindow(input: {
  name: string
  displayName: string
  description?: string
  monitorRefs?: string[]
  startsAt: string
  endsAt: string
  status?: MaintenanceStatus
}): MaintenanceWindow {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'MaintenanceWindow',
    metadata: { name: input.name.trim() },
    spec: {
      displayName: input.displayName.trim(),
      description: input.description?.trim() || undefined,
      monitorRefs: input.monitorRefs?.length ? input.monitorRefs : undefined,
      startsAt: input.startsAt,
      endsAt: input.endsAt,
      status: input.status ?? 'scheduled',
    },
  }
}

export function parseTags(raw: string): string[] {
  return [...new Set(raw.split(/[\n,]/).map(t => t.trim()).filter(Boolean))]
}

export function formatLatency(ms?: number): string {
  if (ms === undefined || ms === null || ms <= 0) return '—'
  return `${ms} ms`
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export interface EdgeNodeSummary {
  name: string
  kind: string
  connected: boolean
  phase?: string
  hostname?: string
  agentVersion?: string
  lastHeartbeatTime?: string
}

export interface EdgesIntegrationStatus {
  available: boolean
  reason?: string
  clusterCount: number
  serverCount: number
  connectedCount: number
  disconnectedCount: number
  clusters: EdgeNodeSummary[]
  servers: EdgeNodeSummary[]
}

export interface InfraInstanceSummary {
  name: string
  template?: string
  phase?: string
  networkPhase?: string
  message?: string
  ready: boolean
}

export interface InfrastructureIntegrationStatus {
  available: boolean
  reason?: string
  instanceCount: number
  readyCount: number
  failedCount: number
  instances: InfraInstanceSummary[]
}

export interface WorksuiteLibrarySummary {
  name: string
  title?: string
}

export interface WorksuiteDocSummary {
  name: string
  title?: string
}

export interface WorksuiteIntegrationStatus {
  available: boolean
  reason?: string
  libraryCount: number
  documentCount: number
  libraries: WorksuiteLibrarySummary[]
  documents: WorksuiteDocSummary[]
}

export interface FactoryPipelineSummary {
  name: string
  displayName?: string
  repositoryRef?: string
  ready: boolean
}

export interface FactoryWorkItemSummary {
  name: string
  title?: string
  pipelineRef?: string
  state?: string
  phase?: string
  prURL?: string
}

export interface FactoryIntegrationStatus {
  available: boolean
  reason?: string
  pipelineCount: number
  workItemCount: number
  pipelines: FactoryPipelineSummary[]
  workItems: FactoryWorkItemSummary[]
}

export interface AgentSummary {
  name: string
  displayName?: string
  description?: string
}

export interface AgentsIntegrationStatus {
  available: boolean
  reason?: string
  agentCount: number
  runCount: number
  agents: AgentSummary[]
}

export interface IntegrationsResponse {
  edges: EdgesIntegrationStatus
  infrastructure: InfrastructureIntegrationStatus
  worksuite: WorksuiteIntegrationStatus
  factory: FactoryIntegrationStatus
  agents: AgentsIntegrationStatus
}

export interface PublishSLAReportRequest {
  library?: string
  title?: string
  days?: number
  notes?: string
}

export interface PublishSLAReportResult {
  available: boolean
  reason?: string
  document?: string
  title: string
  library: string
  previewMarkdown?: string
  monitor: string
}

export interface CreateRemediationWorkItemRequest {
  pipelineRef?: string
  title?: string
  description?: string
  acceptanceCriteria?: string[]
  priority?: number
}

export interface CreateRemediationWorkItemResult {
  available: boolean
  schemaLag?: boolean
  reason?: string
  workItem?: string
  pipeline?: string
  state: string
  title: string
  manifestYAML?: string
  manifestJSON?: string
  monitor: string
}
