// Recruiting add-on API contract and formatting helpers for its console pages.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'recruiting.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const jobOpeningsRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'jobopenings' }
export const candidatesRef: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'candidates' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const pipelineEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'pipeline' }
export const candidateDetailEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'candidate-detail' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }
export const exportEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'export' }

export const BUILD_NAME = 'recruiting'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type JobState = 'draft' | 'open' | 'paused' | 'closed'
export type EmploymentType = 'full_time' | 'part_time' | 'contract' | 'intern'
export type CandidateSource = 'referral' | 'inbound' | 'outbound' | 'agency' | 'internal'
export type CandidateStage = 'applied' | 'screen' | 'interview' | 'onsite' | 'offer' | 'hired' | 'rejected' | 'withdrawn'
export type Recommendation = 'strong_no' | 'no' | 'yes' | 'strong_yes'

export const ACTIVE_STAGES: CandidateStage[] = ['applied', 'screen', 'interview', 'onsite', 'offer', 'hired']
export const ALL_STAGES: CandidateStage[] = ['applied', 'screen', 'interview', 'onsite', 'offer', 'hired', 'rejected', 'withdrawn']
export const TERMINAL_STAGES: CandidateStage[] = ['hired', 'rejected', 'withdrawn']

export const DEFAULT_RUBRIC_CRITERIA = ['Technical Depth', 'System Design', 'Collaboration', 'Execution']

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface JobOpening extends KubeObject {
  spec?: {
    title?: string
    code?: string
    department?: string
    location?: string
    employmentType?: EmploymentType
    hiringManager?: string
    recruiter?: string
    state?: JobState
    headcount?: number
    salaryMinCents?: number
    salaryMaxCents?: number
    openedAt?: string
    targetCloseDate?: string
    rubricCriteria?: string[]
    notes?: string
  }
  status?: {
    candidateCount?: number
    activeCandidateCount?: number
    hiredCount?: number
    offerCount?: number
    scorecardCount?: number
    daysOpen?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Candidate extends KubeObject {
  spec?: {
    jobRef?: string
    fullName?: string
    email?: string
    source?: CandidateSource
    stage?: CandidateStage
    currentCompany?: string
    location?: string
    portfolioUrl?: string
    referrer?: string
    appliedAt?: string
    stageEnteredAt?: string
    rejectionReason?: string
    notes?: string
    interviewPacketDocRef?: string
    onboardingJourneyRef?: string
    scheduledBookingRef?: string
    repositoryRef?: string
    pullRequestRef?: string
  }
  status?: {
    scorecardCount?: number
    avgScoreHundredths?: number
    strongYesCount?: number
    noHireCount?: number
    daysInPipeline?: number
    daysInStage?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface JobView {
  name: string
  title: string
  code?: string
  department?: string
  location?: string
  employmentType: EmploymentType
  hiringManager?: string
  recruiter?: string
  state: JobState
  headcount: number
  salaryMinCents: number
  salaryMaxCents: number
  openedAt?: string
  targetCloseDate?: string
  rubricCriteria: string[]
  notes?: string
  candidateCount: number
  activeCandidateCount: number
  hiredCount: number
  offerCount: number
  scorecardCount: number
  daysOpen: number
  attainmentBps: number
  stageCounts?: Record<string, number>
}

export interface CandidateView {
  name: string
  uid?: string
  jobRef: string
  jobTitle?: string
  jobCode?: string
  fullName: string
  email: string
  source: CandidateSource
  stage: CandidateStage
  currentCompany?: string
  location?: string
  portfolioUrl?: string
  referrer?: string
  appliedAt?: string
  stageEnteredAt?: string
  rejectionReason?: string
  notes?: string
  scorecardCount: number
  avgScoreHundredths: number
  strongYesCount: number
  noHireCount: number
  daysInPipeline: number
  daysInStage: number
  interviewPacketDocRef?: string
  onboardingJourneyRef?: string
  scheduledBookingRef?: string
  repositoryRef?: string
  pullRequestRef?: string
  creationTimestamp?: string
}

export interface FunnelStep {
  stage: CandidateStage
  currentCount: number
  reachedCount: number
  conversionBps: number
  stepConversionBps: number
  avgDaysInStage?: number
  maxDaysInStage?: number
}

export interface SourceCount {
  source: CandidateSource
  count: number
  shareBps: number
}

export interface OverviewKPIs {
  openJobs: number
  totalJobs: number
  activeCandidates: number
  totalCandidates: number
  scorecardCount: number
  offersExtended: number
  hiredCount: number
  totalHeadcount: number
  attainmentBps: number
  avgDaysInStage: number
  avgDaysInPipeline: number
  avgScoreHundredths: number
}

export interface OverviewData {
  kpis: OverviewKPIs
  pipelineFunnel: FunnelStep[]
  sourceBreakdown: SourceCount[]
  openings: JobView[]
  recentCandidates: CandidateView[]
  rejectedCount: number
  withdrawnCount: number
}

export interface PipelineColumn {
  stage: CandidateStage
  count: number
  candidates: CandidateView[]
}

export interface PipelineData {
  selectedJob?: string
  jobs: JobView[]
  funnel: FunnelStep[]
  stages: PipelineColumn[]
  total: number
}

export interface Scorecard {
  id: string
  candidateUid: string
  candidateName: string
  jobName: string
  stage: CandidateStage
  interviewerName: string
  interviewerEmail: string
  recommendation: Recommendation
  overallScore: number
  criteriaScores: Record<string, number>
  strengths?: string
  concerns?: string
  summary?: string
  submittedAt: string
}

export interface CriterionAverage {
  criterion: string
  count: number
  avgScoreHundredths: number
}

export interface RecommendationBreakdown {
  strongYes: number
  yes: number
  no: number
  strongNo: number
}

export interface ConsensusSummary {
  verdict: 'strong_hire' | 'hire' | 'mixed' | 'no_hire' | 'pending'
  label: string
  scorecardCount: number
  avgScoreHundredths: number
  strongYesCount: number
  yesCount: number
  noCount: number
  strongNoCount: number
}

export interface CandidateDetailData {
  candidate: CandidateView
  job: JobView | null
  rubricCriteria: string[]
  scorecards: Scorecard[]
  criteriaAverages: CriterionAverage[]
  recommendationBreakdown: RecommendationBreakdown
  consensus?: ConsensusSummary
}

export interface WorksuiteIntegration {
  available: boolean
  reason?: string
  documentCount: number
  libraryCount: number
  libraries: Array<{ name: string; displayName: string }>
  documents: Array<{ name: string; title: string }>
}

export interface CodeIntegration {
  available: boolean
  reason?: string
  repositoryCount: number
  pullRequestCount: number
  repositories: Array<{ name: string; displayName: string; defaultBranch?: string; url?: string; status?: string }>
  pullRequests: Array<{ name: string; title: string; repository?: string; state?: string; author?: string; url?: string }>
}

export interface AgentsIntegration {
  available: boolean
  reason?: string
  agentCount: number
  agents: Array<{ name: string; displayName: string; description?: string; tags?: string[] }>
}

export interface IntegrationsData {
  worksuite: WorksuiteIntegration
  code: CodeIntegration
  agents: AgentsIntegration
}

export interface PublishPacketResult {
  available: boolean
  reason?: string
  documentRef?: string
  libraryName?: string
  title: string
  previewMarkdown: string
  candidate?: CandidateView
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function slugify(text: string): string {
  return text
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 60)
}

export function pluralize(count: number, singular: string, plural = `${singular}s`): string {
  return `${count} ${count === 1 ? singular : plural}`
}

export function formatScore(hundredths: number | undefined): string {
  if (!hundredths || hundredths <= 0) return '—'
  const whole = Math.floor(hundredths / 100)
  const frac = String(Math.abs(hundredths) % 100).padStart(2, '0')
  return `${whole}.${frac}`
}

export function formatBpsPercent(bps: number | undefined): string {
  if (bps === undefined || bps <= 0) return '0.0%'
  const whole = Math.floor(bps / 100)
  const tenth = Math.floor((bps % 100) / 10)
  return `${whole}.${tenth}%`
}

export function formatSalaryBand(minCents: number, maxCents: number): string {
  if ((!minCents || minCents <= 0) && (!maxCents || maxCents <= 0)) return '—'
  const fmt = (cents: number) => {
    const dollars = Math.round(cents / 100)
    if (dollars >= 1000) return `$${Math.round(dollars / 1000)}k`
    return `$${dollars}`
  }
  if (minCents > 0 && maxCents > 0) return `${fmt(minCents)}–${fmt(maxCents)}`
  return minCents > 0 ? `${fmt(minCents)}+` : `Up to ${fmt(maxCents)}`
}

const MONTH_NAMES = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

export function formatShortDate(raw: string | undefined): string {
  if (!raw) return '—'
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(raw.trim())
  if (m) {
    const month = MONTH_NAMES[Math.max(0, Math.min(11, Number(m[2]) - 1))]
    return `${month} ${Number(m[3])}, ${m[1]}`
  }
  const parsed = new Date(raw)
  if (Number.isNaN(parsed.getTime())) return raw
  return `${MONTH_NAMES[parsed.getUTCMonth()]} ${parsed.getUTCDate()}, ${parsed.getUTCFullYear()}`
}

export function stageLabel(stage: string | undefined): string {
  switch (stage) {
    case 'applied': return 'Applied'
    case 'screen': return 'Screen'
    case 'interview': return 'Interview'
    case 'onsite': return 'Onsite'
    case 'offer': return 'Offer'
    case 'hired': return 'Hired'
    case 'rejected': return 'Rejected'
    case 'withdrawn': return 'Withdrawn'
    default: return stage || 'Applied'
  }
}

export function stageTone(stage: string | undefined): 'success' | 'warning' | 'danger' | 'muted' {
  switch (stage) {
    case 'hired':
    case 'offer': return 'success'
    case 'onsite':
    case 'interview':
    case 'screen': return 'warning'
    case 'rejected':
    case 'withdrawn': return 'danger'
    default: return 'muted'
  }
}

export function jobStateLabel(state: string | undefined): string {
  switch (state) {
    case 'open': return 'Open'
    case 'paused': return 'Paused'
    case 'closed': return 'Closed'
    case 'draft': return 'Draft'
    default: return state || 'Open'
  }
}

export function jobStateTone(state: string | undefined): 'success' | 'warning' | 'danger' | 'muted' {
  switch (state) {
    case 'open': return 'success'
    case 'paused': return 'warning'
    case 'closed': return 'muted'
    default: return 'muted'
  }
}

export function sourceLabel(source: string | undefined): string {
  switch (source) {
    case 'referral': return 'Referral'
    case 'inbound': return 'Inbound'
    case 'outbound': return 'Outbound'
    case 'agency': return 'Agency'
    case 'internal': return 'Internal'
    default: return source || 'Inbound'
  }
}

export function employmentTypeLabel(t: string | undefined): string {
  switch (t) {
    case 'full_time': return 'Full-time'
    case 'part_time': return 'Part-time'
    case 'contract': return 'Contract'
    case 'intern': return 'Intern'
    default: return 'Full-time'
  }
}

export function recommendationLabel(rec: string | undefined): string {
  switch (rec) {
    case 'strong_yes': return 'Strong Yes'
    case 'yes': return 'Yes'
    case 'no': return 'No'
    case 'strong_no': return 'Strong No'
    default: return rec || 'Yes'
  }
}

export function recommendationTone(rec: string | undefined): 'success' | 'warning' | 'danger' | 'muted' {
  switch (rec) {
    case 'strong_yes':
    case 'yes': return 'success'
    case 'no': return 'warning'
    case 'strong_no': return 'danger'
    default: return 'muted'
  }
}

export function consensusTone(verdict: string | undefined): 'success' | 'warning' | 'danger' | 'muted' {
  switch (verdict) {
    case 'strong_hire':
    case 'hire': return 'success'
    case 'mixed': return 'warning'
    case 'no_hire': return 'danger'
    default: return 'muted'
  }
}

export function computeConsensusLocal(scorecards: Scorecard[]): ConsensusSummary {
  const b: RecommendationBreakdown = { strongYes: 0, yes: 0, no: 0, strongNo: 0 }
  let sum = 0
  for (const sc of scorecards) {
    sum += Number(sc.overallScore) || 0
    if (sc.recommendation === 'strong_yes') b.strongYes++
    else if (sc.recommendation === 'yes') b.yes++
    else if (sc.recommendation === 'no') b.no++
    else if (sc.recommendation === 'strong_no') b.strongNo++
  }
  const cnt = scorecards.length
  const avg = cnt > 0 ? Math.floor((sum * 100) / cnt) : 0
  const pos = b.strongYes + b.yes
  const neg = b.no + b.strongNo
  if (cnt === 0) return { verdict: 'pending', label: 'Pending', scorecardCount: 0, avgScoreHundredths: 0, strongYesCount: 0, yesCount: 0, noCount: 0, strongNoCount: 0 }
  if (avg >= 350 && neg === 0 && b.strongYes >= 1) return { verdict: 'strong_hire', label: 'Strong Hire', scorecardCount: cnt, avgScoreHundredths: avg, strongYesCount: b.strongYes, yesCount: b.yes, noCount: b.no, strongNoCount: b.strongNo }
  if (avg >= 300 && pos > neg) return { verdict: 'hire', label: 'Hire', scorecardCount: cnt, avgScoreHundredths: avg, strongYesCount: b.strongYes, yesCount: b.yes, noCount: b.no, strongNoCount: b.strongNo }
  if (avg < 250 || neg > pos) return { verdict: 'no_hire', label: 'No Hire', scorecardCount: cnt, avgScoreHundredths: avg, strongYesCount: b.strongYes, yesCount: b.yes, noCount: b.no, strongNoCount: b.strongNo }
  return { verdict: 'mixed', label: 'Mixed', scorecardCount: cnt, avgScoreHundredths: avg, strongYesCount: b.strongYes, yesCount: b.yes, noCount: b.no, strongNoCount: b.strongNo }
}

export function sanitizeCSVCell(v: string): string {
  if (!v) return ''
  const trimmed = v.replace(/^[ \t\r\n]+/, '')
  const first = v[0]
  const check = trimmed ? trimmed[0] : first
  if ('=+-@\t\r\n'.includes(first) || '=+-@\t\r\n'.includes(check)) return `'${v}`
  return v
}

export function isTerminalStage(stage: string | undefined): boolean {
  return !!stage && TERMINAL_STAGES.includes(stage as CandidateStage)
}

export function nextLinearStage(stage: string | undefined): CandidateStage | null {
  const idx = ACTIVE_STAGES.indexOf((stage || 'applied') as CandidateStage)
  if (idx < 0 || idx >= ACTIVE_STAGES.length - 1) return null
  return ACTIVE_STAGES[idx + 1]
}
