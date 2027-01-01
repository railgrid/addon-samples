// Surveys add-on API types, resource refs, and formatting helpers.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'surveys.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const surveysRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'surveys' }
export const campaignsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'campaigns' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const npsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'nps' }
export const responsesEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'responses' }

export const BUILD_NAME = 'surveys'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type SurveyType = 'nps' | 'csat' | 'ces'
export type SurveyState = 'draft' | 'live' | 'closed'
export type CampaignChannel = 'console' | 'in-app' | 'email-digest' | 'mcp'
export type CampaignState = 'draft' | 'active' | 'paused' | 'completed'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface Survey extends KubeObject {
  spec?: {
    title?: string
    prompt?: string
    type?: SurveyType
    state?: SurveyState
    segmentLabel?: string
    owner?: string
    followUpPrompt?: string
    allowAnonymous?: boolean
    tags?: string[]
    launchedAt?: string
    closedAt?: string
  }
  status?: {
    responseCount?: number
    score?: number
    promotersCount?: number
    passivesCount?: number
    detractorsCount?: number
    lastResponseAt?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Campaign extends KubeObject {
  spec?: {
    displayName?: string
    description?: string
    surveyRef?: string
    channel?: CampaignChannel
    audience?: string
    state?: CampaignState
    targetResponses?: number
  }
  status?: {
    responseCount?: number
    completionPct?: number
    score?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface SurveyResponse {
  id: string
  surveyUid: string
  surveyName: string
  campaignRef?: string
  respondent?: string
  segment: string
  score: number
  sentiment: 'promoter' | 'passive' | 'detractor' | 'positive' | 'neutral' | 'negative'
  comment?: string
  tags: string[]
  source: 'console' | 'mcp' | 'api'
  respondedAt: string
}

export interface ScoreBucket {
  score: number
  count: number
  pct: number
  sentiment: string
}

export interface SegmentSummary {
  segment: string
  responseCount: number
  score: number
  promotersCount: number
  passivesCount: number
  detractorsCount: number
}

export interface TagCount {
  tag: string
  count: number
}

export interface DailyTrendPoint {
  date: string
  responseCount: number
  score: number
}

export interface ScoreSummary {
  type: SurveyType
  minScore: number
  maxScore: number
  responseCount: number
  score: number
  promotersCount: number
  passivesCount: number
  detractorsCount: number
  lastResponseAt?: string
  distribution: ScoreBucket[]
  segments: SegmentSummary[]
  themes: TagCount[]
  trend: DailyTrendPoint[]
}

export interface OverviewData {
  liveSurveys: number
  totalSurveys: number
  activeCampaigns: number
  totalCampaigns: number
  totalResponses: number
  headlineNps: number
  avgCsat: number
  hasNps: boolean
  hasCsat: boolean
  promotersCount: number
  passivesCount: number
  detractorsCount: number
  surveys: Array<{
    name: string
    title: string
    type: SurveyType
    state: SurveyState
    score: number
    responseCount: number
    promotersCount: number
    passivesCount: number
    detractorsCount: number
    lastResponseAt?: string
  }>
  campaigns: Array<{
    name: string
    displayName: string
    surveyRef: string
    channel: CampaignChannel
    state: CampaignState
    targetResponses: number
    responseCount: number
    completionPct: number
    score: number
  }>
}

export interface NPSBreakdownData {
  survey: string
  title: string
  state: SurveyState
  summary: ScoreSummary
}

export function pluralize(count: number, singular: string, plural?: string): string {
  return count === 1 ? `${count} ${singular}` : `${count} ${plural ?? `${singular}s`}`
}

export function formatScore(type: SurveyType | undefined, score: number | undefined, count: number | undefined): string {
  if (!count) return '—'
  const n = score ?? 0
  if (type === 'nps') return n > 0 ? `+${n}` : `${n}`
  return `${n}%`
}

export function scoreTone(type: SurveyType | undefined, score: number | undefined, count: number | undefined): 'good' | 'warn' | 'bad' | 'muted' {
  if (!count) return 'muted'
  const n = score ?? 0
  if (type === 'nps') {
    if (n >= 30) return 'good'
    if (n >= 0) return 'warn'
    return 'bad'
  }
  if (n >= 75) return 'good'
  if (n >= 50) return 'warn'
  return 'bad'
}

export function scaleBounds(type: SurveyType | undefined): { min: number; max: number } {
  if (type === 'csat') return { min: 1, max: 5 }
  if (type === 'ces') return { min: 1, max: 7 }
  return { min: 0, max: 10 }
}

export function scaleValues(type: SurveyType | undefined): number[] {
  const { min, max } = scaleBounds(type)
  const values: number[] = []
  for (let i = min; i <= max; i++) values.push(i)
  return values
}

export function parseTags(text: string): string[] {
  return [...new Set(text.split(/[\n,]/).map(t => t.trim().toLowerCase()).filter(Boolean))]
}

export function slugify(text: string): string {
  return text
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48)
}

export function pctOf(part: number, total: number): number {
  if (total <= 0) return 0
  return Math.round((part * 100) / total)
}

export function sentimentBucket(sentiment: string): 'promoter' | 'passive' | 'detractor' {
  if (sentiment === 'promoter' || sentiment === 'positive') return 'promoter'
  if (sentiment === 'passive' || sentiment === 'neutral') return 'passive'
  return 'detractor'
}

export function newSurveyObject(input: {
  name: string
  title: string
  prompt: string
  type: SurveyType
  segmentLabel?: string
  owner?: string
  followUpPrompt?: string
  allowAnonymous?: boolean
  tags?: string[]
}): Survey {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Survey',
    metadata: { name: input.name.trim() },
    spec: {
      title: input.title.trim(),
      prompt: input.prompt.trim(),
      type: input.type,
      state: 'draft',
      segmentLabel: input.segmentLabel?.trim() || undefined,
      owner: input.owner?.trim() || undefined,
      followUpPrompt: input.followUpPrompt?.trim() || undefined,
      allowAnonymous: input.allowAnonymous ?? true,
      tags: input.tags && input.tags.length ? input.tags : undefined,
    },
  }
}

export function newCampaignObject(input: {
  name: string
  displayName: string
  description?: string
  surveyRef: string
  channel: CampaignChannel
  audience?: string
  state: CampaignState
  targetResponses: number
}): Campaign {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Campaign',
    metadata: { name: input.name.trim() },
    spec: {
      displayName: input.displayName.trim(),
      description: input.description?.trim() || undefined,
      surveyRef: input.surveyRef.trim(),
      channel: input.channel,
      audience: input.audience?.trim() || undefined,
      state: input.state,
      targetResponses: input.targetResponses,
    },
  }
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
