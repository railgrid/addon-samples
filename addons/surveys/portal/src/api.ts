// All HTTP calls go through ctx.fetch so Console authentication and workspace
// scoping apply automatically. Every verb POST wraps its payload in {"input": ...}.
import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  campaignsRef,
  npsEndpoint,
  overviewEndpoint,
  responsesEndpoint,
  surveysRef,
  type Campaign,
  type NPSBreakdownData,
  type OverviewData,
  type Survey,
  type SurveyResponse,
} from './addon'
import type { SurveysContext } from './context'

export interface ResponsesQuery {
  survey?: string
  campaign?: string
  sentiment?: string
  segment?: string
  tag?: string
  q?: string
  limit?: number
}

export interface RecordResponseInput {
  score: number
  segment?: string
  respondent?: string
  campaignRef?: string
  comment?: string
  tags?: string[]
  source?: 'console' | 'mcp' | 'api'
  respondedAt?: string
}

export interface SurveysAPI {
  kube: KubeClient
  listSurveys(): Promise<Survey[]>
  getSurvey(name: string): Promise<Survey>
  createSurvey(survey: Survey): Promise<Survey>
  updateSurvey(survey: Survey): Promise<Survey>
  deleteSurvey(name: string, uid?: string): Promise<void>
  listCampaigns(): Promise<Campaign[]>
  createCampaign(campaign: Campaign): Promise<Campaign>
  updateCampaign(campaign: Campaign): Promise<Campaign>
  deleteCampaign(name: string, uid?: string): Promise<void>
  launchSurvey(name: string): Promise<{ name: string; state: string; launchedAt: string }>
  closeSurvey(name: string): Promise<{ name: string; state: string; closedAt: string }>
  recordResponse(surveyName: string, input: RecordResponseInput): Promise<{ response: SurveyResponse; score: number; total: number }>
  tagResponse(surveyName: string, id: string, tags: string[]): Promise<{ response: SurveyResponse }>
  overview(): Promise<OverviewData>
  nps(surveyName: string): Promise<NPSBreakdownData>
  responses(query?: ResponsesQuery): Promise<{ responses: SurveyResponse[]; count: number }>
  exportCSV(query?: ResponsesQuery): Promise<string>
  watchSurveys(name?: string): WatchTarget
  watchCampaigns(): WatchTarget
}

export function surveysAPI(ctx: Pick<SurveysContext, 'fetch' | 'cluster'>): SurveysAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'surveys-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | number | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined && value !== '') params.set(key, String(value))
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, input: Record<string, unknown> = {}): Promise<T> => {
    const path = `${kubeResourcePath(ctx.cluster, ref, { name })}/${verb}`
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(response)
  }

  return {
    kube,
    listSurveys: () => kube.listAll<Survey>(surveysRef),
    getSurvey: name => kube.get<Survey>(surveysRef, name),
    createSurvey: survey => kube.create<Survey>(surveysRef, survey),
    updateSurvey: survey => kube.update<Survey>(surveysRef, survey),
    async deleteSurvey(name, uid) {
      await kube.delete(surveysRef, name, uid ? { preconditions: { uid } } : {})
    },
    listCampaigns: () => kube.listAll<Campaign>(campaignsRef),
    createCampaign: campaign => kube.create<Campaign>(campaignsRef, campaign),
    updateCampaign: campaign => kube.update<Campaign>(campaignsRef, campaign),
    async deleteCampaign(name, uid) {
      await kube.delete(campaignsRef, name, uid ? { preconditions: { uid } } : {})
    },
    launchSurvey: name => postVerb(surveysRef, name, 'launch', {}),
    closeSurvey: name => postVerb(surveysRef, name, 'close', {}),
    recordResponse: (surveyName, input) => postVerb(surveysRef, surveyName, 'record-response', input as unknown as Record<string, unknown>),
    tagResponse: (surveyName, id, tags) => postVerb(surveysRef, surveyName, 'tag-response', { id, tags }),
    overview: () => getEndpoint<OverviewData>(overviewEndpoint, {}),
    nps: surveyName => getEndpoint<NPSBreakdownData>(npsEndpoint, { survey: surveyName }),
    responses: (query = {}) =>
      getEndpoint<{ responses: SurveyResponse[]; count: number }>(responsesEndpoint, {
        survey: query.survey,
        campaign: query.campaign,
        sentiment: query.sentiment,
        segment: query.segment,
        tag: query.tag,
        q: query.q,
        limit: query.limit ?? 100,
      }),
    async exportCSV(query = {}) {
      const params = new URLSearchParams()
      for (const [key, value] of Object.entries({ ...query, format: 'csv' })) {
        if (value !== undefined && value !== '') params.set(key, String(value))
      }
      const path = `${kubeResourcePath(ctx.cluster, responsesEndpoint)}?${params.toString()}`
      const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'text/csv' } })
      if (!res.ok) {
        const text = await res.text()
        throw new Error(text || `${res.status} ${res.statusText}`.trim())
      }
      return res.text()
    },
    watchSurveys: name => ({ cluster: ctx.cluster, ref: surveysRef, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    watchCampaigns: () => ({ cluster: ctx.cluster, ref: campaignsRef }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response: fall back to status line.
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
