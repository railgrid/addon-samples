// All requests go through ctx.fetch so kcp signs them as the current console user.
import { createKubeClient, kubeResourcePath, kubeVerbPath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  GROUP,
  VERSION,
  candidateDetailEndpoint,
  candidatesRef,
  exportEndpoint,
  integrationsEndpoint,
  jobOpeningsRef,
  overviewEndpoint,
  pipelineEndpoint,
  type Candidate,
  type CandidateDetailData,
  type CandidateStage,
  type IntegrationsData,
  type JobOpening,
  type JobState,
  type OverviewData,
  type PipelineData,
  type PublishPacketResult,
  type Recommendation,
  type Scorecard,
} from './addon'
import type { RecruitingContext } from './context'

export interface AdvanceStageInput {
  stage: CandidateStage
  rejectionReason?: string
  reopen?: boolean
  overrideReason?: string
  notes?: string
}

export interface AdvanceStageResult {
  name: string
  previousStage: CandidateStage
  stage: CandidateStage
  stageEnteredAt: string
  rejectionReason?: string
  reopened?: boolean
}

export interface SubmitScorecardInput {
  stage?: CandidateStage
  interviewerName: string
  interviewerEmail: string
  recommendation: Recommendation
  overallScore: number
  criteriaScores?: Record<string, number>
  strengths?: string
  concerns?: string
  summary?: string
}

export interface SubmitScorecardResult {
  scorecard: Scorecard
  stats: {
    scorecardCount: number
    avgScoreHundredths: number
    strongYesCount: number
    noHireCount: number
  }
}

export interface UpdateJobStateInput {
  state: JobState
  notes?: string
}

export interface UpdateJobStateResult {
  name: string
  previousState: JobState
  state: JobState
  openedAt?: string
}

export interface PublishPacketInput {
  libraryName?: string
  title?: string
  customNotes?: string
}

export interface RecruitingAPI {
  kube: KubeClient
  overview(): Promise<OverviewData>
  pipeline(job?: string): Promise<PipelineData>
  candidateDetail(name: string): Promise<CandidateDetailData>
  integrations(): Promise<IntegrationsData>
  exportCSV(query?: { job?: string; stage?: string }): Promise<string>
  createJob(job: JobOpening): Promise<JobOpening>
  deleteJob(name: string, uid?: string): Promise<void>
  updateJobState(name: string, input: UpdateJobStateInput): Promise<UpdateJobStateResult>
  createCandidate(candidate: Candidate): Promise<Candidate>
  patchCandidateSpec(name: string, specPatch: Partial<NonNullable<Candidate['spec']>>): Promise<Candidate>
  deleteCandidate(name: string, uid?: string): Promise<void>
  advanceStage(name: string, input: AdvanceStageInput): Promise<AdvanceStageResult>
  submitScorecard(name: string, input: SubmitScorecardInput): Promise<SubmitScorecardResult>
  publishPacket(name: string, input?: PublishPacketInput): Promise<PublishPacketResult>
  seedDemo(): Promise<{ jobs: number; candidates: number; scorecards: number }>
  watchTargets(candidateName?: string): WatchTarget[]
}

export function recruitingAPI(ctx: Pick<RecruitingContext, 'fetch' | 'cluster'>): RecruitingAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'recruiting-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, name?: string, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) if (v) params.set(k, v)
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref, { name }) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, input: unknown): Promise<T> => {
    const path = kubeVerbPath(ctx.cluster, ref, name, verb)
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(response)
  }

  const api: RecruitingAPI = {
    kube,
    overview: () => getEndpoint<OverviewData>(overviewEndpoint),
    pipeline: job => getEndpoint<PipelineData>(pipelineEndpoint, undefined, { job }),
    candidateDetail: name => getEndpoint<CandidateDetailData>(candidateDetailEndpoint, name),
    integrations: () => getEndpoint<IntegrationsData>(integrationsEndpoint),
    async exportCSV(query = {}) {
      const params = new URLSearchParams()
      if (query.job) params.set('job', query.job)
      if (query.stage) params.set('stage', query.stage)
      const qs = params.toString()
      const path = kubeResourcePath(ctx.cluster, exportEndpoint) + (qs ? `?${qs}` : '')
      const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'text/csv' } })
      const text = await res.text()
      if (!res.ok) throw new Error(text || `${res.status} ${res.statusText}`.trim())
      return text
    },
    createJob: job => kube.create<JobOpening>(jobOpeningsRef, {
      ...job,
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'JobOpening',
    }),
    async deleteJob(name, uid) {
      await kube.delete(jobOpeningsRef, name, uid ? { preconditions: { uid } } : {})
    },
    updateJobState: (name, input) => postVerb<UpdateJobStateResult>(jobOpeningsRef, name, 'update-job-state', input),
    createCandidate: candidate => kube.create<Candidate>(candidatesRef, {
      ...candidate,
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'Candidate',
    }),
    async patchCandidateSpec(name, specPatch) {
      const path = kubeResourcePath(ctx.cluster, candidatesRef, { name })
      const res = await ctx.fetch(path, {
        method: 'PATCH',
        headers: {
          'Content-Type': 'application/merge-patch+json',
          Accept: 'application/json',
        },
        body: JSON.stringify({ spec: specPatch }),
      })
      const text = await res.text()
      let parsed: Candidate & { message?: string } = { metadata: { name } }
      try {
        parsed = text ? JSON.parse(text) : parsed
      } catch {
        // Non-JSON response.
      }
      if (!res.ok) throw new Error(parsed.message || `${res.status} ${res.statusText}`.trim())
      return parsed
    },
    async deleteCandidate(name, uid) {
      await kube.delete(candidatesRef, name, uid ? { preconditions: { uid } } : {})
    },
    advanceStage: (name, input) => postVerb<AdvanceStageResult>(candidatesRef, name, 'advance-stage', input),
    submitScorecard: (name, input) => postVerb<SubmitScorecardResult>(candidatesRef, name, 'submit-scorecard', input),
    publishPacket: (name, input = {}) => postVerb<PublishPacketResult>(candidatesRef, name, 'publish-packet', input),
    async seedDemo() {
      const dayAgo = (days: number) => new Date(Date.now() - days * 86400_000).toISOString().slice(0, 10)
      const jobs: JobOpening[] = [
        {
          metadata: { name: 'staff-platform-engineer' },
          spec: {
            title: 'Staff Platform Engineer',
            code: 'REQ-2026-014',
            department: 'Infrastructure',
            location: 'Remote (US/EU)',
            employmentType: 'full_time',
            hiringManager: 'Maya Lin',
            recruiter: 'Jordan Brooks',
            state: 'open',
            headcount: 2,
            salaryMinCents: 21500000,
            salaryMaxCents: 25500000,
            openedAt: dayAgo(28),
            targetCloseDate: dayAgo(-32),
            rubricCriteria: ['Technical Depth', 'System Design', 'Collaboration', 'Execution'],
            notes: 'Leading multi-cluster scheduling and tenant isolation primitives.',
          },
        },
        {
          metadata: { name: 'senior-product-designer' },
          spec: {
            title: 'Senior Product Designer',
            code: 'REQ-2026-019',
            department: 'Product Design',
            location: 'San Francisco / Hybrid',
            employmentType: 'full_time',
            hiringManager: 'Hannah Park',
            recruiter: 'Jordan Brooks',
            state: 'open',
            headcount: 1,
            salaryMinCents: 17500000,
            salaryMaxCents: 20500000,
            openedAt: dayAgo(18),
            targetCloseDate: dayAgo(-40),
            rubricCriteria: ['Craft & Systems', 'UX Reasoning', 'Collaboration', 'Execution'],
            notes: 'Owning core workflow ergonomics and Violet Circuit design system.',
          },
        },
        {
          metadata: { name: 'security-research-engineer' },
          spec: {
            title: 'Security Research Engineer',
            code: 'REQ-2026-022',
            department: 'Security',
            location: 'New York / Remote',
            employmentType: 'full_time',
            hiringManager: 'Devon Patel',
            recruiter: 'Sam Rivera',
            state: 'open',
            headcount: 1,
            salaryMinCents: 20000000,
            salaryMaxCents: 24000000,
            openedAt: dayAgo(12),
            targetCloseDate: dayAgo(-48),
            rubricCriteria: ['Threat Modeling', 'Technical Depth', 'Communication', 'Execution'],
            notes: 'Adversarial testing for RBAC, RLS isolation, and supply-chain hardening.',
          },
        },
      ]

      const cands: Candidate[] = [
        {
          metadata: { name: 'elena-rostova' },
          spec: {
            jobRef: 'staff-platform-engineer',
            fullName: 'Elena Rostova',
            email: 'elena.rostova@example.org',
            source: 'referral',
            stage: 'offer',
            currentCompany: 'CloudScale',
            location: 'Seattle, WA',
            referrer: 'Maya Lin',
            appliedAt: dayAgo(21),
            stageEnteredAt: dayAgo(2),
            notes: 'Strong distributed consensus background; verbal comp aligned.',
          },
        },
        {
          metadata: { name: 'marcus-chen' },
          spec: {
            jobRef: 'staff-platform-engineer',
            fullName: 'Marcus Chen',
            email: 'marcus.chen@example.org',
            source: 'inbound',
            stage: 'onsite',
            currentCompany: 'KubeGrid',
            location: 'Austin, TX',
            appliedAt: dayAgo(17),
            stageEnteredAt: dayAgo(3),
            notes: 'Completing final architecture loop this week.',
          },
        },
        {
          metadata: { name: 'priya-nair' },
          spec: {
            jobRef: 'staff-platform-engineer',
            fullName: 'Priya Nair',
            email: 'priya.nair@example.org',
            source: 'outbound',
            stage: 'hired',
            currentCompany: 'DataMesh',
            location: 'Toronto, ON',
            appliedAt: dayAgo(26),
            stageEnteredAt: dayAgo(4),
            notes: 'Signed offer; starting next month.',
          },
        },
        {
          metadata: { name: 'lucas-meyer' },
          spec: {
            jobRef: 'senior-product-designer',
            fullName: 'Lucas Meyer',
            email: 'lucas.meyer@example.org',
            source: 'referral',
            stage: 'interview',
            currentCompany: 'Linearity Studio',
            location: 'Berlin, DE',
            referrer: 'Hannah Park',
            appliedAt: dayAgo(13),
            stageEnteredAt: dayAgo(5),
          },
        },
        {
          metadata: { name: 'sofia-alvarez' },
          spec: {
            jobRef: 'senior-product-designer',
            fullName: 'Sofia Alvarez',
            email: 'sofia.alvarez@example.org',
            source: 'inbound',
            stage: 'screen',
            currentCompany: 'FigmaCraft',
            location: 'San Francisco, CA',
            appliedAt: dayAgo(9),
            stageEnteredAt: dayAgo(4),
          },
        },
        {
          metadata: { name: 'omar-farooq' },
          spec: {
            jobRef: 'security-research-engineer',
            fullName: 'Omar Farooq',
            email: 'omar.farooq@example.org',
            source: 'outbound',
            stage: 'applied',
            currentCompany: 'ZeroTrust Labs',
            location: 'New York, NY',
            appliedAt: dayAgo(4),
            stageEnteredAt: dayAgo(4),
          },
        },
        {
          metadata: { name: 'claire-dubois' },
          spec: {
            jobRef: 'security-research-engineer',
            fullName: 'Claire Dubois',
            email: 'claire.dubois@example.org',
            source: 'agency',
            stage: 'rejected',
            currentCompany: 'NetGuard',
            location: 'Montreal, QC',
            appliedAt: dayAgo(16),
            stageEnteredAt: dayAgo(7),
            rejectionReason: 'Role requires deeper cloud-native kernel isolation experience.',
          },
        },
      ]

      const cards: Array<{ candidate: string; input: SubmitScorecardInput }> = [
        {
          candidate: 'elena-rostova',
          input: {
            stage: 'onsite',
            interviewerName: 'Maya Lin',
            interviewerEmail: 'maya.lin@company.io',
            recommendation: 'strong_yes',
            overallScore: 4,
            criteriaScores: { 'Technical Depth': 4, 'System Design': 4, Collaboration: 4, Execution: 3 },
            strengths: 'Designed multi-region failover with crystal-clear failure domains.',
            concerns: 'Limited direct Go controller-runtime tenure, ramps fast.',
            summary: 'Top-tier staff hire; clear bar raiser on distributed systems.',
          },
        },
        {
          candidate: 'elena-rostova',
          input: {
            stage: 'interview',
            interviewerName: 'Alex Kim',
            interviewerEmail: 'alex.kim@company.io',
            recommendation: 'strong_yes',
            overallScore: 4,
            criteriaScores: { 'Technical Depth': 4, 'System Design': 4, Collaboration: 3, Execution: 4 },
            strengths: 'Pragmatic trade-offs and strong debugging instincts.',
            summary: 'Immediate technical leader for the platform team.',
          },
        },
        {
          candidate: 'marcus-chen',
          input: {
            stage: 'onsite',
            interviewerName: 'Alex Kim',
            interviewerEmail: 'alex.kim@company.io',
            recommendation: 'yes',
            overallScore: 3,
            criteriaScores: { 'Technical Depth': 3, 'System Design': 4, Collaboration: 3, Execution: 3 },
            strengths: 'Solid Kubernetes control-plane internals.',
            concerns: 'Could tighten telemetry instrumentation scoping.',
            summary: 'Strong hire leaning yes; awaiting final HM debrief.',
          },
        },
        {
          candidate: 'priya-nair',
          input: {
            stage: 'onsite',
            interviewerName: 'Maya Lin',
            interviewerEmail: 'maya.lin@company.io',
            recommendation: 'strong_yes',
            overallScore: 4,
            criteriaScores: { 'Technical Depth': 4, 'System Design': 3, Collaboration: 4, Execution: 4 },
            strengths: 'Cross-team execution track record and mentoring strength.',
            summary: 'Hired to lead control-plane reliability roadmap.',
          },
        },
        {
          candidate: 'lucas-meyer',
          input: {
            stage: 'interview',
            interviewerName: 'Hannah Park',
            interviewerEmail: 'hannah.park@company.io',
            recommendation: 'yes',
            overallScore: 4,
            criteriaScores: { 'Craft & Systems': 4, 'UX Reasoning': 4, Collaboration: 3, Execution: 3 },
            strengths: 'Crisp component token architecture and dense-table ergonomics.',
            summary: 'Advancing to onsite portfolio deep-dive.',
          },
        },
        {
          candidate: 'claire-dubois',
          input: {
            stage: 'screen',
            interviewerName: 'Devon Patel',
            interviewerEmail: 'devon.patel@company.io',
            recommendation: 'no',
            overallScore: 2,
            criteriaScores: { 'Threat Modeling': 2, 'Technical Depth': 2, Communication: 3, Execution: 2 },
            strengths: 'Strong enterprise compliance communication.',
            concerns: 'Lacked hands-on container breakout and eBPF threat modeling.',
            summary: 'Not a match for current research-heavy scope.',
          },
        },
      ]

      let jobsCreated = 0
      let candidatesCreated = 0
      let scorecardsCreated = 0
      for (const j of jobs) {
        try {
          await api.createJob(j)
          jobsCreated++
        } catch {
          // Already exists: keep seeding idempotent.
        }
      }
      for (const c of cands) {
        try {
          await api.createCandidate(c)
          candidatesCreated++
        } catch {
          // Already exists.
        }
      }
      for (const sc of cards) {
        try {
          await api.submitScorecard(sc.candidate, sc.input)
          scorecardsCreated++
        } catch {
          // Duplicate reviewer or candidate missing.
        }
      }
      return { jobs: jobsCreated, candidates: candidatesCreated, scorecards: scorecardsCreated }
    },
    watchTargets: candidateName => [
      { cluster: ctx.cluster, ref: jobOpeningsRef },
      { cluster: ctx.cluster, ref: candidatesRef, ...(candidateName ? { fieldSelector: `metadata.name=${candidateName}` } : {}) },
    ],
  }
  return api
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON error response.
  }
  if (!response.ok || body.error) {
    const message = body.error?.message || body.message || `${response.status} ${response.statusText}`.trim()
    throw new Error(message)
  }
  return body.result as T
}

export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  return String(error)
}
