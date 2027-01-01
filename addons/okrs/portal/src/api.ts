import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import {
  alignmentEndpoint,
  checkinsEndpoint,
  cyclesRef,
  integrationsEndpoint,
  keyResultsRef,
  objectivesRef,
  overviewEndpoint,
  type AlignmentData,
  type Checkin,
  type Confidence,
  type Cycle,
  type IntegrationsResponse,
  type KeyResult,
  type Objective,
  type ObjectiveState,
  type OverviewData,
  type WorksuiteDocResult,
} from './addon'
import type { OKRsContext } from './context'

export interface CheckinInput {
  value: number
  confidence?: Confidence
  note?: string
}

export interface CheckinResult {
  checkin: Checkin
  keyResult: string
  progressPct: number
  status: string
  objectiveProgressPct: number
}

export interface CloseCycleResult {
  cycle: string
  state: string
  snapshot: {
    objectiveCount: number
    keyResultCount: number
    avgProgressPct: number
    atRiskCount: number
  }
}

export interface OKRsAPI {
  kube: KubeClient
  overview(): Promise<OverviewData>
  alignment(cycle?: string): Promise<AlignmentData>
  integrations(): Promise<IntegrationsResponse>
  checkins(query?: { kr?: string; objective?: string; limit?: number }): Promise<{ checkins: Checkin[] }>
  listCycles(): Promise<Cycle[]>
  createCycle(cycle: Cycle): Promise<Cycle>
  updateCycle(cycle: Cycle): Promise<Cycle>
  deleteCycle(name: string): Promise<void>
  closeCycle(name: string): Promise<CloseCycleResult>
  publishCycleQbr(name: string, library?: string): Promise<WorksuiteDocResult>
  listObjectives(): Promise<Objective[]>
  getObjective(name: string): Promise<Objective>
  createObjective(obj: Objective): Promise<Objective>
  updateObjective(obj: Objective): Promise<Objective>
  deleteObjective(name: string): Promise<void>
  updateObjectiveStatus(name: string, state: ObjectiveState): Promise<{ objective: string; state: ObjectiveState }>
  publishObjectiveQbr(name: string, library?: string): Promise<WorksuiteDocResult>
  listKeyResults(): Promise<KeyResult[]>
  createKeyResult(kr: KeyResult): Promise<KeyResult>
  deleteKeyResult(name: string): Promise<void>
  checkinKeyResult(name: string, input: CheckinInput): Promise<CheckinResult>
}

export function okrsAPI(ctx: Pick<OKRsContext, 'fetch' | 'cluster'>): OKRsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'okrs-portal' })

  const endpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value) params.set(key, value)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  // Every verb POST body MUST be wrapped in {"input": ...} for addon.Input.
  const verb = async <T>(ref: KubeResourceRef, name: string, verbName: string, input: unknown): Promise<T> => {
    const path = `${kubeResourcePath(ctx.cluster, ref, { name })}/${encodeURIComponent(verbName)}`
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
    overview: () => endpoint<OverviewData>(overviewEndpoint),
    alignment: cycle => endpoint<AlignmentData>(alignmentEndpoint, { cycle }),
    integrations: () => endpoint<IntegrationsResponse>(integrationsEndpoint),
    checkins: (query = {}) =>
      endpoint<{ checkins: Checkin[] }>(checkinsEndpoint, {
        kr: query.kr,
        objective: query.objective,
        limit: query.limit ? String(query.limit) : undefined,
      }),
    listCycles: () => kube.listAll<Cycle>(cyclesRef),
    createCycle: cycle => kube.create<Cycle>(cyclesRef, cycle),
    updateCycle: cycle => kube.update<Cycle>(cyclesRef, cycle),
    async deleteCycle(name) {
      await kube.delete(cyclesRef, name)
    },
    closeCycle: name => verb<CloseCycleResult>(cyclesRef, name, 'close-cycle', {}),
    publishCycleQbr: (name, library) =>
      verb<WorksuiteDocResult>(cyclesRef, name, 'publish-qbr-doc', library ? { library } : {}),
    listObjectives: () => kube.listAll<Objective>(objectivesRef),
    getObjective: name => kube.get<Objective>(objectivesRef, name),
    createObjective: obj => kube.create<Objective>(objectivesRef, obj),
    updateObjective: obj => kube.update<Objective>(objectivesRef, obj),
    async deleteObjective(name) {
      await kube.delete(objectivesRef, name)
    },
    updateObjectiveStatus: (name, state) =>
      verb<{ objective: string; state: ObjectiveState }>(objectivesRef, name, 'update-status', { state }),
    publishObjectiveQbr: (name, library) =>
      verb<WorksuiteDocResult>(objectivesRef, name, 'publish-qbr-doc', library ? { library } : {}),
    listKeyResults: () => kube.listAll<KeyResult>(keyResultsRef),
    createKeyResult: kr => kube.create<KeyResult>(keyResultsRef, kr),
    async deleteKeyResult(name) {
      await kube.delete(keyResultsRef, name)
    },
    checkinKeyResult: (name, input) => verb<CheckinResult>(keyResultsRef, name, 'checkin', input),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON error response; fall back to HTTP status.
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
