import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'feedback.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const feedbackBoards: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'feedbackboards' }
export const featureRequests: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'featurerequests' }
export const changelogEntries: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'changelogentries' }

export const leaderboardEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'leaderboard' }
export const roadmapEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'roadmap' }
export const commentsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'comments' }
export const votesEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'votes' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const BUILD_NAME = 'feedback-board'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type RequestStatus = 'under-review' | 'planned' | 'in-progress' | 'shipped' | 'closed'
export type ChangelogCategory = 'feature' | 'improvement' | 'fix'
export type LeaderboardSort = 'priority' | 'votes' | 'impact' | 'newest'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface FeedbackBoard extends KubeObject {
  spec?: {
    displayName?: string
    slug?: string
    description?: string
    category?: string
    defaultStatus?: RequestStatus
  }
  status?: {
    requestCount?: number
    totalVotes?: number
    totalImpactCents?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface FeatureRequest extends KubeObject {
  spec?: {
    boardRef?: string
    title?: string
    description?: string
    status?: RequestStatus
    category?: string
    targetQuarter?: string
    authorEmail?: string
    authorName?: string
    tags?: string[]
  }
  status?: {
    voteCount?: number
    commentCount?: number
    impactARRCents?: number
    priorityScore?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface ChangelogEntry extends KubeObject {
  spec?: {
    title?: string
    summary?: string
    category?: ChangelogCategory
    publishedAt?: string
    linkedRequests?: string[]
  }
  status?: {
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface RequestSummary {
  name: string
  uid: string
  boardRef: string
  title: string
  description?: string
  status: RequestStatus
  category?: string
  targetQuarter?: string
  authorName?: string
  authorEmail?: string
  tags?: string[]
  voteCount: number
  commentCount: number
  impactARRCents: number
  priorityScore: string
  priorityValue: number
  createdAt?: string
}

export interface CategoryImpact {
  key: string
  requestCount: number
  voteCount: number
  impactARRCents: number
}

export interface LeaderboardSummary {
  totalRequests: number
  totalVotes: number
  totalImpactCents: number
  shippedCount: number
  byCategory?: CategoryImpact[]
  byStatus?: CategoryImpact[]
}

export interface IntegrationResource {
  name: string
  displayName?: string
  kind?: string
  subtitle?: string
  status?: string
  url?: string
  meta?: Record<string, string>
}

export interface IntegrationStatus {
  addon: string
  group: string
  available: boolean
  count: number
  secondaryCount?: number
  reason?: string
  items: IntegrationResource[]
  secondary?: IntegrationResource[]
}

export interface IntegrationsResponse {
  order: string[]
  integrations: Record<string, IntegrationStatus>
}

export interface CreatedDocRef {
  name: string
  title: string
  uid?: string
}

export interface WorksuitePRDResult {
  available: boolean
  created: boolean
  library: string
  title: string
  document?: CreatedDocRef
  previewMarkdown: string
  reason?: string
  message: string
}

export interface PromoteFactoryResult {
  available: boolean
  created: boolean
  schemaLag?: boolean
  workItemRef?: string
  pipelineRef?: string
  state: 'Draft'
  title: string
  acceptanceCriteria?: string[]
  manifestYAML?: string
  manifestJSON?: string
  remediation?: string
  reason?: string
  message: string
}

export interface Vote {
  requestUID: string
  requestName: string
  voterId: string
  voterEmail?: string
  accountName?: string
  arrCents: number
  createdAt: string
}

export interface Comment {
  id: string
  requestUID: string
  requestName: string
  author: string
  isOfficial: boolean
  body: string
  createdAt: string
}

export interface ChangelogItem {
  name: string
  title: string
  summary?: string
  category: ChangelogCategory
  publishedAt?: string
  linkedRequests?: string[]
}

export interface RoadmapData {
  columns: {
    planned: RequestSummary[]
    inProgress: RequestSummary[]
    shipped: RequestSummary[]
  }
  changelog: ChangelogItem[]
}

export const STATUS_LABELS: Record<RequestStatus, string> = {
  'under-review': 'Under Review',
  planned: 'Planned',
  'in-progress': 'In Progress',
  shipped: 'Shipped',
  closed: 'Closed',
}

export const STATUS_OPTIONS: Array<{ value: RequestStatus; label: string }> = [
  { value: 'under-review', label: 'Under Review' },
  { value: 'planned', label: 'Planned' },
  { value: 'in-progress', label: 'In Progress' },
  { value: 'shipped', label: 'Shipped' },
  { value: 'closed', label: 'Closed' },
]

export const CHANGELOG_CATEGORY_OPTIONS: Array<{ value: ChangelogCategory; label: string }> = [
  { value: 'feature', label: 'Feature' },
  { value: 'improvement', label: 'Improvement' },
  { value: 'fix', label: 'Fix' },
]

export function formatARR(cents: number): string {
  const dollars = Math.round((cents || 0) / 100)
  if (dollars >= 1_000_000) return `$${(dollars / 1_000_000).toFixed(1)}M`
  if (dollars >= 1_000) return `$${Math.round(dollars / 1_000)}k`
  return `$${dollars}`
}

export function slugify(raw: string): string {
  return raw
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
}

export function statusBadgeLabel(status?: string): string {
  return STATUS_LABELS[(status as RequestStatus) || 'under-review'] ?? 'Under Review'
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
