// CRM add-on API schema, resource references, display helpers, and element tag.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'crm.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const accountsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'accounts' }
export const contactsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'contacts' }
export const dealsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'deals' }

export const pipelineEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'pipeline' }
export const activitiesEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'activities' }
export const searchEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'search' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const BUILD_NAME = 'crm'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export type AccountTier = 'enterprise' | 'mid-market' | 'smb'
export type ContactRole = 'champion' | 'decision-maker' | 'influencer' | 'blocker' | 'user'
export type DealStage = 'lead' | 'qualified' | 'proposal' | 'negotiation' | 'closed-won' | 'closed-lost'
export type ActivityType = 'note' | 'call' | 'email' | 'meeting' | 'stage_change'
export type UserActivityType = 'note' | 'call' | 'email' | 'meeting'

export const STAGES: readonly DealStage[] = [
  'lead',
  'qualified',
  'proposal',
  'negotiation',
  'closed-won',
  'closed-lost',
]

export const OPEN_PROGRESSION_STAGES: readonly DealStage[] = [
  'lead',
  'qualified',
  'proposal',
  'negotiation',
  'closed-won',
]

export const STAGE_LABELS: Record<DealStage, string> = {
  lead: 'Lead',
  qualified: 'Qualified',
  proposal: 'Proposal',
  negotiation: 'Negotiation',
  'closed-won': 'Closed Won',
  'closed-lost': 'Closed Lost',
}

export const STAGE_DEFAULT_PROBABILITY: Record<DealStage, number> = {
  lead: 10,
  qualified: 25,
  proposal: 50,
  negotiation: 75,
  'closed-won': 100,
  'closed-lost': 0,
}

export const TIER_OPTIONS = [
  { value: 'enterprise', label: 'Enterprise' },
  { value: 'mid-market', label: 'Mid-Market' },
  { value: 'smb', label: 'SMB' },
] as const

export const ROLE_OPTIONS = [
  { value: 'champion', label: 'Champion' },
  { value: 'decision-maker', label: 'Decision Maker' },
  { value: 'influencer', label: 'Influencer' },
  { value: 'blocker', label: 'Blocker' },
  { value: 'user', label: 'User' },
] as const

export const STAGE_OPTIONS = STAGES.map(value => ({ value, label: STAGE_LABELS[value] }))

export const ACTIVITY_TYPE_OPTIONS = [
  { value: 'note', label: 'Note' },
  { value: 'call', label: 'Call' },
  { value: 'email', label: 'Email' },
  { value: 'meeting', label: 'Meeting' },
] as const

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface Account extends KubeObject {
  spec?: {
    displayName?: string
    domain?: string
    industry?: string
    tier?: AccountTier
    arrCents?: number
    owner?: string
    healthScore?: number
    tags?: string[]
    notes?: string
  }
  status?: {
    dealCount?: number
    openPipelineCents?: number
    wonRevenueCents?: number
    contactCount?: number
    activityCount?: number
    lastActivityAt?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Contact extends KubeObject {
  spec?: {
    accountRef?: string
    fullName?: string
    email?: string
    title?: string
    phone?: string
    role?: ContactRole
    notes?: string
  }
  status?: {
    accountDisplayName?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Deal extends KubeObject {
  spec?: {
    accountRef?: string
    primaryContactRef?: string
    displayName?: string
    amountCents?: number
    currency?: string
    stage?: DealStage
    probability?: number
    expectedCloseDate?: string
    owner?: string
    nextStep?: string
    lossReason?: string
  }
  status?: {
    daysInStage?: number
    stageEnteredAt?: string
    activityCount?: number
    lastActivityAt?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Activity {
  entityKind: 'Account' | 'Deal'
  entityUID: string
  entityName: string
  id: string
  activityType: ActivityType
  subject: string
  body: string
  actor: string
  occurredAt: string
}

export interface DealCard {
  name: string
  uid: string
  displayName: string
  accountRef: string
  accountDisplayName?: string
  primaryContactRef?: string
  amountCents: number
  currency: string
  stage: DealStage
  probability: number
  weightedCents: number
  expectedCloseDate?: string
  owner?: string
  nextStep?: string
  lossReason?: string
  daysInStage: number
  isRotten?: boolean
  activityCount: number
  lastActivityAt?: string
}

export interface StageSummary {
  stage: DealStage
  label: string
  count: number
  rottenCount?: number
  totalCents: number
  weightedCents: number
  deals: DealCard[]
}

export interface ForecastMonth {
  month: string
  label: string
  dealCount: number
  totalCents: number
  weightedCents: number
  wonCents: number
  isCurrentMonth: boolean
}

export interface FunnelStage {
  stage: DealStage
  label: string
  count: number
  cumulativeCount: number
  conversionRate: number
  dropOffRate: number
  totalCents: number
  weightedCents: number
}

export interface PipelineSummary {
  stages: StageSummary[]
  forecastByMonth?: ForecastMonth[]
  winRateFunnel?: FunnelStage[]
  totalDealCount: number
  openDealCount: number
  wonDealCount: number
  lostDealCount: number
  rottenDealCount?: number
  openPipelineCents: number
  weightedPipelineCents: number
  wonRevenueCents: number
  lostRevenueCents: number
  winRate: number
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
  agents: IntegrationStatus
  code: IntegrationStatus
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
  reason?: string
  activity?: Activity
}

export const ROTTEN_THRESHOLD_DAYS: Partial<Record<DealStage, number>> = {
  lead: 14,
  qualified: 21,
  proposal: 21,
  negotiation: 14,
}

export const HIGH_VALUE_CENTS = 100_000_00

export function isClosingThisMonth(closeDate: string | undefined, now = new Date()): boolean {
  if (!closeDate || closeDate.length < 7) return false
  const ym = now.toISOString().slice(0, 7)
  return closeDate.slice(0, 7) === ym
}

export function isRottenDeal(deal: Pick<DealCard, 'stage' | 'daysInStage' | 'isRotten'>): boolean {
  if (typeof deal.isRotten === 'boolean') return deal.isRotten
  if (deal.stage === 'closed-won' || deal.stage === 'closed-lost') return false
  const threshold = ROTTEN_THRESHOLD_DAYS[deal.stage]
  return !!threshold && deal.daysInStage >= threshold
}

export interface SearchHit {
  kind: 'Account' | 'Contact' | 'Deal'
  name: string
  title: string
  subtitle?: string
}

export interface SearchResponse {
  query: string
  accounts: SearchHit[]
  contacts: SearchHit[]
  deals: SearchHit[]
  activities: Activity[]
}

export function readyStatus(obj: { metadata: { generation?: number; deletionTimestamp?: string }; status?: { observedGeneration?: number; conditions?: Condition[] } }): 'Ready' | 'Pending' | 'Failed' | 'Deleting' {
  if (obj.metadata.deletionTimestamp) return 'Deleting'
  const ready = obj.status?.conditions?.find(c => c.type === 'Ready')
  if (ready?.status === 'False') return 'Failed'
  const current = (obj.status?.observedGeneration ?? 0) >= (obj.metadata.generation ?? 0)
  if (ready?.status === 'True' && current) return 'Ready'
  return 'Pending'
}

export function formatMoney(cents: number | undefined, currency = 'USD'): string {
  const value = (cents ?? 0) / 100
  try {
    return new Intl.NumberFormat('en-US', {
      style: 'currency',
      currency,
      maximumFractionDigits: value % 1 === 0 ? 0 : 2,
    }).format(value)
  } catch {
    return `$${value.toLocaleString('en-US', { maximumFractionDigits: 0 })}`
  }
}

export function healthTone(score: number | undefined): 'success' | 'warning' | 'danger' {
  const s = score ?? 80
  if (s >= 75) return 'success'
  if (s >= 50) return 'warning'
  return 'danger'
}

export function stageTone(stage: DealStage | string | undefined): string {
  switch (stage) {
    case 'closed-won':
      return 'k-badge--success'
    case 'closed-lost':
      return 'k-badge--danger'
    case 'negotiation':
      return 'k-badge--warning'
    case 'proposal':
    case 'qualified':
      return 'crm-badge--accent'
    default:
      return 'k-badge--muted'
  }
}

export function tierLabel(tier: string | undefined): string {
  switch (tier) {
    case 'enterprise':
      return 'Enterprise'
    case 'mid-market':
      return 'Mid-Market'
    case 'smb':
      return 'SMB'
    default:
      return tier || 'Mid-Market'
  }
}

export function roleLabel(role: string | undefined): string {
  switch (role) {
    case 'decision-maker':
      return 'Decision Maker'
    case 'champion':
      return 'Champion'
    case 'influencer':
      return 'Influencer'
    case 'blocker':
      return 'Blocker'
    case 'user':
      return 'User'
    default:
      return role || 'Influencer'
  }
}

export function roleTone(role: string | undefined): string {
  switch (role) {
    case 'champion':
      return 'k-badge--success'
    case 'decision-maker':
      return 'crm-badge--accent'
    case 'blocker':
      return 'k-badge--danger'
    case 'influencer':
      return 'k-badge--warning'
    default:
      return 'k-badge--muted'
  }
}

export function nextStage(stage: DealStage): DealStage | null {
  const idx = OPEN_PROGRESSION_STAGES.indexOf(stage)
  if (idx < 0 || idx >= OPEN_PROGRESSION_STAGES.length - 1) return null
  return OPEN_PROGRESSION_STAGES[idx + 1]
}

export function slugify(text: string, fallback = 'item'): string {
  const slug = text
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48)
    .replace(/-+$/g, '')
  return slug || fallback
}

export function newAccount(name: string, spec: NonNullable<Account['spec']>): Account {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Account',
    metadata: { name },
    spec,
  }
}

export function newContact(name: string, spec: NonNullable<Contact['spec']>): Contact {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Contact',
    metadata: { name },
    spec,
  }
}

export function newDeal(name: string, spec: NonNullable<Deal['spec']>): Deal {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Deal',
    metadata: { name },
    spec,
  }
}
