import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'okrs.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const cyclesRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'cycles' }
export const objectivesRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'objectives' }
export const keyResultsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'keyresults' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const alignmentEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'alignment' }
export const checkinsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'checkins' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const BUILD_NAME = 'okrs'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type CycleState = 'planning' | 'active' | 'closed'
export type ObjectiveLevel = 'company' | 'department' | 'team'
export type ObjectiveState = 'on_track' | 'at_risk' | 'behind' | 'completed' | 'cancelled'
export type MetricType = 'number' | 'percent' | 'currency_cents' | 'boolean'
export type Confidence = 'high' | 'medium' | 'low'
export type KRStatus = 'on_track' | 'at_risk' | 'behind' | 'completed'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface Cycle extends KubeObject {
  spec?: {
    displayName?: string
    startsAt?: string
    endsAt?: string
    state?: CycleState
    description?: string
  }
  status?: {
    objectiveCount?: number
    keyResultCount?: number
    avgProgressPct?: number
    atRiskCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Objective extends KubeObject {
  spec?: {
    title?: string
    description?: string
    cycleRef?: string
    parentObjectiveRef?: string
    owner?: string
    team?: string
    level?: ObjectiveLevel
    state?: ObjectiveState
  }
  status?: {
    keyResultCount?: number
    progressPct?: number
    confidence?: Confidence
    lastCheckinAt?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface KeyResult extends KubeObject {
  spec?: {
    title?: string
    objectiveRef?: string
    cycleRef?: string
    owner?: string
    metricType?: MetricType
    startValue?: number
    targetValue?: number
    currentValue?: number
    weight?: number
    confidence?: Confidence
    notes?: string
  }
  status?: {
    progressPct?: number
    status?: KRStatus
    checkinCount?: number
    lastCheckinAt?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Checkin {
  id: string
  krUid: string
  krName: string
  objectiveUid: string
  objectiveName: string
  author: string
  previousValue: number
  newValue: number
  progressPct: number
  confidence: Confidence
  note: string
  createdAt: string
}

export interface CycleBrief {
  name: string
  displayName: string
  startsAt: string
  endsAt: string
  state: CycleState
  description?: string
  elapsedPct: number
  objectiveCount: number
  keyResultCount: number
  avgProgressPct: number
  atRiskCount: number
}

export interface TeamSummary {
  team: string
  objectiveCount: number
  keyResultCount: number
  avgProgressPct: number
  atRiskCount: number
}

export interface IntegrationResource {
  name: string
  title?: string
}

export interface IntegrationStatus {
  available: boolean
  group: string
  count: number
  extra?: Record<string, number>
  items?: IntegrationResource[]
  libraries?: string[]
  reason?: string
}

export interface IntegrationsResponse {
  worksuite: IntegrationStatus
  planner: IntegrationStatus
  code: IntegrationStatus
  agents: IntegrationStatus
}

export interface CreatedDocRef {
  name: string
  title: string
  uid?: string
}

export interface WorksuiteDocResult {
  available: boolean
  library: string
  document?: CreatedDocRef
  title: string
  markdown: string
  previewMarkdown: string
  reason?: string
}

export interface ConfidenceDistribution {
  high: number
  medium: number
  low: number
  total: number
}

export interface StatusDistribution {
  on_track: number
  at_risk: number
  behind: number
  completed: number
  total: number
}

export interface PacePoint {
  label: string
  date: string
  elapsedPct: number
  expectedPct: number
  actualPct: number
}

export interface OverviewData {
  activeCycle: CycleBrief | null
  activeCycleProgressPct: number
  elapsedPct: number
  objectiveCount: number
  activeObjectiveCount: number
  keyResultCount: number
  atRiskCount: number
  checkinsLast7d: number
  confidenceDistribution?: ConfidenceDistribution
  statusDistribution?: StatusDistribution
  paceTrajectory?: PacePoint[]
  teamBreakdown: TeamSummary[]
  cycles: CycleBrief[]
}

export interface KeyResultSummary {
  name: string
  uid: string
  title: string
  objectiveRef: string
  cycleRef: string
  owner: string
  metricType: MetricType
  startValue: number
  targetValue: number
  currentValue: number
  weight: number
  confidence: Confidence
  progressPct: number
  status: KRStatus
  checkinCount: number
  lastCheckinAt?: string
}

export interface AlignmentNode {
  name: string
  uid: string
  title: string
  description?: string
  cycleRef: string
  parentObjectiveRef?: string
  owner: string
  team: string
  level: ObjectiveLevel
  state: ObjectiveState
  progressPct: number
  confidence: Confidence
  keyResultCount: number
  lastCheckinAt?: string
  keyResults: KeyResultSummary[]
  children: AlignmentNode[]
  cycleBreak?: boolean
}

export interface AlignmentData {
  cycle: string
  elapsedPct: number
  cycles: CycleBrief[]
  tree: AlignmentNode[]
  confidenceDistribution?: ConfidenceDistribution
  statusDistribution?: StatusDistribution
  paceTrajectory?: PacePoint[]
  summary: {
    objectiveCount: number
    keyResultCount: number
  }
}

export function pluralize(count: number, singular: string, plural?: string): string {
  return count === 1 ? singular : (plural ?? `${singular}s`)
}

export function slugify(text: string): string {
  return text
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48) || 'item'
}

export function formatMetric(metricType: MetricType | undefined, value: number | undefined): string {
  const v = value ?? 0
  switch (metricType) {
    case 'percent':
      return `${v}%`
    case 'currency_cents': {
      const neg = v < 0
      const abs = Math.abs(v)
      const dollars = Math.floor(abs / 100)
      const cents = String(abs % 100).padStart(2, '0')
      const formatted = dollars.toLocaleString('en-US')
      return neg ? `-$${formatted}.${cents}` : `$${formatted}.${cents}`
    }
    case 'boolean':
      return v !== 0 ? 'Done' : 'Open'
    default:
      return v.toLocaleString('en-US')
  }
}

export function formatStateLabel(state: string | undefined): string {
  switch (state) {
    case 'on_track':
      return 'On track'
    case 'at_risk':
      return 'At risk'
    case 'behind':
      return 'Behind'
    case 'completed':
      return 'Completed'
    case 'cancelled':
      return 'Cancelled'
    case 'planning':
      return 'Planning'
    case 'active':
      return 'Active'
    case 'closed':
      return 'Closed'
    default:
      return state || 'Unknown'
  }
}

export function statusTone(state: string | undefined): 'success' | 'warning' | 'danger' | 'neutral' | 'accent' {
  switch (state) {
    case 'completed':
      return 'success'
    case 'on_track':
    case 'active':
      return 'success'
    case 'at_risk':
      return 'warning'
    case 'behind':
      return 'danger'
    case 'planning':
      return 'accent'
    default:
      return 'neutral'
  }
}

export function confidenceTone(conf: string | undefined): 'success' | 'warning' | 'danger' {
  switch (conf) {
    case 'high':
      return 'success'
    case 'low':
      return 'danger'
    default:
      return 'warning'
  }
}

export function relativeTime(iso: string | undefined): string {
  if (!iso) return 'Never'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return 'Never'
  const diffMs = Date.now() - date.getTime()
  const mins = Math.floor(diffMs / 60000)
  if (mins < 1) return 'Just now'
  if (mins < 60) return `${mins}m ago`
  const hrs = Math.floor(mins / 60)
  if (hrs < 24) return `${hrs}h ago`
  const days = Math.floor(hrs / 24)
  if (days < 30) return `${days}d ago`
  return date.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' })
}

export function computeLocalProgress(metricType: MetricType, start: number, target: number, current: number): number {
  if (metricType === 'boolean') {
    if (target === start) return current === target ? 100 : 0
    return target > start ? (current >= target ? 100 : 0) : (current <= target ? 100 : 0)
  }
  if (start === target) return current === target ? 100 : 0
  if (target > start) {
    if (current <= start) return 0
    if (current >= target) return 100
    return Math.round(((current - start) / (target - start)) * 100)
  }
  if (current >= start) return 0
  if (current <= target) return 100
  return Math.round(((start - current) / (start - target)) * 100)
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
