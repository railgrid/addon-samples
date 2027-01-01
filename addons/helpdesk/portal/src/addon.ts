import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'helpdesk.samples.railgrid.ai'
export const VERSION = 'v1alpha1'
export const BUILD_NAME = 'helpdesk'

export const supportQueues: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'supportqueues' }
export const tickets: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'tickets' }
export const replyMacros: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'replymacros' }

export const inboxEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'inbox' }
export const messagesEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'messages' }
export const metricsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'metrics' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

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

export type TicketPriority = 'low' | 'normal' | 'high' | 'urgent'
export type TicketStatus = 'open' | 'pending' | 'resolved' | 'closed'
export type MessageVisibility = 'public' | 'internal'

export interface SupportQueueSpec {
  displayName: string
  description?: string
  defaultAssignee?: string
  routingTags?: string[]
  firstResponseSLASeconds?: number
  resolutionSLASeconds?: number
}

export interface SupportQueueStatus {
  openCount?: number
  breachedCount?: number
  avgCSAT?: string
  observedGeneration?: number
  conditions?: Condition[]
}

export interface SupportQueue extends KubeObject {
  spec?: SupportQueueSpec
  status?: SupportQueueStatus
}

export interface TicketSpec {
  queueRef: string
  subject: string
  description?: string
  requesterEmail: string
  requesterName?: string
  priority?: TicketPriority
  status?: TicketStatus
  assignee?: string
  tags?: string[]
  csatRating?: number
  csatComment?: string
}

export interface TicketStatusBlock {
  firstResponseAt?: string
  resolvedAt?: string
  firstResponseDueAt?: string
  resolutionDueAt?: string
  slaBreached?: boolean
  messageCount?: number
  lastMessageAt?: string
  observedGeneration?: number
  conditions?: Condition[]
}

export interface Ticket extends KubeObject {
  spec?: TicketSpec
  status?: TicketStatusBlock
}

export interface ReplyMacroSpec {
  title: string
  body: string
  queueRef?: string
  setStatus?: TicketStatus
  tags?: string[]
}

export interface ReplyMacroStatus {
  observedGeneration?: number
  conditions?: Condition[]
}

export interface ReplyMacro extends KubeObject {
  spec?: ReplyMacroSpec
  status?: ReplyMacroStatus
}

export interface TicketMessage {
  workspace?: string
  ticketUID: string
  ticketName: string
  id: string
  author: string
  visibility: MessageVisibility
  body: string
  macroRef?: string
  createdAt: string
}

export interface InboxItem {
  name: string
  uid: string
  queueRef: string
  subject: string
  description?: string
  requesterEmail: string
  requesterName?: string
  priority: TicketPriority
  status: TicketStatus
  assignee?: string
  tags?: string[]
  csatRating?: number
  csatComment?: string
  firstResponseAt?: string
  resolvedAt?: string
  firstResponseDueAt?: string
  resolutionDueAt?: string
  slaBreached: boolean
  messageCount: number
  lastMessageAt?: string
  createdAt: string
  factoryWorkItem?: string
  factoryPipeline?: string
  worksuiteDoc?: string
  worksuiteDocTitle?: string
  plannerIssue?: string
  plannerBoard?: string
  plannerIssueURL?: string
}

export interface InboxSummary {
  items: InboxItem[]
  total: number
}

export interface QueueMetrics {
  queueName: string
  displayName: string
  totalCount: number
  openCount: number
  breachedCount: number
  ratedCount: number
  avgCSAT: number
}

export interface Metrics {
  totalTickets: number
  openTickets: number
  pendingTickets: number
  resolvedTickets: number
  closedTickets: number
  breachedTickets: number
  slaBreachRate: number
  avgFirstResponseSeconds: number
  avgResolutionSeconds: number
  ratedTickets: number
  avgCSAT: number
  byPriority: Record<string, number>
  byQueue: QueueMetrics[]
}

// Platform integration summaries (GET /integrations)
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

export interface PlannerBoardSummary {
  name: string
  displayName?: string
  ready: boolean
}

export interface PlannerIssueSummary {
  name: string
  board?: string
  key?: string
  title?: string
  statusCategory?: string
  url?: string
}

export interface PlannerIntegrationStatus {
  available: boolean
  reason?: string
  boardCount: number
  issueCount: number
  boards: PlannerBoardSummary[]
  issues: PlannerIssueSummary[]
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
  factory: FactoryIntegrationStatus
  planner: PlannerIntegrationStatus
  worksuite: WorksuiteIntegrationStatus
  code: CodeIntegrationStatus
  agents: AgentsIntegrationStatus
}

export interface EscalateFactoryInput {
  pipelineRef?: string
  title?: string
  reproductionSteps?: string
  acceptanceCriteria?: string[]
  priority?: number
}

export interface EscalateFactoryResult {
  workItem: string
  pipeline: string
  state: string
  title: string
  ticket: InboxItem
}

export interface PublishKBDocInput {
  library?: string
  title?: string
  rootCause?: string
  resolution?: string
  includeInternalNotes?: boolean
}

export interface PublishKBDocResult {
  available: boolean
  reason?: string
  document?: string
  title: string
  library: string
  previewMarkdown?: string
  ticket: InboxItem
}

export interface LinkPlannerInput {
  issue: string
  board?: string
  comment?: string
  addComment?: boolean
}

export interface LinkPlannerResult {
  issue: string
  issueKey?: string
  board?: string
  url?: string
  commentPosted: boolean
  commentNote?: string
  ticket: InboxItem
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function slugifyName(input: string, fallback = 'item'): string {
  const cleaned = input
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 56)
    .replace(/-+$/, '')
  return cleaned || fallback
}

export function parseTags(text: string): string[] {
  return [...new Set(text.split(/[\n,]/).map(t => t.trim()).filter(Boolean))]
}

export function formatDuration(seconds: number | undefined | null): string {
  if (seconds === undefined || seconds === null || !Number.isFinite(seconds) || seconds <= 0) return '—'
  const rounded = Math.round(seconds)
  if (rounded < 60) return `${rounded}s`
  const minutes = Math.floor(rounded / 60)
  if (minutes < 60) return `${minutes}m`
  const hours = Math.floor(minutes / 60)
  const remMinutes = minutes % 60
  if (hours < 24) return remMinutes > 0 ? `${hours}h ${remMinutes}m` : `${hours}h`
  const days = Math.floor(hours / 24)
  const remHours = hours % 24
  return remHours > 0 ? `${days}d ${remHours}h` : `${days}d`
}

export function formatSLACountdown(dueAt: string | undefined, now = new Date()): string {
  if (!dueAt) return '—'
  const targetMs = Date.parse(dueAt)
  if (Number.isNaN(targetMs)) return '—'
  const diffSeconds = Math.round((targetMs - now.getTime()) / 1000)
  if (diffSeconds < 0) return `Overdue ${formatDuration(Math.abs(diffSeconds))}`
  if (diffSeconds === 0) return 'Due now'
  return `Due in ${formatDuration(diffSeconds)}`
}

export function formatCompactCountdown(dueAt: string | undefined, now = new Date()): string {
  if (!dueAt) return '—'
  const targetMs = Date.parse(dueAt)
  if (Number.isNaN(targetMs)) return '—'
  const diffSeconds = Math.round((targetMs - now.getTime()) / 1000)
  if (diffSeconds < 0) return `-${formatDuration(Math.abs(diffSeconds))}`
  if (diffSeconds === 0) return 'Now'
  return formatDuration(diffSeconds)
}

export type SLAUrgency = 'breached' | 'risk' | 'ok' | 'met'

export function ticketSLAUrgency(
  item: Pick<InboxItem, 'status' | 'slaBreached' | 'firstResponseAt' | 'firstResponseDueAt' | 'resolutionDueAt'>,
  now = new Date(),
  riskWindowSeconds = 1800,
): SLAUrgency {
  if (item.slaBreached) return 'breached'
  if (item.status === 'resolved' || item.status === 'closed') return 'met'
  const target = !item.firstResponseAt ? item.firstResponseDueAt : item.resolutionDueAt
  if (!target) return 'ok'
  const ms = Date.parse(target)
  if (Number.isNaN(ms)) return 'ok'
  const remainingSec = (ms - now.getTime()) / 1000
  if (remainingSec < 0) return 'breached'
  if (remainingSec <= riskWindowSeconds) return 'risk'
  return 'ok'
}

export function ticketActiveDueAt(
  item: Pick<InboxItem, 'firstResponseAt' | 'firstResponseDueAt' | 'resolutionDueAt'>,
): { label: string; dueAt?: string } {
  if (!item.firstResponseAt && item.firstResponseDueAt) {
    return { label: 'FRT', dueAt: item.firstResponseDueAt }
  }
  return { label: 'RES', dueAt: item.resolutionDueAt }
}

export function formatRelativeTime(iso: string | undefined, now = new Date()): string {
  if (!iso) return '—'
  const ts = Date.parse(iso)
  if (Number.isNaN(ts)) return '—'
  const diffSec = Math.max(0, Math.round((now.getTime() - ts) / 1000))
  if (diffSec < 60) return 'now'
  const mins = Math.floor(diffSec / 60)
  if (mins < 60) return `${mins}m`
  const hrs = Math.floor(mins / 60)
  if (hrs < 24) return `${hrs}h`
  const days = Math.floor(hrs / 24)
  return `${days}d`
}

export function initialsFor(name?: string, email?: string): string {
  const src = (name || email || '?').trim()
  const parts = src.split(/[\s.@_-]+/).filter(Boolean)
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase()
  return src.slice(0, 2).toUpperCase()
}

export function extractEmailDomain(email?: string): string {
  if (!email) return ''
  const idx = email.indexOf('@')
  if (idx < 0) return ''
  return email.slice(idx + 1).trim().toLowerCase()
}

export function formatCurrencyCompact(value: number | undefined): string {
  if (value === undefined || !Number.isFinite(value) || value <= 0) return '—'
  if (value >= 1_000_000) return `$${(value / 1_000_000).toFixed(1)}M`
  if (value >= 1_000) return `$${Math.round(value / 1_000)}k`
  return `$${Math.round(value)}`
}

export type BadgeTone = 'success' | 'warning' | 'danger' | 'muted'

export function ticketStatusLabel(status?: string): string {
  switch ((status ?? '').toLowerCase()) {
    case 'open': return 'Open'
    case 'pending': return 'Pending'
    case 'resolved': return 'Resolved'
    case 'closed': return 'Closed'
    default: return status || 'Open'
  }
}

export function ticketStatusTone(status?: string): BadgeTone {
  switch ((status ?? '').toLowerCase()) {
    case 'open': return 'warning'
    case 'pending': return 'muted'
    case 'resolved': return 'success'
    case 'closed': return 'muted'
    default: return 'muted'
  }
}

export function ticketPriorityLabel(priority?: string): string {
  switch ((priority ?? '').toLowerCase()) {
    case 'urgent': return 'Urgent'
    case 'high': return 'High'
    case 'normal': return 'Normal'
    case 'low': return 'Low'
    default: return priority || 'Normal'
  }
}

export function ticketPriorityTone(priority?: string): BadgeTone {
  switch ((priority ?? '').toLowerCase()) {
    case 'urgent': return 'danger'
    case 'high': return 'warning'
    case 'normal': return 'muted'
    case 'low': return 'success'
    default: return 'muted'
  }
}

export function slaLabel(breached?: boolean, status?: string): string {
  if (breached) return 'SLA Breached'
  if (status === 'resolved' || status === 'closed') return 'SLA Met'
  return 'On Track'
}

export function slaTone(breached?: boolean, status?: string): BadgeTone {
  if (breached) return 'danger'
  if (status === 'resolved' || status === 'closed') return 'success'
  return 'success'
}

export function resourceStatus(obj: {
  metadata: { generation?: number; deletionTimestamp?: string }
  status?: { observedGeneration?: number; conditions?: Condition[] }
}): 'Ready' | 'Pending' | 'Failed' | 'Deleting' {
  if (obj.metadata.deletionTimestamp) return 'Deleting'
  const ready = obj.status?.conditions?.find(c => c.type === 'Ready')
  const current = (obj.status?.observedGeneration ?? 0) >= (obj.metadata.generation ?? 0)
  if (ready?.status === 'True' && current) return 'Ready'
  return ready?.status === 'False' ? 'Failed' : 'Pending'
}

export function newSupportQueue(name: string, spec: SupportQueueSpec): SupportQueue {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'SupportQueue',
    metadata: { name },
    spec,
  }
}

export function newTicket(name: string, spec: TicketSpec): Ticket {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Ticket',
    metadata: { name },
    spec,
  }
}

export function newReplyMacro(name: string, spec: ReplyMacroSpec): ReplyMacro {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ReplyMacro',
    metadata: { name },
    spec,
  }
}
