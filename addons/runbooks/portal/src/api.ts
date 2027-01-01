// All HTTP requests for the runbooks portal go through ctx.fetch.
import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  executionDetailEndpoint,
  executionsRef,
  exportEndpoint,
  historyEndpoint,
  integrationsEndpoint,
  overviewEndpoint,
  runbooksRef,
  type AutomateStepWorkItemResult,
  type Environment,
  type ExecutionDetailResponse,
  type ExecutionState,
  type HistoryResponse,
  type IntegrationsResponse,
  type OverviewResponse,
  type PublishAuditDocResult,
  type Runbook,
  type RunbookExecution,
  type StepProgress,
  type StepRun,
  type StepStatus,
  type TargetKind,
} from './addon'
import type { RunbooksContext } from './context'

export interface HistoryQuery {
  runbook?: string
  state?: string
  environment?: string
  severity?: string
  service?: string
  category?: string
  q?: string
  limit?: number
}

export interface StartExecutionInput {
  title?: string
  incidentRef?: string
  environment?: Environment
  triggeredBy?: string
  targetKind?: TargetKind
  targetName?: string
  targetLabel?: string
}

export interface PublishAuditDocInput {
  library?: string
  title?: string
  rootCause?: string
  followUpActions?: string
  includeCommands?: boolean
}

export interface AutomateStepWorkItemInput {
  stepId?: string
  pipelineRef?: string
  title?: string
  notes?: string
  targetKind?: TargetKind
  targetName?: string
  acceptanceCriteria?: string[]
}

export interface CloneRunbookInput {
  newName?: string
  title?: string
  owner?: string
}

export interface UpdateStepInput {
  stepId?: string
  stepOrder?: number
  status: Exclude<StepStatus, 'pending'>
  operator?: string
  outputNote?: string
  overrideReason?: string
}

export interface CompleteExecutionInput {
  state: Exclude<ExecutionState, 'running'>
  summary?: string
  abortReason?: string
}

export interface RunbooksAPI {
  kube: KubeClient
  listRunbooks(): Promise<Runbook[]>
  getRunbook(name: string): Promise<Runbook>
  createRunbook(rb: Runbook): Promise<Runbook>
  updateRunbook(rb: Runbook): Promise<Runbook>
  deleteRunbook(name: string, uid?: string): Promise<void>
  deleteExecution(name: string, uid?: string): Promise<void>

  overview(): Promise<OverviewResponse>
  executionDetail(name: string): Promise<ExecutionDetailResponse>
  history(query?: HistoryQuery): Promise<HistoryResponse>
  integrations(): Promise<IntegrationsResponse>
  exportCSV(query?: HistoryQuery & { kind?: 'history' | 'execution'; name?: string }): Promise<string>

  startExecution(runbookName: string, input: StartExecutionInput): Promise<{ execution: RunbookExecution; steps: StepRun[] }>
  cloneRunbook(runbookName: string, input: CloneRunbookInput): Promise<{ runbook: Runbook }>
  updateStep(executionName: string, input: UpdateStepInput): Promise<{ step: StepRun; progress: StepProgress; execution: RunbookExecution }>
  completeExecution(executionName: string, input: CompleteExecutionInput): Promise<{ execution: RunbookExecution; progress: StepProgress }>
  publishAuditDoc(executionName: string, input: PublishAuditDocInput): Promise<PublishAuditDocResult>
  automateStepWorkItem(runbookName: string, input: AutomateStepWorkItemInput): Promise<AutomateStepWorkItemResult>

  watchRunbooks(): WatchTarget
  watchExecutions(name?: string): WatchTarget
}

export function runbooksAPI(ctx: Pick<RunbooksContext, 'fetch' | 'cluster'>): RunbooksAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'runbooks-portal' })

  const buildPath = (ref: KubeResourceRef, name: string | undefined, query: Record<string, string | number | undefined>) => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined && value !== '') params.set(key, String(value))
    }
    const qs = params.toString()
    return kubeResourcePath(ctx.cluster, ref, { name }) + (qs ? `?${qs}` : '')
  }

  const getEndpoint = async <T>(ref: KubeResourceRef, name: string | undefined, query: Record<string, string | number | undefined>): Promise<T> => {
    const response = await ctx.fetch(buildPath(ref, name, query), {
      method: 'GET',
      headers: { Accept: 'application/json' },
    })
    return endpointResult<T>(response)
  }

  // Every verb POST strictly wraps its payload in {"input": ...} per sdk/addon.Input.
  const callVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, input: unknown): Promise<T> => {
    const response = await ctx.fetch(kube.verbPath(ref, name, verb), {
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
    listRunbooks: () => kube.listAll<Runbook>(runbooksRef),
    getRunbook: name => kube.get<Runbook>(runbooksRef, name),
    createRunbook: rb => kube.create<Runbook>(runbooksRef, rb),
    updateRunbook: rb => kube.update<Runbook>(runbooksRef, rb),
    async deleteRunbook(name, uid) {
      await kube.delete(runbooksRef, name, uid ? { preconditions: { uid } } : {})
    },
    async deleteExecution(name, uid) {
      await kube.delete(executionsRef, name, uid ? { preconditions: { uid } } : {})
    },

    overview: () => getEndpoint<OverviewResponse>(overviewEndpoint, undefined, {}),
    executionDetail: name => getEndpoint<ExecutionDetailResponse>(executionDetailEndpoint, name, {}),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint, undefined, {}),
    history: (query = {}) =>
      getEndpoint<HistoryResponse>(historyEndpoint, undefined, {
        runbook: query.runbook,
        state: query.state,
        environment: query.environment,
        severity: query.severity,
        service: query.service,
        category: query.category,
        q: query.q,
        limit: query.limit,
      }),
    async exportCSV(query = {}) {
      const path = buildPath(exportEndpoint, undefined, {
        kind: query.kind,
        name: query.name,
        runbook: query.runbook,
        state: query.state,
        environment: query.environment,
        severity: query.severity,
        service: query.service,
        category: query.category,
        q: query.q,
      })
      const response = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'text/csv' } })
      if (!response.ok) {
        const text = await response.text()
        throw new Error(text || `${response.status} ${response.statusText}`.trim())
      }
      return response.text()
    },

    startExecution: (runbookName, input) => callVerb(runbooksRef, runbookName, 'start-execution', input),
    cloneRunbook: (runbookName, input) => callVerb(runbooksRef, runbookName, 'clone-runbook', input),
    updateStep: (executionName, input) => callVerb(executionsRef, executionName, 'update-step', input),
    completeExecution: (executionName, input) => callVerb(executionsRef, executionName, 'complete-execution', input),
    publishAuditDoc: (executionName, input) => callVerb(executionsRef, executionName, 'publish-audit-doc', input),
    automateStepWorkItem: (runbookName, input) => callVerb(runbooksRef, runbookName, 'automate-step-workitem', input),

    watchRunbooks: () => ({ cluster: ctx.cluster, ref: runbooksRef }),
    watchExecutions: name => ({ cluster: ctx.cluster, ref: executionsRef, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response body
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

export function triggerCSVDownload(content: string, filename: string): void {
  const blob = new Blob([content], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}
