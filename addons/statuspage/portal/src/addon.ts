// API contract, types, and pure helpers for the statuspage add-on UI.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'statuspage.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const serviceComponents: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'servicecomponents' }
export const statusIncidents: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'statusincidents' }
export const maintenanceWindows: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'maintenancewindows' }

export const summaryEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'summary' }
export const updatesEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'updates' }
export const uptimeEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'uptime' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const ANNOTATION_EDGE_CLUSTER = 'statuspage.samples.railgrid.ai/edge-cluster'
export const ANNOTATION_EDGE_SERVER = 'statuspage.samples.railgrid.ai/edge-server'
export const ANNOTATION_INFRA_INSTANCE = 'statuspage.samples.railgrid.ai/infra-instance'
export const ANNOTATION_POSTMORTEM_DOC = 'statuspage.samples.railgrid.ai/postmortem-doc'
export const ANNOTATION_POSTMORTEM_TITLE = 'statuspage.samples.railgrid.ai/postmortem-doc-title'
export const ANNOTATION_FACTORY_WORKITEM = 'statuspage.samples.railgrid.ai/factory-workitem'
export const ANNOTATION_FACTORY_PIPELINE = 'statuspage.samples.railgrid.ai/factory-pipeline'

export const BUILD_NAME = 'statuspage'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type ComponentStatus = 'operational' | 'degraded' | 'partial_outage' | 'major_outage' | 'maintenance'
export type IncidentImpact = 'none' | 'minor' | 'major' | 'critical'
export type IncidentStatus = 'investigating' | 'identified' | 'monitoring' | 'resolved'
export type MaintenanceStatus = 'scheduled' | 'in_progress' | 'completed' | 'cancelled'
export type BadgeTone = 'success' | 'warning' | 'danger' | 'muted'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface ServiceComponent extends KubeObject {
  spec?: {
    displayName?: string
    group?: string
    description?: string
    status?: ComponentStatus
    displayOrder?: number
  }
  status?: {
    uptime30d?: string
    uptime90d?: string
    activeIncidents?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface StatusIncident extends KubeObject {
  spec?: {
    title?: string
    impact?: IncidentImpact
    status?: IncidentStatus
    affectedComponents?: string[]
    startedAt?: string
    resolvedAt?: string
    postmortemSummary?: string
  }
  status?: {
    updateCount?: number
    lastUpdateAt?: string
    durationMinutes?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface MaintenanceWindow extends KubeObject {
  spec?: {
    title?: string
    description?: string
    affectedComponents?: string[]
    scheduledStart?: string
    scheduledEnd?: string
    status?: MaintenanceStatus
  }
  status?: {
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface IncidentUpdate {
  id: string
  incidentUID: string
  incidentName: string
  status: IncidentStatus
  message: string
  author: string
  createdAt: string
}

export interface DailyUptime {
  componentUID: string
  componentName: string
  day: string
  uptimePct: number
  downtimeMinutes: number
  incidentsCount: number
}

export interface ComponentSummary {
  name: string
  uid: string
  displayName: string
  group: string
  description?: string
  status: ComponentStatus
  displayOrder: number
  uptime30d: string
  uptime90d: string
  activeIncidents: number
  edgeCluster?: string
  edgeServer?: string
  infraInstance?: string
  dailyUptime: DailyUptime[]
}

export interface GroupSummary {
  name: string
  status: ComponentStatus
  components: ComponentSummary[]
}

export interface SummaryKPIs {
  totalComponents: number
  operationalComponents: number
  degradedComponents: number
  outageComponents: number
  maintenanceComponents: number
  activeIncidents: number
  resolvedIncidents: number
  upcomingMaintenances: number
  activeMaintenances: number
  uptime30d: string
  uptime90d: string
}

export interface IncidentSummary {
  name: string
  uid: string
  title: string
  impact: IncidentImpact
  status: IncidentStatus
  affectedComponents: string[]
  startedAt?: string
  resolvedAt?: string
  postmortemSummary?: string
  postmortemDoc?: string
  postmortemDocTitle?: string
  factoryWorkItem?: string
  factoryPipeline?: string
  updateCount: number
  lastUpdateAt?: string
  durationMinutes: number
}

export interface EdgeNodeSummary {
  name: string
  kind: 'kubernetescluster' | 'linuxserver'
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

export interface PublishPostmortemResult {
  available: boolean
  reason?: string
  document?: string
  title: string
  library: string
  previewMarkdown?: string
  incident: string
}

export interface CreateFollowupWorkItemResult {
  available: boolean
  schemaLag?: boolean
  reason?: string
  workItem?: string
  pipeline?: string
  state: string
  title: string
  manifestYAML?: string
  manifestJSON?: string
  incident: string
}

export interface CommsTemplate {
  phase: IncidentStatus
  label: string
  body: string
}

export function buildCustomerCommsTemplates(input: {
  title: string
  affectedComponents: readonly string[]
  impact?: string
}): CommsTemplate[] {
  const scope = input.affectedComponents.length ? input.affectedComponents.join(', ') : 'affected services'
  const impactNote = input.impact === 'critical' || input.impact === 'major'
    ? 'Users may experience errors or interruptions.'
    : 'Users may experience intermittent latency or degraded performance.'
  return [
    {
      phase: 'investigating',
      label: 'Investigating',
      body: `We are investigating an issue impacting ${scope} (${input.title}). ${impactNote} Our engineers are actively diagnosing the cause and we will provide the next update within 30 minutes.`,
    },
    {
      phase: 'identified',
      label: 'Identified',
      body: `We have identified the root cause behind ${input.title} affecting ${scope} and are implementing a mitigation. We will share another update as soon as recovery begins.`,
    },
    {
      phase: 'monitoring',
      label: 'Monitoring',
      body: `A fix has been deployed for ${input.title} affecting ${scope}. Metrics are returning to normal levels and we are closely monitoring stability before closing this incident.`,
    },
    {
      phase: 'resolved',
      label: 'Resolved',
      body: `This incident (${input.title}) has been resolved and ${scope} is operating normally. Thank you for your patience; a blameless postmortem summary will follow where applicable.`,
    },
  ]
}

export interface MaintenanceSummary {
  name: string
  uid: string
  title: string
  description?: string
  affectedComponents: string[]
  scheduledStart: string
  scheduledEnd: string
  status: MaintenanceStatus
}

export interface StatusSummary {
  overallStatus: ComponentStatus
  overallLabel: string
  generatedAt: string
  kpis: SummaryKPIs
  groups: GroupSummary[]
  activeIncidents: IncidentSummary[]
  recentIncidents: IncidentSummary[]
  upcomingMaintenances: MaintenanceSummary[]
}

export interface UptimeBarSlot {
  day: string
  uptimePct: number | null
  downtimeMinutes: number
  incidentsCount: number
  tone: 'operational' | 'degraded' | 'outage' | 'empty'
}

export const COMPONENT_STATUS_OPTIONS: ReadonlyArray<{ value: ComponentStatus; label: string }> = [
  { value: 'operational', label: 'Operational' },
  { value: 'degraded', label: 'Degraded Performance' },
  { value: 'partial_outage', label: 'Partial Outage' },
  { value: 'major_outage', label: 'Major Outage' },
  { value: 'maintenance', label: 'Under Maintenance' },
]

export const INCIDENT_IMPACT_OPTIONS: ReadonlyArray<{ value: IncidentImpact; label: string }> = [
  { value: 'none', label: 'None' },
  { value: 'minor', label: 'Minor' },
  { value: 'major', label: 'Major' },
  { value: 'critical', label: 'Critical' },
]

export const INCIDENT_STATUS_OPTIONS: ReadonlyArray<{ value: IncidentStatus; label: string }> = [
  { value: 'investigating', label: 'Investigating' },
  { value: 'identified', label: 'Identified' },
  { value: 'monitoring', label: 'Monitoring' },
  { value: 'resolved', label: 'Resolved' },
]

export const MAINTENANCE_STATUS_OPTIONS: ReadonlyArray<{ value: MaintenanceStatus; label: string }> = [
  { value: 'scheduled', label: 'Scheduled' },
  { value: 'in_progress', label: 'In Progress' },
  { value: 'completed', label: 'Completed' },
  { value: 'cancelled', label: 'Cancelled' },
]

export function componentStatusLabel(status?: string): string {
  switch (status) {
    case 'degraded': return 'Degraded'
    case 'partial_outage': return 'Partial Outage'
    case 'major_outage': return 'Major Outage'
    case 'maintenance': return 'Maintenance'
    default: return 'Operational'
  }
}

export function componentStatusTone(status?: string): BadgeTone {
  switch (status) {
    case 'degraded': return 'warning'
    case 'partial_outage':
    case 'major_outage': return 'danger'
    case 'maintenance': return 'muted'
    default: return 'success'
  }
}

export function incidentStatusLabel(status?: string): string {
  switch (status) {
    case 'identified': return 'Identified'
    case 'monitoring': return 'Monitoring'
    case 'resolved': return 'Resolved'
    default: return 'Investigating'
  }
}

export function incidentStatusTone(status?: string): BadgeTone {
  switch (status) {
    case 'resolved': return 'success'
    case 'monitoring': return 'muted'
    case 'identified': return 'warning'
    default: return 'danger'
  }
}

export function incidentImpactLabel(impact?: string): string {
  switch (impact) {
    case 'none': return 'None'
    case 'major': return 'Major'
    case 'critical': return 'Critical'
    default: return 'Minor'
  }
}

export function incidentImpactTone(impact?: string): BadgeTone {
  switch (impact) {
    case 'none': return 'muted'
    case 'major':
    case 'critical': return 'danger'
    default: return 'warning'
  }
}

export function maintenanceStatusLabel(status?: string): string {
  switch (status) {
    case 'in_progress': return 'In Progress'
    case 'completed': return 'Completed'
    case 'cancelled': return 'Cancelled'
    default: return 'Scheduled'
  }
}

export function maintenanceStatusTone(status?: string): BadgeTone {
  switch (status) {
    case 'in_progress': return 'warning'
    case 'completed': return 'success'
    case 'cancelled': return 'muted'
    default: return 'muted'
  }
}

export function formatDuration(minutes?: number): string {
  if (!minutes || minutes <= 0) return '< 1m'
  const hrs = Math.floor(minutes / 60)
  const mins = minutes % 60
  if (hrs === 0) return `${mins}m`
  if (mins === 0) return `${hrs}h`
  return `${hrs}h ${mins}m`
}

export function build90DayStrip(samples: readonly DailyUptime[], days = 90, refDate = new Date()): UptimeBarSlot[] {
  const byDay = new Map<string, DailyUptime>()
  for (const s of samples) byDay.set(s.day, s)
  const end = new Date(Date.UTC(refDate.getUTCFullYear(), refDate.getUTCMonth(), refDate.getUTCDate()))
  const slots: UptimeBarSlot[] = []
  for (let i = days - 1; i >= 0; i--) {
    const d = new Date(end.getTime() - i * 86_400_000)
    const key = d.toISOString().slice(0, 10)
    const sample = byDay.get(key)
    if (!sample) {
      slots.push({ day: key, uptimePct: null, downtimeMinutes: 0, incidentsCount: 0, tone: 'empty' })
    } else if (sample.uptimePct < 98) {
      slots.push({
        day: key,
        uptimePct: sample.uptimePct,
        downtimeMinutes: sample.downtimeMinutes,
        incidentsCount: sample.incidentsCount,
        tone: 'outage',
      })
    } else if (sample.uptimePct < 99.9) {
      slots.push({
        day: key,
        uptimePct: sample.uptimePct,
        downtimeMinutes: sample.downtimeMinutes,
        incidentsCount: sample.incidentsCount,
        tone: 'degraded',
      })
    } else {
      slots.push({
        day: key,
        uptimePct: sample.uptimePct,
        downtimeMinutes: sample.downtimeMinutes,
        incidentsCount: sample.incidentsCount,
        tone: 'operational',
      })
    }
  }
  return slots
}

export function slugifyName(input: string, fallback = 'item'): string {
  const s = input.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 48).replace(/-+$/g, '')
  return s || fallback
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function newServiceComponent(input: {
  name: string
  displayName: string
  group: string
  description?: string
  status?: ComponentStatus
  displayOrder?: number
}): ServiceComponent {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ServiceComponent',
    metadata: { name: input.name },
    spec: {
      displayName: input.displayName,
      group: input.group || 'Core Services',
      description: input.description || '',
      status: input.status || 'operational',
      displayOrder: input.displayOrder ?? 0,
    },
  }
}

export function newStatusIncident(input: {
  name: string
  title: string
  impact: IncidentImpact
  status?: IncidentStatus
  affectedComponents?: string[]
  startedAt?: string
}): StatusIncident {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'StatusIncident',
    metadata: { name: input.name },
    spec: {
      title: input.title,
      impact: input.impact,
      status: input.status || 'investigating',
      affectedComponents: input.affectedComponents || [],
      startedAt: input.startedAt || new Date().toISOString().replace(/\.\d{3}Z$/, 'Z'),
    },
  }
}

export function newMaintenanceWindow(input: {
  name: string
  title: string
  description?: string
  affectedComponents?: string[]
  scheduledStart: string
  scheduledEnd: string
  status?: MaintenanceStatus
}): MaintenanceWindow {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'MaintenanceWindow',
    metadata: { name: input.name },
    spec: {
      title: input.title,
      description: input.description || '',
      affectedComponents: input.affectedComponents || [],
      scheduledStart: input.scheduledStart,
      scheduledEnd: input.scheduledEnd,
      status: input.status || 'scheduled',
    },
  }
}
