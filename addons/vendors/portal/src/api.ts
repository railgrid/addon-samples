import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  exportEndpoint,
  integrationsEndpoint,
  overviewEndpoint,
  reviewDetailEndpoint,
  securityReviewsRef,
  vendorDetailEndpoint,
  vendorsRef,
  type Assessment,
  type AssessmentResult,
  type IntegrationsResponse,
  type OverviewResponse,
  type RemediationStatus,
  type ReviewDetailResponse,
  type ReviewSummary,
  type ReviewType,
  type RiskTier,
  type SecurityReview,
  type Vendor,
  type VendorDetailResponse,
  type WorksuiteRiskMemoResult,
} from './addon'
import type { VendorsContext } from './context'

export interface StartReviewInput {
  title?: string
  reviewType?: ReviewType
  reviewerEmail?: string
  targetDate?: string
  summary?: string
}

export interface RecordAssessmentInput {
  controlCode: string
  result: AssessmentResult
  severity?: RiskTier
  findingNote?: string
  remediationDue?: string
  remediationStatus?: RemediationStatus
}

export interface CompleteReviewInput {
  status: 'approved' | 'conditional' | 'rejected'
  summary?: string
  conditionsNote?: string
  overrideReason?: string
}

export interface UpdateRemediationInput {
  controlCode: string
  remediationStatus: 'open' | 'mitigated' | 'accepted'
  findingNote?: string
  remediationDue?: string
}

export interface PublishRiskMemoInput {
  title?: string
  libraryName?: string
  notes?: string
}

export interface VendorsAPI {
  kube: KubeClient
  overview(): Promise<OverviewResponse>
  integrations(): Promise<IntegrationsResponse>
  vendorDetail(name: string): Promise<VendorDetailResponse>
  reviewDetail(name: string): Promise<ReviewDetailResponse>
  exportCsv(): Promise<string>
  listVendors(): Promise<Vendor[]>
  createVendor(vendor: Vendor): Promise<Vendor>
  updateVendor(vendor: Vendor): Promise<Vendor>
  deleteVendor(name: string, uid?: string): Promise<void>
  deleteReview(name: string, uid?: string): Promise<void>
  startReview(vendorName: string, input: StartReviewInput): Promise<{ review: SecurityReview; assessments: Assessment[]; summary: ReviewSummary }>
  recordAssessment(reviewName: string, input: RecordAssessmentInput): Promise<{ assessment: Assessment; summary: ReviewSummary }>
  completeReview(reviewName: string, input: CompleteReviewInput): Promise<{ review: SecurityReview; summary: ReviewSummary }>
  updateRemediation(reviewName: string, input: UpdateRemediationInput): Promise<{ assessment: Assessment; summary: ReviewSummary }>
  publishRiskMemo(reviewName: string, input?: PublishRiskMemoInput): Promise<WorksuiteRiskMemoResult>
  watchTargets(): WatchTarget[]
}

export function vendorsAPI(ctx: Pick<VendorsContext, 'fetch' | 'cluster'>): VendorsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'vendors-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, name?: string): Promise<T> => {
    const path = kubeResourcePath(ctx.cluster, ref, name ? { name } : {})
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, input: unknown): Promise<T> => {
    const path = kube.verbPath(ref, name, verb)
    return endpointResult<T>(
      await ctx.fetch(path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify({ input }),
      }),
    )
  }

  return {
    kube,
    overview: () => getEndpoint<OverviewResponse>(overviewEndpoint),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint),
    vendorDetail: name => getEndpoint<VendorDetailResponse>(vendorDetailEndpoint, name),
    reviewDetail: name => getEndpoint<ReviewDetailResponse>(reviewDetailEndpoint, name),
    async exportCsv() {
      const path = kubeResourcePath(ctx.cluster, exportEndpoint, {})
      const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'text/csv' } })
      if (!res.ok) {
        const text = await res.text()
        throw new Error(text || `${res.status} ${res.statusText}`.trim())
      }
      return res.text()
    },
    listVendors: () => kube.listAll<Vendor>(vendorsRef),
    createVendor: vendor => kube.create<Vendor>(vendorsRef, vendor),
    updateVendor: vendor => kube.update<Vendor>(vendorsRef, vendor),
    async deleteVendor(name, uid) {
      await kube.delete(vendorsRef, name, uid ? { preconditions: { uid } } : {})
    },
    async deleteReview(name, uid) {
      await kube.delete(securityReviewsRef, name, uid ? { preconditions: { uid } } : {})
    },
    startReview: (vendorName, input) => postVerb(vendorsRef, vendorName, 'start-review', input),
    recordAssessment: (reviewName, input) => postVerb(securityReviewsRef, reviewName, 'record-assessment', input),
    completeReview: (reviewName, input) => postVerb(securityReviewsRef, reviewName, 'complete-review', input),
    updateRemediation: (reviewName, input) => postVerb(securityReviewsRef, reviewName, 'update-remediation', input),
    publishRiskMemo: (reviewName, input = {}) => postVerb(securityReviewsRef, reviewName, 'publish-risk-memo', input),
    watchTargets: () => [
      { cluster: ctx.cluster, ref: vendorsRef },
      { cluster: ctx.cluster, ref: securityReviewsRef },
    ],
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // non-JSON response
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
