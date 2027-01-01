import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'approvals.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const approvalPolicies: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'approvalpolicies' }
export const approvalRequests: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'approvalrequests' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const inboxEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'inbox' }
export const auditEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'audit' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const ANNOTATION_AUDIT_DOC = 'approvals.samples.railgrid.ai/audit-doc'
export const ANNOTATION_AUDIT_DOC_TITLE = 'approvals.samples.railgrid.ai/audit-doc-title'
export const ANNOTATION_AUDIT_DOC_LIBRARY = 'approvals.samples.railgrid.ai/audit-doc-library'
export const ANNOTATION_FACTORY_WORKITEM = 'approvals.samples.railgrid.ai/factory-workitem'
export const ANNOTATION_FACTORY_PIPELINE = 'approvals.samples.railgrid.ai/factory-pipeline'

export const BUILD_NAME = 'approvals'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type ApprovalCategory = 'purchase' | 'access' | 'security' | 'legal' | 'headcount'
export type ApprovalPriority = 'low' | 'normal' | 'high' | 'urgent'
export type ApprovalState = 'pending' | 'approved' | 'rejected' | 'cancelled'
export type DecisionType = 'approved' | 'rejected' | 'escalated' | 'cancelled' | 'commented'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface PolicyStage {
  key: string
  label: string
  approvers: string[]
  quorum: number
}

export interface ApprovalPolicy extends KubeObject {
  spec?: {
    displayName: string
    description?: string
    category: ApprovalCategory
    minAmountCents?: number
    slaHours: number
    stages: PolicyStage[]
    tags?: string[]
  }
  status?: {
    requestCount?: number
    pendingCount?: number
    breachedCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface ApprovalRequest extends KubeObject {
  spec?: {
    title: string
    description?: string
    category: ApprovalCategory
    policyRef: string
    requester: string
    team?: string
    amountCents?: number
    currency?: string
    priority?: ApprovalPriority
    state?: ApprovalState
    currentStageIndex?: number
    submittedAt?: string
    dueAt?: string
    resolvedAt?: string
    justification?: string
  }
  status?: {
    stageCount?: number
    approvalsInStage?: number
    requiredInStage?: number
    decisionCount?: number
    slaBreached?: boolean
    escalated?: boolean
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Decision {
  id: string
  requestUid: string
  requestName: string
  stageKey: string
  stageLabel: string
  actor: string
  decision: DecisionType
  comment: string
  createdAt: string
}

export interface StageEvaluation {
  stageKey: string
  stageLabel: string
  approvals: number
  required: number
  approvedBy: string[]
  rejectedBy?: string
  quorumReached: boolean
  rejected: boolean
}

export interface InboxItem {
  name: string
  uid: string
  title: string
  description?: string
  category: ApprovalCategory
  policyRef: string
  policyDisplayName?: string
  requester: string
  team?: string
  amountCents: number
  currency: string
  priority: ApprovalPriority
  state: ApprovalState
  currentStageIndex: number
  stageKey?: string
  stageLabel?: string
  stageCount: number
  approvalsInStage: number
  requiredInStage: number
  stageApprovers?: string[]
  decisionCount: number
  slaBreached: boolean
  escalated: boolean
  submittedAt?: string
  dueAt?: string
  resolvedAt?: string
}

export interface CategoryBreakdown {
  category: ApprovalCategory
  count: number
  pendingCount: number
  approvedCents: number
  avgHours: number
  avgSLAHours: number
  resolvedCount: number
}

export interface SLABucket {
  label: string
  resolvedCount: number
  pendingCount: number
  breachedCount: number
}

export interface PolicySummary {
  name: string
  displayName: string
  category: ApprovalCategory
  slaHours: number
  stageCount: number
  requestCount: number
  pendingCount: number
  breachedCount: number
}

export interface Overview {
  pendingCount: number
  breachedCount: number
  approvedCount: number
  rejectedCount: number
  cancelledCount: number
  totalRequests: number
  approvedValueCents: number
  avgTurnaroundHours: number
  slaMetCount: number
  slaMissedCount: number
  slaMetRatePct: number
  escalatedCount: number
  decisionTotal: number
  slaBuckets: SLABucket[]
  categories: CategoryBreakdown[]
  policies: PolicySummary[]
  recentRequests: InboxItem[]
}

export interface WorksuiteLibrarySummary {
  name: string
  displayName?: string
}

export interface WorksuiteDocumentSummary {
  name: string
  title?: string
  library?: string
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

export interface CodeRepoSummary {
  name: string
  repoName?: string
  owner?: string
  defaultBranch?: string
  htmlURL?: string
}

export interface CodePRSummary {
  name: string
  title?: string
  state?: string
  repositoryRef?: string
  author?: string
  htmlURL?: string
}

export interface AgentSummary {
  name: string
  displayName?: string
  description?: string
}

export interface IntegrationsResponse {
  worksuite: {
    available: boolean
    reason?: string
    libraryCount: number
    documentCount: number
    libraries: WorksuiteLibrarySummary[]
    documents: WorksuiteDocumentSummary[]
  }
  factory: {
    available: boolean
    reason?: string
    pipelineCount: number
    workItemCount: number
    pipelines: FactoryPipelineSummary[]
    workItems: FactoryWorkItemSummary[]
  }
  code: {
    available: boolean
    reason?: string
    repoCount: number
    prCount: number
    repositories: CodeRepoSummary[]
    pullRequests: CodePRSummary[]
  }
  agents: {
    available: boolean
    reason?: string
    agentCount: number
    runCount: number
    agents: AgentSummary[]
  }
}

export interface PublishAuditDocInput {
  library?: string
  title?: string
  executiveSummary?: string
  followUpNotes?: string
}

export interface PublishAuditDocResult {
  available: boolean
  reason?: string
  document?: string
  title: string
  library: string
  previewMarkdown: string
  request?: ApprovalRequest
}

export interface CreateFollowupWorkItemInput {
  pipelineRef?: string
  title?: string
  notes?: string
  acceptanceCriteria?: string[]
}

export interface CreateFollowupWorkItemResult {
  available: boolean
  created: boolean
  schemaLag?: boolean
  reason?: string
  remediation?: string
  workItem?: string
  pipelineRef?: string
  state: string
  title: string
  acceptanceCriteria?: string[]
  manifestYAML?: string
  manifestJSON?: string
  request?: ApprovalRequest
}

export const CATEGORY_OPTIONS: ReadonlyArray<{ value: ApprovalCategory; label: string }> = [
  { value: 'purchase', label: 'Purchase' },
  { value: 'access', label: 'Access' },
  { value: 'security', label: 'Security' },
  { value: 'legal', label: 'Legal' },
  { value: 'headcount', label: 'Headcount' },
]

export const PRIORITY_OPTIONS: ReadonlyArray<{ value: ApprovalPriority; label: string }> = [
  { value: 'low', label: 'Low' },
  { value: 'normal', label: 'Normal' },
  { value: 'high', label: 'High' },
  { value: 'urgent', label: 'Urgent' },
]

export const STATE_OPTIONS: ReadonlyArray<{ value: ApprovalState; label: string }> = [
  { value: 'pending', label: 'Pending' },
  { value: 'approved', label: 'Approved' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'cancelled', label: 'Cancelled' },
]

export const CURRENCY_OPTIONS: ReadonlyArray<{ value: string; label: string }> = [
  { value: 'USD', label: 'USD ($)' },
  { value: 'EUR', label: 'EUR (€)' },
  { value: 'GBP', label: 'GBP (£)' },
  { value: 'JPY', label: 'JPY (¥)' },
  { value: 'CAD', label: 'CAD' },
]

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function slugifyName(input: string): string {
  return input
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48)
}

export function pluralize(count: number, singular: string, plural?: string): string {
  const form = count === 1 ? singular : (plural ?? `${singular}s`)
  return `${count} ${form}`
}

export function formatCents(cents: number, currency = 'USD'): string {
  const code = (currency || 'USD').toUpperCase().trim()
  const safe = Math.trunc(Number.isFinite(cents) ? cents : 0)
  const neg = safe < 0
  const abs = Math.abs(safe)
  const sign = neg ? '-' : ''
  if (code === 'JPY') {
    return `${sign}¥${abs.toLocaleString('en-US')}`
  }
  const whole = Math.floor(abs / 100).toLocaleString('en-US')
  const frac = String(abs % 100).padStart(2, '0')
  if (code === 'USD') return `${sign}$${whole}.${frac}`
  if (code === 'EUR') return `${sign}€${whole}.${frac}`
  if (code === 'GBP') return `${sign}£${whole}.${frac}`
  return `${sign}${whole}.${frac} ${code}`
}

export function formatCategory(category: string | undefined): string {
  switch (category) {
    case 'purchase': return 'Purchase'
    case 'access': return 'Access'
    case 'security': return 'Security'
    case 'legal': return 'Legal'
    case 'headcount': return 'Headcount'
    default: return category || '—'
  }
}

export function formatStateLabel(state: string | undefined): string {
  switch (state) {
    case 'approved': return 'Approved'
    case 'rejected': return 'Rejected'
    case 'cancelled': return 'Cancelled'
    default: return 'Pending'
  }
}

export function formatPriorityLabel(priority: string | undefined): string {
  switch (priority) {
    case 'urgent': return 'Urgent'
    case 'high': return 'High'
    case 'low': return 'Low'
    default: return 'Normal'
  }
}

export function stateTone(state: string | undefined): 'success' | 'warning' | 'danger' | 'muted' {
  switch (state) {
    case 'approved': return 'success'
    case 'rejected': return 'danger'
    case 'cancelled': return 'muted'
    default: return 'warning'
  }
}

export function priorityTone(priority: string | undefined): 'success' | 'warning' | 'danger' | 'muted' {
  switch (priority) {
    case 'urgent': return 'danger'
    case 'high': return 'warning'
    case 'low': return 'muted'
    default: return 'muted'
  }
}

export function stageProgressLabel(item: Pick<InboxItem, 'state' | 'currentStageIndex' | 'stageCount' | 'approvalsInStage' | 'requiredInStage'>): string {
  const total = Math.max(item.stageCount || 0, 1)
  if (item.state === 'approved') {
    return `Completed (${pluralize(total, 'stage')})`
  }
  if (item.state === 'rejected') {
    return `Stopped at stage ${Math.min((item.currentStageIndex ?? 0) + 1, total)}/${total}`
  }
  if (item.state === 'cancelled') {
    return `Cancelled at stage ${Math.min((item.currentStageIndex ?? 0) + 1, total)}/${total}`
  }
  const stageNum = Math.min((item.currentStageIndex ?? 0) + 1, total)
  const req = Math.max(item.requiredInStage || 1, 1)
  const app = Math.max(item.approvalsInStage || 0, 0)
  return `Stage ${stageNum}/${total} · ${app}/${req} ${req === 1 ? 'vote' : 'votes'}`
}

export function formatSLA(state: string | undefined, dueAt: string | undefined, nowMs = Date.now()): { label: string; breached: boolean; tone: 'danger' | 'warning' | 'success' | 'muted' } {
  if (state && state !== 'pending') {
    return { label: state === 'approved' ? 'Met' : 'Closed', breached: false, tone: state === 'approved' ? 'success' : 'muted' }
  }
  if (!dueAt) {
    return { label: 'No SLA', breached: false, tone: 'muted' }
  }
  const dueMs = Date.parse(dueAt)
  if (Number.isNaN(dueMs)) {
    return { label: 'No SLA', breached: false, tone: 'muted' }
  }
  const diffMs = dueMs - nowMs
  if (diffMs < 0) {
    const overdueHours = Math.max(1, Math.round(Math.abs(diffMs) / 3600000))
    if (overdueHours >= 48) {
      return { label: `Breached (${Math.round(overdueHours / 24)}d)`, breached: true, tone: 'danger' }
    }
    return { label: `Breached (${overdueHours}h)`, breached: true, tone: 'danger' }
  }
  const leftHours = Math.floor(diffMs / 3600000)
  const leftMinutes = Math.max(1, Math.floor((diffMs % 3600000) / 60000))
  if (leftHours >= 48) {
    return { label: `Due in ${Math.round(leftHours / 24)}d`, breached: false, tone: 'muted' }
  }
  if (leftHours >= 1) {
    return { label: `Due in ${leftHours}h`, breached: false, tone: leftHours <= 6 ? 'warning' : 'muted' }
  }
  return { label: `Due in ${leftMinutes}m`, breached: false, tone: 'warning' }
}

export function parseApprovers(text: string): string[] {
  return [...new Set(text.split(/[\n,]/).map(s => s.trim()).filter(Boolean))]
}

export function makePolicyObject(name: string, spec: NonNullable<ApprovalPolicy['spec']>): ApprovalPolicy {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ApprovalPolicy',
    metadata: { name },
    spec,
  }
}

export function makeRequestObject(name: string, spec: NonNullable<ApprovalRequest['spec']>): ApprovalRequest {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ApprovalRequest',
    metadata: { name },
    spec: {
      ...spec,
      currency: spec.currency || 'USD',
      priority: spec.priority || 'normal',
      state: spec.state || 'pending',
      currentStageIndex: spec.currentStageIndex ?? 0,
    },
  }
}
