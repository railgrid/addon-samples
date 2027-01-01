import DOMPurify from 'dompurify'
import { marked } from 'marked'
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'changelog.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const productAreasRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'productareas' }
export const releaseNotesRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'releasenotes' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const feedEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'feed' }
export const engagementEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'engagement' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const BUILD_NAME = 'changelog'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type ReleaseCategory = 'new' | 'improvement' | 'fix' | 'security' | 'breaking'
export type ReleaseState = 'draft' | 'published' | 'archived'
export type ReleaseAudience = 'public' | 'internal' | 'beta'
export type ProductAreaColorToken = 'accent' | 'success' | 'warning' | 'danger' | 'info'
export type ReactionEmoji = 'rocket' | 'heart' | 'celebrate' | 'eyes' | 'thumbsup'
export type ViewSource = 'console' | 'feed' | 'mcp' | 'widget'

export const EMOJI_META: Array<{ key: ReactionEmoji; symbol: string; label: string }> = [
  { key: 'rocket', symbol: '🚀', label: 'Ship it' },
  { key: 'heart', symbol: '❤️', label: 'Love' },
  { key: 'celebrate', symbol: '🎉', label: 'Celebrate' },
  { key: 'eyes', symbol: '👀', label: 'Watching' },
  { key: 'thumbsup', symbol: '👍', label: 'Helpful' },
]

export const CATEGORY_OPTIONS: Array<{ value: ReleaseCategory; label: string }> = [
  { value: 'new', label: 'New' },
  { value: 'improvement', label: 'Improvement' },
  { value: 'fix', label: 'Fix' },
  { value: 'security', label: 'Security' },
  { value: 'breaking', label: 'Breaking' },
]

export const STATE_OPTIONS: Array<{ value: ReleaseState; label: string }> = [
  { value: 'draft', label: 'Draft' },
  { value: 'published', label: 'Published' },
  { value: 'archived', label: 'Archived' },
]

export const AUDIENCE_OPTIONS: Array<{ value: ReleaseAudience; label: string }> = [
  { value: 'public', label: 'Public' },
  { value: 'internal', label: 'Internal' },
  { value: 'beta', label: 'Beta' },
]

export const COLOR_TOKEN_OPTIONS: Array<{ value: ProductAreaColorToken; label: string }> = [
  { value: 'accent', label: 'Violet (Accent)' },
  { value: 'success', label: 'Green (Success)' },
  { value: 'info', label: 'Blue (Info)' },
  { value: 'warning', label: 'Amber (Warning)' },
  { value: 'danger', label: 'Red (Danger)' },
]

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface ProductArea extends KubeObject {
  spec?: {
    displayName: string
    description?: string
    owner?: string
    colorToken?: ProductAreaColorToken
    tags?: string[]
  }
  status?: {
    releaseCount?: number
    publishedCount?: number
    subscriberCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface ReleaseNote extends KubeObject {
  spec?: {
    title: string
    summary?: string
    bodyMarkdown?: string
    category?: ReleaseCategory
    version?: string
    productAreaRef?: string
    author?: string
    state?: ReleaseState
    publishedAt?: string
    pinned?: boolean
    audience?: ReleaseAudience
    tags?: string[]
  }
  status?: {
    viewCount?: number
    reactionCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface ReactionSummary {
  emoji: ReactionEmoji
  count: number
  reacted: boolean
}

export interface FeedEntry {
  name: string
  uid: string
  title: string
  summary: string
  bodyMarkdown: string
  category: ReleaseCategory
  version: string
  productAreaRef: string
  areaDisplayName: string
  areaColorToken: ProductAreaColorToken
  author: string
  state: ReleaseState
  publishedAt: string
  pinned: boolean
  audience: ReleaseAudience
  tags: string[]
  viewCount: number
  reactionCount: number
  reactions: ReactionSummary[]
}

export interface FeedGroup {
  month: string
  label: string
  names: string[]
}

export interface FeedResponse {
  items: FeedEntry[]
  groups: FeedGroup[]
  total: number
}

export interface AreaSummary {
  name: string
  displayName: string
  description: string
  owner: string
  colorToken: ProductAreaColorToken
  tags?: string[]
  releaseCount: number
  publishedCount: number
  subscriberCount: number
}

export interface OverviewResponse {
  totalReleases: number
  publishedReleases: number
  draftReleases: number
  archivedReleases: number
  totalViews: number
  totalReactions: number
  activeSubscribers: number
  wildcardSubscribers: number
  engagementRate: number
  categoryCounts: Record<string, number>
  reactionTotals: Record<string, number>
  areas: AreaSummary[]
}

export interface DailyPoint {
  date: string
  views: number
  reactions: number
}

export interface TopReleaseItem {
  releaseUid: string
  releaseName: string
  title: string
  version: string
  productAreaRef: string
  state: ReleaseState
  category: ReleaseCategory
  viewCount: number
  reactionCount: number
  engagementRate: number
  reactions: ReactionSummary[]
}

export interface SubscriberItem {
  id: string
  email: string
  productAreaRef: string
  active: boolean
  subscribedAt: string
}

export interface EngagementResponse {
  days: number
  dailySeries: DailyPoint[]
  topReleases: TopReleaseItem[]
  subscribers: SubscriberItem[]
  subscriberCount: number
  wildcardSubscribers: number
  subscribersByArea: Record<string, number>
  totalViews: number
  totalReactions: number
  avgEngagementRate: number
  reactionTotals: Record<string, number>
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

export interface AnnouncementDocInput {
  title?: string
  libraryName?: string
  notes?: string
  linkedPRs?: string[]
}

export interface AnnouncementDocResult {
  available: boolean
  created: boolean
  library: string
  title: string
  document?: CreatedDocRef
  previewMarkdown: string
  reason?: string
  message: string
}

export function pluralize(count: number, singular: string, plural = `${singular}s`): string {
  return `${count} ${count === 1 ? singular : plural}`
}

export function categoryLabel(category: string | undefined): string {
  return CATEGORY_OPTIONS.find(o => o.value === category)?.label ?? 'New'
}

export function stateLabel(state: string | undefined): string {
  return STATE_OPTIONS.find(o => o.value === state)?.label ?? 'Draft'
}

export function audienceLabel(audience: string | undefined): string {
  return AUDIENCE_OPTIONS.find(o => o.value === audience)?.label ?? 'Public'
}

export function formatShortDate(iso: string | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' })
}

export function formatDayLabel(ymd: string): string {
  const parts = ymd.split('-').map(Number)
  if (parts.length !== 3) return ymd
  const d = new Date(Date.UTC(parts[0], parts[1] - 1, parts[2]))
  return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' })
}

export function slugify(text: string): string {
  return text
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
}

export function parseTags(text: string): string[] {
  return [...new Set(text.split(/[\n,]/).map(t => t.trim()).filter(Boolean))].slice(0, 20)
}

export function emptyReactions(): ReactionSummary[] {
  return EMOJI_META.map(m => ({ emoji: m.key, count: 0, reacted: false }))
}

export function renderMarkdown(source: string | undefined): string {
  const raw = (source ?? '').trim()
  if (!raw) return ''
  const html = marked.parse(raw, { async: false, gfm: true, breaks: true }) as string
  return DOMPurify.sanitize(html, {
    USE_PROFILES: { html: true },
    FORBID_TAGS: ['style', 'script', 'iframe', 'object', 'embed', 'form'],
    FORBID_ATTR: ['style', 'onerror', 'onload', 'onclick'],
  })
}

export function newReleaseNote(
  name: string,
  spec: NonNullable<ReleaseNote['spec']>,
): ReleaseNote {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ReleaseNote',
    metadata: { name },
    spec,
  }
}

export function newProductArea(
  name: string,
  spec: NonNullable<ProductArea['spec']>,
): ProductArea {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ProductArea',
    metadata: { name },
    spec,
  }
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
