import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  assignEndpoint,
  experimentsResource,
  integrationsEndpoint,
  metricsResource,
  overviewEndpoint,
  resultsEndpoint,
  sampleSizeEndpoint,
  type AssignmentResult,
  type CreateRolloutWorkItemInput,
  type CreateRolloutWorkItemResult,
  type EventInput,
  type Experiment,
  type ExperimentResults,
  type IntegrationsResponse,
  type MetricDefinition,
  type PublishReadoutInput,
  type PublishReadoutResult,
  type SampleSizeEstimate,
  type SyncWarehouseInput,
  type SyncWarehouseResult,
  type WorkspaceOverview,
} from './addon'
import type { ExperimentsContext } from './context'

export interface ConcludeInput {
  winningVariant?: string
  conclusionNotes?: string
}

export interface RecordEventInput {
  subjectId?: string
  variantKey?: string
  eventType?: 'exposure' | 'conversion'
  metricName?: string
  segment?: string
  value?: number
  occurredAt?: string
  events?: EventInput[]
}

export interface SampleSizeQuery {
  baselineRate: number
  mdePct: number
  confidenceLevel?: number
  power?: number
  variants?: number
  dailyTraffic?: number
  allocationPct?: number
}

export interface ExperimentsAPI {
  kube: KubeClient
  overview(): Promise<WorkspaceOverview>
  integrations(): Promise<IntegrationsResponse>
  sampleSize(query: SampleSizeQuery): Promise<SampleSizeEstimate>
  listExperiments(): Promise<Experiment[]>
  getExperiment(name: string): Promise<Experiment>
  createExperiment(exp: Experiment): Promise<Experiment>
  updateExperiment(exp: Experiment): Promise<Experiment>
  deleteExperiment(name: string, uid?: string): Promise<void>
  results(experiment: string): Promise<ExperimentResults>
  assign(experiment: string, subjectId: string): Promise<AssignmentResult>
  start(name: string): Promise<{ experiment: Experiment }>
  pause(name: string): Promise<{ experiment: Experiment }>
  conclude(name: string, input: ConcludeInput): Promise<{ experiment: Experiment }>
  recordEvents(name: string, input: RecordEventInput): Promise<{ recorded: number; results: ExperimentResults }>
  syncWarehouseMetrics(name: string, input: SyncWarehouseInput): Promise<SyncWarehouseResult>
  publishReadout(name: string, input: PublishReadoutInput): Promise<PublishReadoutResult>
  createRolloutWorkItem(name: string, input: CreateRolloutWorkItemInput): Promise<CreateRolloutWorkItemResult>
  listMetrics(): Promise<MetricDefinition[]>
  createMetric(metric: MetricDefinition): Promise<MetricDefinition>
  updateMetric(metric: MetricDefinition): Promise<MetricDefinition>
  deleteMetric(name: string, uid?: string): Promise<void>
  watchExperiments(name?: string): WatchTarget
  watchMetrics(): WatchTarget
}

export function experimentsAPI(ctx: Pick<ExperimentsContext, 'fetch' | 'cluster'>): ExperimentsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'experiments-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, name?: string, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v) params.set(k, v)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref, { name }) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(name: string, verb: string, input: unknown): Promise<T> => {
    const path = `${kubeResourcePath(ctx.cluster, experimentsResource, { name })}/${verb}`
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
    overview: () => getEndpoint<WorkspaceOverview>(overviewEndpoint),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint),
    sampleSize: q =>
      getEndpoint<SampleSizeEstimate>(sampleSizeEndpoint, undefined, {
        baselineRate: String(q.baselineRate),
        mdePct: String(q.mdePct),
        confidenceLevel: q.confidenceLevel !== undefined ? String(q.confidenceLevel) : undefined,
        power: q.power !== undefined ? String(q.power) : undefined,
        variants: q.variants !== undefined ? String(q.variants) : undefined,
        dailyTraffic: q.dailyTraffic !== undefined ? String(q.dailyTraffic) : undefined,
        allocationPct: q.allocationPct !== undefined ? String(q.allocationPct) : undefined,
      }),
    listExperiments: () => kube.listAll<Experiment>(experimentsResource),
    getExperiment: name => kube.get<Experiment>(experimentsResource, name),
    createExperiment: exp => kube.create<Experiment>(experimentsResource, exp),
    updateExperiment: exp => kube.update<Experiment>(experimentsResource, exp),
    async deleteExperiment(name, uid) {
      await kube.delete(experimentsResource, name, uid ? { preconditions: { uid } } : {})
    },
    results: experiment => getEndpoint<ExperimentResults>(resultsEndpoint, undefined, { experiment }),
    assign: (experiment, subjectId) => getEndpoint<AssignmentResult>(assignEndpoint, undefined, { experiment, subjectId }),
    start: name => postVerb<{ experiment: Experiment }>(name, 'start', {}),
    pause: name => postVerb<{ experiment: Experiment }>(name, 'pause', {}),
    conclude: (name, input) => postVerb<{ experiment: Experiment }>(name, 'conclude', input),
    recordEvents: (name, input) => postVerb<{ recorded: number; results: ExperimentResults }>(name, 'record-event', input),
    syncWarehouseMetrics: (name, input) => postVerb<SyncWarehouseResult>(name, 'sync-warehouse-metrics', input),
    publishReadout: (name, input) => postVerb<PublishReadoutResult>(name, 'publish-readout', input),
    createRolloutWorkItem: (name, input) => postVerb<CreateRolloutWorkItemResult>(name, 'create-rollout-workitem', input),
    listMetrics: () => kube.listAll<MetricDefinition>(metricsResource),
    createMetric: metric => kube.create<MetricDefinition>(metricsResource, metric),
    updateMetric: metric => kube.update<MetricDefinition>(metricsResource, metric),
    async deleteMetric(name, uid) {
      await kube.delete(metricsResource, name, uid ? { preconditions: { uid } } : {})
    },
    watchExperiments: name => ({ cluster: ctx.cluster, ref: experimentsResource, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    watchMetrics: () => ({ cluster: ctx.cluster, ref: metricsResource }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response: fall back to HTTP status text.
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
