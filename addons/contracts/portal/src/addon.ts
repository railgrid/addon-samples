import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'contracts.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const agreements: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'agreements' }
export const contractTemplates: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'contracttemplates' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const auditEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'audit' }
export const renewalsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'renewals' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const ANNOTATION_REDLINE_DOC = 'contracts.samples.railgrid.ai/redline-doc'
export const ANNOTATION_REDLINE_DOC_TITLE = 'contracts.samples.railgrid.ai/redline-doc-title'
export const ANNOTATION_REDLINE_DOC_LIBRARY = 'contracts.samples.railgrid.ai/redline-doc-library'

export const BUILD_NAME = 'contracts'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export const CATEGORIES = ['MSA', 'NDA', 'SOW', 'DPA', 'Employment', 'Vendor'] as const
export type ContractCategory = (typeof CATEGORIES)[number]

export const STATES = ['draft', 'sent', 'partially_signed', 'signed', 'expired', 'voided'] as const
export type AgreementState = (typeof STATES)[number]

export type RenewalRisk = 'none' | 'upcoming' | 'urgent' | 'expired'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface SignerSpec {
  name: string
  email: string
  role: string
}

export interface ContractTemplate extends KubeObject {
  spec?: {
    displayName?: string
    category?: ContractCategory
    bodyMarkdown?: string
    requiredRoles?: string[]
    defaultTermMonths?: number
    autoRenewDefault?: boolean
    tags?: string[]
  }
  status?: {
    agreementCount?: number
    activeCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Agreement extends KubeObject {
  spec?: {
    title?: string
    templateRef?: string
    counterparty?: string
    counterpartyEmail?: string
    owner?: string
    category?: ContractCategory
    valueCents?: number
    currency?: string
    state?: AgreementState
    bodyMarkdown?: string
    signers?: SignerSpec[]
    effectiveDate?: string
    expiresAt?: string
    autoRenew?: boolean
    renewalNoticeDays?: number
    documentSHA256?: string
  }
  status?: {
    signerCount?: number
    signedCount?: number
    chainValid?: boolean
    chainHeadHash?: string
    daysUntilExpiry?: number
    renewalRisk?: RenewalRisk
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface AgreementSummary {
  name: string
  uid: string
  title: string
  templateRef?: string
  counterparty: string
  counterpartyEmail?: string
  owner?: string
  category: ContractCategory
  valueCents: number
  currency: string
  state: AgreementState
  effectiveDate?: string
  expiresAt?: string
  autoRenew: boolean
  renewalNoticeDays: number
  documentSHA256?: string
  signerCount: number
  signedCount: number
  chainValid: boolean
  chainHeadHash: string
  daysUntilExpiry?: number
  renewalRisk: RenewalRisk
  redlineDoc?: string
  redlineDocTitle?: string
  redlineDocLibrary?: string
}

export interface RenewalBucket {
  key: string
  label: string
  count: number
  valueCents: number
  autoRenewCount: number
  urgentCount: number
  risk: RenewalRisk
}

export interface SignatureRecord {
  id: string
  agreementUID: string
  agreementName: string
  signerName: string
  signerEmail: string
  signerRole: string
  ipHint: string
  signatureText: string
  documentSHA256: string
  prevHash: string
  entryHash: string
  signedAt: string
}

export interface EventRecord {
  id: string
  agreementUID: string
  agreementName: string
  actor: string
  eventType: 'created' | 'sent' | 'signed' | 'voided' | 'renewed' | 'chain_verified' | 'redline_published'
  detail: string
  createdAt: string
}

export interface ChainVerificationResult {
  valid: boolean
  brokenAtIndex: number
  brokenReason?: string
  headHash: string
  count: number
}

export interface OverviewResponse {
  totalAgreements: number
  awaitingSignature: number
  executedCount: number
  draftCount: number
  expiredCount: number
  voidedCount: number
  totalActiveValueCents: number
  pipelineValueCents: number
  expiringSoonCount: number
  chainVerifiedCount: number
  chainBrokenCount: number
  templateCount: number
  acvAtRiskCents?: number
  expiredValueCents?: number
  urgentValueCents?: number
  upcomingValueCents?: number
  healthyValueCents?: number
  autoRenewCount?: number
  manualRenewCount?: number
  renewalCalendar?: RenewalBucket[]
  agreements: AgreementSummary[]
}

export interface AuditResponse {
  agreement?: string
  signatures: SignatureRecord[]
  events: EventRecord[]
  chainVerification?: ChainVerificationResult
  chainVerifications?: Record<string, ChainVerificationResult>
}

export interface RenewalsResponse {
  withinDays: number
  expiredCount: number
  urgentCount: number
  upcomingCount: number
  acvAtRiskCents?: number
  expiredValueCents?: number
  urgentValueCents?: number
  upcomingValueCents?: number
  healthyValueCents?: number
  autoRenewCount?: number
  manualRenewCount?: number
  renewalCalendar?: RenewalBucket[]
  renewals: AgreementSummary[]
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
  worksuite: WorksuiteIntegrationStatus
  code: CodeIntegrationStatus
  agents: AgentsIntegrationStatus
}

export interface PublishRedlineDocInput {
  library?: string
  title?: string
  redlineSummary?: string
  riskNotes?: string
  commercialNote?: string
  includeBody?: boolean
}

export interface PublishRedlineDocResult {
  available: boolean
  reason?: string
  document?: string
  title: string
  library: string
  previewMarkdown: string
  agreement?: Agreement
}

export function formatCents(cents: number | undefined, currency = 'USD'): string {
  const value = (cents ?? 0) / 100
  const cur = (currency || 'USD').toUpperCase()
  try {
    return new Intl.NumberFormat('en-US', {
      style: 'currency',
      currency: cur,
      maximumFractionDigits: value % 1 === 0 ? 0 : 2,
    }).format(value)
  } catch {
    return `${cur} ${value.toFixed(2)}`
  }
}

export function formatCompactCurrency(cents: number | undefined, currency = 'USD'): string {
  const value = (cents ?? 0) / 100
  const cur = (currency || 'USD').toUpperCase()
  const sym = cur === 'EUR' ? '€' : cur === 'GBP' ? '£' : cur === 'USD' ? '$' : `${cur} `
  const abs = Math.abs(value)
  const sign = value < 0 ? '-' : ''
  if (abs >= 1_000_000) {
    const m = abs / 1_000_000
    return `${sign}${sym}${m >= 10 ? m.toFixed(0) : m.toFixed(1).replace(/\.0$/, '')}M`
  }
  if (abs >= 1_000) {
    const k = abs / 1_000
    return `${sign}${sym}${k >= 100 ? k.toFixed(0) : k.toFixed(1).replace(/\.0$/, '')}k`
  }
  return formatCents(cents, currency)
}

export function shortHash(hash: string | undefined, length = 10): string {
  if (!hash) return '—'
  if (hash === 'GENESIS') return 'GENESIS'
  if (hash.length <= length) return hash
  return `${hash.slice(0, length)}…`
}

export function stateLabel(state: string | undefined): string {
  switch (state) {
    case 'draft':
      return 'Draft'
    case 'sent':
      return 'Sent'
    case 'partially_signed':
      return 'Partially signed'
    case 'signed':
      return 'Signed'
    case 'expired':
      return 'Expired'
    case 'voided':
      return 'Voided'
    default:
      return state || 'Draft'
  }
}

export function stateTone(state: string | undefined): 'neutral' | 'sky' | 'warning' | 'success' | 'danger' {
  switch (state) {
    case 'signed':
      return 'success'
    case 'sent':
      return 'sky'
    case 'partially_signed':
      return 'warning'
    case 'expired':
    case 'voided':
      return 'danger'
    default:
      return 'neutral'
  }
}

export function renewalLabel(risk: string | undefined, days?: number): string {
  if (risk === 'expired') {
    if (days !== undefined && days < 0) return `Expired ${Math.abs(days)}d ago`
    return 'Expired'
  }
  if (risk === 'urgent') return days !== undefined ? `Urgent (${days}d)` : 'Urgent'
  if (risk === 'upcoming') return days !== undefined ? `${days}d left` : 'Upcoming'
  return days !== undefined && days > 0 ? `${days}d` : '—'
}

export function renewalTone(risk: string | undefined): 'neutral' | 'warning' | 'danger' {
  if (risk === 'expired') return 'danger'
  if (risk === 'urgent') return 'danger'
  if (risk === 'upcoming') return 'warning'
  return 'neutral'
}

export function pluralize(count: number, singular: string, plural = `${singular}s`): string {
  return count === 1 ? `1 ${singular}` : `${count} ${plural}`
}

export function signerCountText(count: number): string {
  return pluralize(count, 'signer')
}

export function slugifyName(input: string): string {
  const slug = input
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 56)
  return slug || `contract-${Date.now()}`
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
