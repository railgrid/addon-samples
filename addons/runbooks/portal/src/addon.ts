// Runbooks add-on API schema, resource refs, types, and formatting helpers.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'runbooks.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const runbooksRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'runbooks' }
export const executionsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'runbookexecutions' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const executionDetailEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'execution-detail' }
export const historyEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'history' }
export const exportEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'export' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const ANNOTATION_TARGET_KIND = 'runbooks.samples.railgrid.ai/target-kind'
export const ANNOTATION_TARGET_NAME = 'runbooks.samples.railgrid.ai/target-name'
export const ANNOTATION_TARGET_LABEL = 'runbooks.samples.railgrid.ai/target-label'
export const ANNOTATION_AUDIT_DOC = 'runbooks.samples.railgrid.ai/audit-doc'
export const ANNOTATION_AUDIT_DOC_TITLE = 'runbooks.samples.railgrid.ai/audit-doc-title'
export const ANNOTATION_AUDIT_DOC_LIBRARY = 'runbooks.samples.railgrid.ai/audit-doc-library'
export const ANNOTATION_FACTORY_WORKITEM = 'runbooks.samples.railgrid.ai/factory-workitem'
export const ANNOTATION_FACTORY_PIPELINE = 'runbooks.samples.railgrid.ai/factory-pipeline'
export const ANNOTATION_FACTORY_STEP_ID = 'runbooks.samples.railgrid.ai/factory-step-id'

export const BUILD_NAME = 'runbooks'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type Severity = 'sev1' | 'sev2' | 'sev3' | 'routine'
export type Category = 'incident' | 'deployment' | 'database' | 'security' | 'maintenance'
export type Environment = 'prod' | 'staging' | 'dev'
export type ExecutionState = 'running' | 'completed' | 'failed' | 'aborted'
export type StepStatus = 'pending' | 'in_progress' | 'completed' | 'skipped' | 'failed'
export type TargetKind = 'kubernetescluster' | 'linuxserver' | 'macosserver' | 'windowsserver' | 'instance'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface RunbookStep {
  id: string
  title: string
  description?: string
  command?: string
  ownerRole?: string
  expectedMinutes?: number
  requiresApproval?: boolean
  rollbackNote?: string
}

export interface Runbook extends KubeObject {
  spec?: {
    title: string
    slug?: string
    service: string
    owner: string
    severity: Severity
    category: Category
    description?: string
    estimatedMinutes?: number
    tags?: string[]
    steps: RunbookStep[]
    active?: boolean
    version?: number
  }
  status?: {
    stepCount?: number
    executionCount?: number
    succeededCount?: number
    failedCount?: number
    successRateBps?: number
    avgDurationMinutes?: number
    lastExecutedAt?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface RunbookExecution extends KubeObject {
  spec?: {
    runbookRef: string
    title: string
    incidentRef?: string
    triggeredBy: string
    environment: Environment
    state: ExecutionState
    summary?: string
    startedAt?: string
    finishedAt?: string
    abortReason?: string
  }
  status?: {
    totalSteps?: number
    completedSteps?: number
    skippedSteps?: number
    failedSteps?: number
    pendingSteps?: number
    progressBps?: number
    durationSeconds?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface StepRun {
  id: string
  executionUid: string
  executionName: string
  runbookName: string
  stepOrder: number
  stepId: string
  title: string
  description?: string
  command?: string
  ownerRole?: string
  expectedMinutes: number
  requiresApproval: boolean
  rollbackNote?: string
  status: StepStatus
  operator?: string
  outputNote?: string
  overrideReason?: string
  startedAt?: string
  finishedAt?: string
  durationSeconds: number
}

export interface StepProgress {
  totalSteps: number
  completedSteps: number
  skippedSteps: number
  failedSteps: number
  pendingSteps: number
  inProgressSteps: number
  progressBps: number
}

export interface OverviewKPIs {
  totalRunbooks: number
  activeRunbooks: number
  runningExecutions: number
  executions30d: number
  succeeded30d: number
  failed30d: number
  successRateBps: number
  avgDurationSeconds: number
  avgDurationMinutes: number
}

export interface GroupReliability {
  key: string
  runbookCount: number
  executionCount: number
  succeededCount: number
  failedCount: number
  successRateBps: number
  avgDurationSeconds: number
}

export interface HistoryItem {
  name: string
  uid?: string
  runbookRef: string
  runbookTitle: string
  title: string
  service: string
  severity: Severity | string
  category: Category | string
  environment: Environment | string
  state: ExecutionState | string
  incidentRef?: string
  triggeredBy: string
  summary?: string
  abortReason?: string
  startedAt: string
  finishedAt?: string
  totalSteps: number
  completedSteps: number
  skippedSteps: number
  failedSteps: number
  pendingSteps: number
  progressBps: number
  durationSeconds: number
  estimatedMinutes: number
  slaVarianceSeconds: number
  slaVarianceBps: number
}

export interface RunbookSummary {
  name: string
  title: string
  service: string
  owner: string
  severity: Severity
  category: Category
  estimatedMinutes: number
  stepCount: number
  active: boolean
  version: number
  executionCount: number
  succeededCount: number
  failedCount: number
  successRateBps: number
  avgDurationMinutes: number
  lastExecutedAt?: string
  tags?: string[]
}

export interface OverviewResponse {
  kpis: OverviewKPIs
  activeExecutions: HistoryItem[]
  byService: GroupReliability[]
  byCategory: GroupReliability[]
  recentRunbooks: RunbookSummary[]
}

export interface RunbookReliability {
  name: string
  title: string
  service: string
  severity: Severity
  category: Category
  executionCount: number
  succeededCount: number
  failedCount: number
  runningCount: number
  successRateBps: number
  avgDurationSeconds: number
  avgDurationMinutes: number
  estimatedMinutes: number
  slaVarianceBps: number
  lastExecutedAt?: string
}

export interface StepBottleneck {
  runbookName: string
  stepId: string
  title: string
  totalRuns: number
  failedRuns: number
  skippedRuns: number
  avgDurationSeconds: number
  failureRateBps: number
}

export interface HistoryResponse {
  executions: HistoryItem[]
  reliability: RunbookReliability[]
  bottlenecks: StepBottleneck[]
  totalCount: number
}

export interface ExecutionDetailResponse {
  execution: RunbookExecution
  runbook?: Runbook
  steps: StepRun[]
  progress: StepProgress
  elapsedSeconds: number
  estimatedMinutes: number
  slaVarianceSeconds: number
  slaVarianceBps: number
}

export interface EdgeTargetSummary {
  name: string
  kind: Exclude<TargetKind, 'instance'>
  phase?: string
  connected: boolean
  hostname?: string
  agentVersion?: string
  lastHeartbeatTime?: string
  url?: string
}

export interface EdgesIntegrationStatus {
  available: boolean
  reason?: string
  totalCount: number
  connectedCount: number
  kubernetesCount: number
  linuxCount: number
  macosCount: number
  windowsCount: number
  targets: EdgeTargetSummary[]
}

export interface InfraInstanceSummary {
  name: string
  template?: string
  phase?: string
  networkPhase?: string
  url?: string
  ready: boolean
}

export interface InfraTemplateSummary {
  name: string
  displayName?: string
  category?: string
  version?: string
  exposure?: string
}

export interface InfrastructureIntegrationStatus {
  available: boolean
  reason?: string
  instanceCount: number
  templateCount: number
  readyCount: number
  instances: InfraInstanceSummary[]
  templates: InfraTemplateSummary[]
}

export interface CodeRepoSummary {
  name: string
  repoName?: string
  owner?: string
  defaultBranch?: string
  htmlURL?: string
}

export interface CodePRSummary {
  name: string
  repositoryRef?: string
  number?: number
  title?: string
  branch?: string
  base?: string
  phase?: string
  htmlURL?: string
  merged?: boolean
}

export interface CodeIntegrationStatus {
  available: boolean
  reason?: string
  repositoryCount: number
  pullRequestCount: number
  repositories: CodeRepoSummary[]
  pullRequests: CodePRSummary[]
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
  code: CodeIntegrationStatus
  worksuite: WorksuiteIntegrationStatus
  factory: FactoryIntegrationStatus
  agents: AgentsIntegrationStatus
}

export interface PublishAuditDocResult {
  available: boolean
  reason?: string
  document?: string
  title: string
  library: string
  previewMarkdown: string
  execution?: RunbookExecution
}

export interface AutomateStepWorkItemResult {
  available: boolean
  created: boolean
  schemaLag?: boolean
  reason?: string
  remediation?: string
  workItem?: string
  pipelineRef?: string
  state: 'Draft' | string
  title: string
  stepId: string
  stepTitle: string
  acceptanceCriteria?: string[]
  manifestYAML?: string
  manifestJSON?: string
  runbook?: Runbook
}

export function targetKindLabel(kind: string | undefined): string {
  switch (kind) {
    case 'kubernetescluster':
      return 'Kubernetes Edge'
    case 'linuxserver':
      return 'Linux Edge'
    case 'macosserver':
      return 'macOS Edge'
    case 'windowsserver':
      return 'Windows Edge'
    case 'instance':
      return 'Infra Instance'
    default:
      return kind || 'Target'
  }
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function pluralize(count: number, singular: string, plural?: string): string {
  return count === 1 ? `${count} ${singular}` : `${count} ${plural ?? `${singular}s`}`
}

export function formatBpsPercent(bps: number | undefined): string {
  const val = Math.trunc(bps ?? 0)
  const neg = val < 0
  const abs = Math.abs(val)
  const whole = Math.floor(abs / 100)
  const tenth = Math.floor((abs % 100) / 10)
  const prefix = neg ? '-' : ''
  return tenth === 0 ? `${prefix}${whole}%` : `${prefix}${whole}.${tenth}%`
}

export function formatDuration(seconds: number | undefined): string {
  const total = Math.max(0, Math.trunc(seconds ?? 0))
  if (total === 0) return '0s'
  if (total < 60) return `${total}s`
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  if (h > 0) return m > 0 ? `${h}h ${m}m` : `${h}h`
  return s > 0 && total < 600 ? `${m}m ${s}s` : `${m}m`
}

export function formatShortDate(iso: string | undefined): string {
  if (!iso) return 'Never'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return date.toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}

export function slugify(text: string): string {
  return text
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48)
}

export function severityLabel(severity: string | undefined): string {
  switch (severity) {
    case 'sev1':
      return 'SEV-1'
    case 'sev2':
      return 'SEV-2'
    case 'sev3':
      return 'SEV-3'
    case 'routine':
      return 'Routine'
    default:
      return severity || 'SEV-2'
  }
}

export function categoryLabel(category: string | undefined): string {
  switch (category) {
    case 'incident':
      return 'Incident'
    case 'deployment':
      return 'Deployment'
    case 'database':
      return 'Database'
    case 'security':
      return 'Security'
    case 'maintenance':
      return 'Maintenance'
    default:
      return category || 'Incident'
  }
}

export function stepStatusLabel(status: StepStatus | string): string {
  switch (status) {
    case 'in_progress':
      return 'In progress'
    case 'completed':
      return 'Completed'
    case 'skipped':
      return 'Skipped'
    case 'failed':
      return 'Failed'
    default:
      return 'Pending'
  }
}

export function executionStateLabel(state: ExecutionState | string): string {
  switch (state) {
    case 'running':
      return 'Running'
    case 'completed':
      return 'Completed'
    case 'failed':
      return 'Failed'
    case 'aborted':
      return 'Aborted'
    default:
      return state || 'Running'
  }
}

export function newRunbookObject(input: {
  name: string
  title: string
  service: string
  owner: string
  severity: Severity
  category: Category
  description: string
  estimatedMinutes: number
  tags: string[]
  steps: RunbookStep[]
  active: boolean
}): Runbook {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Runbook',
    metadata: { name: input.name },
    spec: {
      title: input.title,
      slug: input.name,
      service: input.service,
      owner: input.owner,
      severity: input.severity,
      category: input.category,
      description: input.description || undefined,
      estimatedMinutes: input.estimatedMinutes || 30,
      tags: input.tags.length > 0 ? input.tags : undefined,
      steps: input.steps.map((s, idx) => ({
        id: s.id.trim() || `step-${idx + 1}`,
        title: s.title.trim(),
        description: s.description?.trim() || undefined,
        command: s.command?.trim() || undefined,
        ownerRole: s.ownerRole?.trim() || undefined,
        expectedMinutes: s.expectedMinutes && s.expectedMinutes > 0 ? s.expectedMinutes : 5,
        requiresApproval: !!s.requiresApproval,
        rollbackNote: s.rollbackNote?.trim() || undefined,
      })),
      active: input.active,
      version: 1,
    },
  }
}
