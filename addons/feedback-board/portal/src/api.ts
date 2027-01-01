import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  changelogEntries,
  commentsEndpoint,
  featureRequests,
  feedbackBoards,
  integrationsEndpoint,
  leaderboardEndpoint,
  roadmapEndpoint,
  votesEndpoint,
  type ChangelogEntry,
  type Comment,
  type FeatureRequest,
  type FeedbackBoard,
  type IntegrationsResponse,
  type LeaderboardSort,
  type LeaderboardSummary,
  type PromoteFactoryResult,
  type RequestStatus,
  type RequestSummary,
  type RoadmapData,
  type Vote,
  type WorksuitePRDResult,
} from './addon'
import type { FeedbackContext } from './context'

export interface LeaderboardQuery {
  board?: string
  status?: string
  sort?: LeaderboardSort
  q?: string
}

export interface VoteInput {
  voterId?: string
  voterEmail?: string
  accountName?: string
  arrCents?: number
}

export interface CommentInput {
  author?: string
  body: string
  isOfficial?: boolean
}

export interface TransitionInput {
  status: RequestStatus
  targetQuarter?: string
}

export interface CreatePRDDocInput {
  title?: string
  libraryName?: string
  notes?: string
}

export interface PromoteFactoryInput {
  pipelineRef?: string
  title?: string
  notes?: string
  acceptanceCriteria?: string[]
}

export interface FeedbackAPI {
  kube: KubeClient
  leaderboard(query?: LeaderboardQuery): Promise<{ items: RequestSummary[]; summary: LeaderboardSummary }>
  roadmap(): Promise<RoadmapData>
  integrations(): Promise<IntegrationsResponse>
  votes(params: { requestUID?: string; request?: string }): Promise<{ votes: Vote[] }>
  comments(params: { requestUID?: string; request?: string }): Promise<{ comments: Comment[] }>
  listBoards(): Promise<FeedbackBoard[]>
  createBoard(board: FeedbackBoard): Promise<FeedbackBoard>
  deleteBoard(name: string, uid?: string): Promise<void>
  listRequests(): Promise<FeatureRequest[]>
  getRequest(name: string): Promise<FeatureRequest>
  createRequest(req: FeatureRequest): Promise<FeatureRequest>
  deleteRequest(name: string, uid?: string): Promise<void>
  createChangelog(entry: ChangelogEntry): Promise<ChangelogEntry>
  deleteChangelog(name: string, uid?: string): Promise<void>
  vote(name: string, input?: VoteInput): Promise<{ request: string; vote: Vote; score: string }>
  unvote(name: string, input?: { voterId?: string }): Promise<{ request: string; removed: boolean; score: string }>
  comment(name: string, input: CommentInput): Promise<{ comment: Comment }>
  transition(name: string, input: TransitionInput): Promise<{ request: string; status: RequestStatus; targetQuarter?: string }>
  createPRDDoc(name: string, input?: CreatePRDDocInput): Promise<WorksuitePRDResult>
  promoteToFactory(name: string, input?: PromoteFactoryInput): Promise<PromoteFactoryResult>
  watchRequests(name?: string): WatchTarget
  watchBoards(): WatchTarget
  watchChangelog(): WatchTarget
}

export function feedbackAPI(ctx: Pick<FeedbackContext, 'fetch' | 'cluster'>): FeedbackAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'feedback-board-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v) params.set(k, v)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  // ALL verb POST calls MUST wrap payloads in {"input": ...} for sdk/addon.Input!
  const postVerb = async <T>(name: string, verb: string, body: Record<string, unknown> = {}): Promise<T> => {
    const path = `${kubeResourcePath(ctx.cluster, featureRequests, { name })}/${verb}`
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ input: body }),
    })
    return endpointResult<T>(response)
  }

  return {
    kube,
    leaderboard: (query = {}) => getEndpoint(leaderboardEndpoint, { board: query.board, status: query.status, sort: query.sort, q: query.q }),
    roadmap: () => getEndpoint(roadmapEndpoint),
    integrations: () => getEndpoint(integrationsEndpoint),
    votes: params => getEndpoint(votesEndpoint, { requestUID: params.requestUID, request: params.request }),
    comments: params => getEndpoint(commentsEndpoint, { requestUID: params.requestUID, request: params.request }),
    listBoards: () => kube.listAll<FeedbackBoard>(feedbackBoards),
    createBoard: board => kube.create<FeedbackBoard>(feedbackBoards, board),
    async deleteBoard(name, uid) {
      await kube.delete(feedbackBoards, name, uid ? { preconditions: { uid } } : {})
    },
    listRequests: () => kube.listAll<FeatureRequest>(featureRequests),
    getRequest: name => kube.get<FeatureRequest>(featureRequests, name),
    createRequest: req => kube.create<FeatureRequest>(featureRequests, req),
    async deleteRequest(name, uid) {
      await kube.delete(featureRequests, name, uid ? { preconditions: { uid } } : {})
    },
    createChangelog: entry => kube.create<ChangelogEntry>(changelogEntries, entry),
    async deleteChangelog(name, uid) {
      await kube.delete(changelogEntries, name, uid ? { preconditions: { uid } } : {})
    },
    vote: (name, input = {}) => postVerb(name, 'vote', { ...input }),
    unvote: (name, input = {}) => postVerb(name, 'unvote', { ...input }),
    comment: (name, input) => postVerb(name, 'comment', { ...input }),
    transition: (name, input) => postVerb(name, 'transition', { ...input }),
    createPRDDoc: (name, input = {}) => postVerb(name, 'create-prd-doc', { ...input }),
    promoteToFactory: (name, input = {}) => postVerb(name, 'promote-to-factory', { ...input }),
    watchRequests: name => ({ cluster: ctx.cluster, ref: featureRequests, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    watchBoards: () => ({ cluster: ctx.cluster, ref: feedbackBoards }),
    watchChangelog: () => ({ cluster: ctx.cluster, ref: changelogEntries }),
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
