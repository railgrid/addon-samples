import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'radar.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const watchSources: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'watchsources' }
export const itemsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'items' }
export const digestEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'digest' }

export const BUILD_NAME = 'market-radar'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type SourceCategory = 'competitor' | 'ecosystem' | 'release' | 'industry'
export type SourceType = 'rss' | 'webpage' | 'mock'

export const CATEGORY_OPTIONS: Array<{ value: SourceCategory; label: string }> = [
  { value: 'competitor', label: 'Competitor' },
  { value: 'ecosystem', label: 'Ecosystem' },
  { value: 'release', label: 'Release' },
  { value: 'industry', label: 'Industry' },
]

export const SOURCE_TYPE_OPTIONS: Array<{ value: SourceType; label: string }> = [
  { value: 'rss', label: 'RSS / Atom feed' },
  { value: 'webpage', label: 'Webpage diff' },
  { value: 'mock', label: 'Mock demo feed' },
]

export const SINCE_DAY_OPTIONS = [
  { value: '1', label: 'Last 24 hours' },
  { value: '7', label: 'Last 7 days' },
  { value: '30', label: 'Last 30 days' },
  { value: '90', label: 'Last 90 days' },
]

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface WatchSourceSpec {
  displayName?: string
  category?: SourceCategory
  sourceType?: SourceType
  url?: string
  pollIntervalMinutes?: number
  tags?: string[]
}

export interface WatchSourceStatus {
  lastPolledAt?: string
  lastItemCount?: number
  contentHash?: string
  lastError?: string
  observedGeneration?: number
  conditions?: Condition[]
}

export interface WatchSource extends KubeObject {
  spec?: WatchSourceSpec
  status?: WatchSourceStatus
}

export interface RadarItem {
  id: string
  sourceUid: string
  sourceName: string
  category: SourceCategory | string
  title: string
  url: string
  summary: string
  publishedAt: string
  discoveredAt: string
  fingerprint: string
}

export interface CategoryCount {
  category: string
  count: number
}

export interface SourceCount {
  sourceName: string
  category: string
  count: number
}

export interface MarketDigest {
  sinceDays: number
  totalItems: number
  byCategory: CategoryCount[]
  bySource: SourceCount[]
  newest: RadarItem[]
}

export interface PollResult {
  newItems: number
  totalItems: number
  contentHash: string
  lastPolledAt: string
}

export function watchSourceStatus(source: WatchSource): 'Ready' | 'Pending' | 'Failed' | 'Deleting' {
  if (source.metadata.deletionTimestamp) return 'Deleting'
  const ready = source.status?.conditions?.find(c => c.type === 'Ready')
  const current = (source.status?.observedGeneration ?? 0) >= (source.metadata.generation ?? 0)
  if (source.status?.lastError && ready?.status === 'False') return 'Failed'
  if (ready?.status === 'True' && current) return 'Ready'
  return ready?.status === 'False' ? 'Failed' : 'Pending'
}

export function categoryLabel(category: string | undefined): string {
  const match = CATEGORY_OPTIONS.find(o => o.value === category)
  return match?.label ?? (category || 'Other')
}

export function sourceTypeLabel(sourceType: string | undefined): string {
  const match = SOURCE_TYPE_OPTIONS.find(o => o.value === sourceType)
  return match?.label ?? (sourceType || 'Unknown')
}

export function isSafeHttpUrl(raw: string | undefined): boolean {
  if (!raw) return false
  try {
    const parsed = new URL(raw)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:'
  } catch {
    return false
  }
}

export function newWatchSource(
  name: string,
  spec: {
    displayName: string
    category: SourceCategory
    sourceType: SourceType
    url?: string
    pollIntervalMinutes: number
    tags?: string[]
  },
): WatchSource {
  const cleanUrl = spec.url?.trim()
  const cleanTags = (spec.tags ?? []).map(t => t.trim()).filter(Boolean)
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'WatchSource',
    metadata: { name },
    spec: {
      displayName: spec.displayName.trim(),
      category: spec.category,
      sourceType: spec.sourceType,
      ...(cleanUrl ? { url: cleanUrl } : {}),
      pollIntervalMinutes: spec.pollIntervalMinutes,
      ...(cleanTags.length ? { tags: cleanTags } : {}),
    },
  }
}

export function parseTags(text: string): string[] {
  return [...new Set(text.split(/[\n,]/).map(t => t.trim()).filter(Boolean))]
}

export const DEMO_SOURCES: WatchSource[] = [
  newWatchSource('acme-competitor-watch', {
    displayName: 'Acme Rival Tracker',
    category: 'competitor',
    sourceType: 'mock',
    pollIntervalMinutes: 60,
    tags: ['demo', 'pricing', 'rbac'],
  }),
  newWatchSource('cloud-native-ecosystem', {
    displayName: 'Cloud Native Ecosystem',
    category: 'ecosystem',
    sourceType: 'mock',
    pollIntervalMinutes: 60,
    tags: ['demo', 'kcp', 'otel'],
  }),
  newWatchSource('runtime-releases', {
    displayName: 'Runtime Release Notes',
    category: 'release',
    sourceType: 'mock',
    pollIntervalMinutes: 30,
    tags: ['demo', 'changelog'],
  }),
  newWatchSource('platform-industry-brief', {
    displayName: 'Platform Engineering Brief',
    category: 'industry',
    sourceType: 'mock',
    pollIntervalMinutes: 120,
    tags: ['demo', 'benchmarks'],
  }),
]

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
