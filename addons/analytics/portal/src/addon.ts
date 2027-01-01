import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'analytics.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const analyticsSources: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'analyticssources' }
export const savedInsights: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'savedinsights' }

export const snapshotsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'snapshots' }
export const summaryEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'summary' }

export const BUILD_NAME = 'analytics'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type ProviderType = 'mock' | 'posthog' | 'mixpanel'
export type InsightType = 'trend' | 'funnel' | 'retention'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface AnalyticsSource extends KubeObject {
  spec?: {
    displayName?: string
    provider?: ProviderType
    projectId?: string
    baseUrl?: string
    secretRef?: string
    pollIntervalMinutes?: number
  }
  status?: {
    trackedEvents?: number
    lastSyncedAt?: string
    lastError?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface SavedInsight extends KubeObject {
  spec?: {
    sourceRef?: string
    displayName?: string
    insightType?: InsightType
    events?: string[]
    rangeDays?: number
    breakdownBy?: string
    featureFlagKey?: string
  }
  status?: {
    lastComputedAt?: string
    headlineValue?: string
    deltaPercent?: string
    lastError?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface SeriesPoint {
  date: string
  value: number
  breakdown?: string
}

export interface FunnelStep {
  event: string
  count: number
  conversionPct: number
  dropoffPct: number
}

export interface RetentionRow {
  cohort: string
  size: number
  periods: number[]
}

export interface VariantLift {
  variant: string
  conversionPct: number
  users: number
  liftPct: number
}

export interface QueryInput {
  insightType: InsightType
  events: string[]
  rangeDays?: number
  breakdownBy?: string
  featureFlagKey?: string
}

export interface QueryResult {
  provider: string
  insightType: InsightType
  events: string[]
  rangeDays: number
  breakdownBy?: string
  featureFlagKey?: string
  headlineValue: string
  headlineLabel: string
  deltaPercent: string
  series?: SeriesPoint[]
  funnel?: FunnelStep[]
  retention?: RetentionRow[]
  flagVariants?: VariantLift[]
  generatedAt: string
}

export interface InsightSnapshot {
  id: string
  insightUid: string
  insightName: string
  insightType: InsightType
  headlineValue: string
  deltaPercent: string
  payload?: QueryResult
  capturedAt: string
}

export function sourceStatus(source: AnalyticsSource): 'Ready' | 'Pending' | 'Failed' | 'Deleting' {
  if (source.metadata.deletionTimestamp) return 'Deleting'
  const ready = source.status?.conditions?.find(c => c.type === 'Ready')
  const current = (source.status?.observedGeneration ?? 0) >= (source.metadata.generation ?? 0)
  if (ready?.status === 'True' && current) return 'Ready'
  return ready?.status === 'False' ? 'Failed' : 'Pending'
}

export function insightStatus(insight: SavedInsight): 'Ready' | 'Pending' | 'Failed' | 'Deleting' {
  if (insight.metadata.deletionTimestamp) return 'Deleting'
  const ready = insight.status?.conditions?.find(c => c.type === 'Ready')
  const current = (insight.status?.observedGeneration ?? 0) >= (insight.metadata.generation ?? 0)
  if (ready?.status === 'True' && current) return 'Ready'
  return ready?.status === 'False' ? 'Failed' : 'Pending'
}

export function deltaTone(delta?: string): 'positive' | 'negative' | 'neutral' {
  if (!delta) return 'neutral'
  const trimmed = delta.trim()
  if (trimmed.startsWith('+')) {
    const n = parseFloat(trimmed.slice(1))
    return n > 0 ? 'positive' : 'neutral'
  }
  if (trimmed.startsWith('-')) {
    const n = parseFloat(trimmed.slice(1))
    return n > 0 ? 'negative' : 'neutral'
  }
  return 'neutral'
}

export function parseEvents(text: string): string[] {
  return [...new Set(text.split(/[\n,]/).map(e => e.trim()).filter(Boolean))]
}

export function newAnalyticsSource(
  name: string,
  spec: {
    displayName?: string
    provider: ProviderType
    projectId?: string
    baseUrl?: string
    secretRef?: string
    pollIntervalMinutes?: number
  },
): AnalyticsSource {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'AnalyticsSource',
    metadata: { name },
    spec: {
      displayName: spec.displayName || name,
      provider: spec.provider,
      projectId: spec.projectId || undefined,
      baseUrl: spec.baseUrl || undefined,
      secretRef: spec.secretRef || undefined,
      pollIntervalMinutes: spec.pollIntervalMinutes ?? 30,
    },
  }
}

export function newSavedInsight(
  name: string,
  spec: {
    sourceRef: string
    displayName?: string
    insightType: InsightType
    events: string[]
    rangeDays?: number
    breakdownBy?: string
    featureFlagKey?: string
  },
): SavedInsight {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'SavedInsight',
    metadata: { name },
    spec: {
      sourceRef: spec.sourceRef,
      displayName: spec.displayName || name,
      insightType: spec.insightType,
      events: spec.events,
      rangeDays: spec.rangeDays ?? 14,
      breakdownBy: spec.breakdownBy || undefined,
      featureFlagKey: spec.featureFlagKey || undefined,
    },
  }
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
