import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'golinks.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const shortLinks: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'shortlinks' }
export const linkCollections: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'linkcollections' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const resolveEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'resolve' }
export const analyticsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'analytics' }

export const BUILD_NAME = 'go-links'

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

export interface LinkCollection extends KubeObject {
  spec?: {
    displayName?: string
    description?: string
    owner?: string
    icon?: string
    tags?: string[]
  }
  status?: {
    linkCount?: number
    activeCount?: number
    totalClicks?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface ShortLink extends KubeObject {
  spec?: {
    slug?: string
    targetURL?: string
    title?: string
    description?: string
    collectionRef?: string
    owner?: string
    tags?: string[]
    archived?: boolean
    expiresAt?: string
    pinned?: boolean
  }
  status?: {
    clickCount?: number
    uniqueActors?: number
    lastClickedAt?: string
    expired?: boolean
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export type LinkState = 'active' | 'archived' | 'expired'

export interface LinkSummary {
  name: string
  slug: string
  title?: string
  targetURL: string
  collectionRef?: string
  owner?: string
  pinned: boolean
  archived: boolean
  expired: boolean
  status: LinkState
  clickCount: number
  uniqueActors: number
  lastClickedAt?: string
}

export interface CollectionSummary {
  name: string
  displayName: string
  description?: string
  owner?: string
  icon?: string
  tags?: string[]
  linkCount: number
  activeCount: number
  totalClicks: number
}

export interface DailyBucket {
  date: string
  clicks: number
  uniqueActors: number
}

export interface BreakdownItem {
  label: string
  count: number
  percent: number
}

export interface TopLinkItem {
  linkUID: string
  linkName: string
  slug: string
  clicks: number
  uniqueActors: number
  lastClickedAt?: string
}

export interface ClickRecord {
  id: string
  linkUID: string
  linkName: string
  slug: string
  actor: string
  referrer: string
  source: 'console' | 'mcp' | 'api' | 'redirect'
  userAgentGroup: 'desktop' | 'mobile' | 'cli' | 'bot' | 'unknown'
  clickedAt: string
}

export interface OverviewResponse {
  totalLinks: number
  activeLinks: number
  archivedLinks: number
  expiredLinks: number
  totalClicks: number
  clicksLast7d: number
  uniqueActors: number
  pinnedLinks: LinkSummary[]
  topLinks: LinkSummary[]
  collections: CollectionSummary[]
  dailySeries: DailyBucket[]
  recentClicks: ClickRecord[]
}

export interface ResolveResponse {
  name: string
  slug: string
  targetURL: string
  title?: string
  description?: string
  collectionRef?: string
  owner?: string
  tags?: string[]
  pinned: boolean
  archived: boolean
  expired: boolean
  expiresAt?: string
  status: LinkState
  safe: boolean
  clickCount: number
  uniqueActors: number
  lastClickedAt?: string
}

export interface AnalyticsResponse {
  days: number
  linkName?: string
  totalClicks: number
  uniqueActors: number
  dailySeries: DailyBucket[]
  referrers: BreakdownItem[]
  sources: BreakdownItem[]
  userAgents: BreakdownItem[]
  topLinks?: TopLinkItem[]
  recentClicks: ClickRecord[]
}

export interface RecordClickInput {
  actor?: string
  referrer?: string
  source?: 'console' | 'mcp' | 'api' | 'redirect'
  userAgent?: string
  userAgentGroup?: 'desktop' | 'mobile' | 'cli' | 'bot' | 'unknown'
}

export interface RecordClickResult {
  id: string
  name: string
  slug: string
  targetURL: string
  clickCount: number
  uniqueActors: number
  lastClickedAt?: string
  clickedAt: string
}

export interface ArchiveResult {
  name: string
  slug: string
  archived: boolean
}

export interface PinResult {
  name: string
  slug: string
  pinned: boolean
}

export function normalizeSlug(raw: string): string {
  let s = raw.trim()
  if (s.toLowerCase().startsWith('go/')) s = s.slice(3)
  if (s.startsWith('/')) s = s.slice(1)
  return s
    .trim()
    .toLowerCase()
    .replace(/[\s_]+/g, '-')
    .replace(/-+/g, '-')
    .replace(/-+$/, '')
}

export function isSafeHttpUrl(raw: string): boolean {
  try {
    const u = new URL(raw.trim())
    return (u.protocol === 'http:' || u.protocol === 'https:') && u.host.length > 0
  } catch {
    return false
  }
}

export function linkStatus(link: ShortLink, now: Date = new Date()): LinkState {
  if (link.spec?.archived) return 'archived'
  if (link.status?.expired) return 'expired'
  const expiresAt = link.spec?.expiresAt?.trim()
  if (expiresAt) {
    const ts = Date.parse(expiresAt.length === 10 ? `${expiresAt}T23:59:59Z` : expiresAt)
    if (!Number.isNaN(ts) && now.getTime() >= ts) return 'expired'
  }
  return 'active'
}

export function newShortLink(params: {
  name?: string
  slug: string
  targetURL: string
  title?: string
  description?: string
  collectionRef?: string
  owner?: string
  tags?: string[]
  expiresAt?: string
  pinned?: boolean
}): ShortLink {
  const slug = normalizeSlug(params.slug)
  const name = params.name?.trim() || slug
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ShortLink',
    metadata: { name },
    spec: {
      slug,
      targetURL: params.targetURL.trim(),
      ...(params.title?.trim() ? { title: params.title.trim() } : {}),
      ...(params.description?.trim() ? { description: params.description.trim() } : {}),
      ...(params.collectionRef?.trim() ? { collectionRef: params.collectionRef.trim() } : {}),
      ...(params.owner?.trim() ? { owner: params.owner.trim() } : {}),
      ...(params.tags && params.tags.length > 0 ? { tags: params.tags } : {}),
      ...(params.expiresAt?.trim() ? { expiresAt: params.expiresAt.trim() } : {}),
      ...(params.pinned ? { pinned: true } : {}),
    },
  }
}

export function newLinkCollection(params: {
  name: string
  displayName: string
  description?: string
  owner?: string
  icon?: string
  tags?: string[]
}): LinkCollection {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'LinkCollection',
    metadata: { name: params.name.trim() },
    spec: {
      displayName: params.displayName.trim(),
      ...(params.description?.trim() ? { description: params.description.trim() } : {}),
      ...(params.owner?.trim() ? { owner: params.owner.trim() } : {}),
      ...(params.icon?.trim() ? { icon: params.icon.trim() } : {}),
      ...(params.tags && params.tags.length > 0 ? { tags: params.tags } : {}),
    },
  }
}

export const SLUG_PATTERN = /^[a-z0-9][a-z0-9-]*$/
export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
