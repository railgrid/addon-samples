import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  blockersEndpoint,
  checkinPrompts,
  digestEndpoint,
  exportEndpoint,
  overviewEndpoint,
  standupTeams,
  teamDetailEndpoint,
  type BlockerSummary,
  type CheckinPrompt,
  type DigestResponse,
  type OverviewResponse,
  type StandupEntry,
  type StandupTeam,
  type TeamDetailResponse,
} from './addon'
import type { StandupsContext } from './context'

export interface SubmitCheckinPayload {
  promptName?: string
  entryDate?: string
  authorName?: string
  authorEmail: string
  yesterday?: string
  today?: string
  blockerText?: string
  mood: number
  answers?: Record<string, string>
}

export interface EscalateBlockerPayload {
  entryId: string
  owner?: string
}

export interface ResolveBlockerPayload {
  entryId: string
  resolution?: string
}

export interface StandupsAPI {
  kube: KubeClient
  listTeams(): Promise<StandupTeam[]>
  getTeam(name: string): Promise<StandupTeam>
  createTeam(team: StandupTeam): Promise<StandupTeam>
  updateTeam(team: StandupTeam): Promise<StandupTeam>
  deleteTeam(name: string, uid?: string): Promise<void>

  listPrompts(): Promise<CheckinPrompt[]>
  createPrompt(prompt: CheckinPrompt): Promise<CheckinPrompt>
  updatePrompt(prompt: CheckinPrompt): Promise<CheckinPrompt>
  deletePrompt(name: string, uid?: string): Promise<void>

  overview(date?: string): Promise<OverviewResponse>
  teamDetail(name: string, opts?: { date?: string; days?: number }): Promise<TeamDetailResponse>
  blockers(opts?: { status?: string; team?: string; limit?: number }): Promise<BlockerSummary>
  digest(opts?: { from?: string; to?: string; team?: string }): Promise<DigestResponse>
  exportCSV(opts?: { from?: string; to?: string; team?: string }): Promise<string>

  submitCheckin(teamName: string, input: SubmitCheckinPayload): Promise<{ entry: StandupEntry }>
  escalateBlocker(teamName: string, input: EscalateBlockerPayload): Promise<{ entry: StandupEntry }>
  resolveBlocker(teamName: string, input: ResolveBlockerPayload): Promise<{ entry: StandupEntry }>

  watchTargets(): WatchTarget[]
}

export function standupsAPI(ctx: Pick<StandupsContext, 'fetch' | 'cluster'>): StandupsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'standups-portal' })

  const buildQuery = (query: Record<string, string | number | undefined>): string => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v !== undefined && v !== '') params.set(k, String(v))
    }
    const qs = params.toString()
    return qs ? `?${qs}` : ''
  }

  const endpoint = async <T>(ref: KubeResourceRef, name: string | undefined, query: Record<string, string | number | undefined> = {}): Promise<T> => {
    const path = kubeResourcePath(ctx.cluster, ref, { name }) + buildQuery(query)
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(teamName: string, verb: string, input: unknown): Promise<T> => {
    const path = kube.verbPath(standupTeams, teamName, verb)
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(response)
  }

  return {
    kube,
    listTeams: () => kube.listAll<StandupTeam>(standupTeams),
    getTeam: name => kube.get<StandupTeam>(standupTeams, name),
    createTeam: team => kube.create<StandupTeam>(standupTeams, team),
    updateTeam: team => kube.update<StandupTeam>(standupTeams, team),
    async deleteTeam(name, uid) {
      await kube.delete(standupTeams, name, uid ? { preconditions: { uid } } : {})
    },

    listPrompts: () => kube.listAll<CheckinPrompt>(checkinPrompts),
    createPrompt: prompt => kube.create<CheckinPrompt>(checkinPrompts, prompt),
    updatePrompt: prompt => kube.update<CheckinPrompt>(checkinPrompts, prompt),
    async deletePrompt(name, uid) {
      await kube.delete(checkinPrompts, name, uid ? { preconditions: { uid } } : {})
    },

    overview: date => endpoint<OverviewResponse>(overviewEndpoint, undefined, { date }),
    teamDetail: (name, opts = {}) => endpoint<TeamDetailResponse>(teamDetailEndpoint, name, { date: opts.date, days: opts.days }),
    blockers: (opts = {}) => endpoint<BlockerSummary>(blockersEndpoint, undefined, { status: opts.status, team: opts.team, limit: opts.limit }),
    digest: (opts = {}) => endpoint<DigestResponse>(digestEndpoint, undefined, { from: opts.from, to: opts.to, team: opts.team }),
    async exportCSV(opts = {}) {
      const path = kubeResourcePath(ctx.cluster, exportEndpoint) + buildQuery({ from: opts.from, to: opts.to, team: opts.team })
      const response = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'text/csv' } })
      if (!response.ok) {
        const text = await response.text()
        let message = `${response.status} ${response.statusText}`.trim()
        try {
          const parsed = JSON.parse(text) as { error?: { message?: string }; message?: string }
          message = parsed.error?.message || parsed.message || message
        } catch {
          if (text) message = text
        }
        throw new Error(message)
      }
      return response.text()
    },

    submitCheckin: (teamName, input) => postVerb<{ entry: StandupEntry }>(teamName, 'submit-checkin', input),
    escalateBlocker: (teamName, input) => postVerb<{ entry: StandupEntry }>(teamName, 'escalate-blocker', input),
    resolveBlocker: (teamName, input) => postVerb<{ entry: StandupEntry }>(teamName, 'resolve-blocker', input),

    watchTargets: () => [
      { cluster: ctx.cluster, ref: standupTeams },
      { cluster: ctx.cluster, ref: checkinPrompts },
    ],
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // non-JSON error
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
