// Every request of the add-on's pages goes through ctx.fetch.
import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  exportEndpoint,
  GROUP,
  integrationsEndpoint,
  journeyDetailEndpoint,
  onboardingJourneys,
  onboardingPlans,
  overviewEndpoint,
  tasksEndpoint,
  VERSION,
  type IntegrationsData,
  type JourneyDetailData,
  type JourneyMetrics,
  type JourneyState,
  type MaterializedTask,
  type OnboardingJourney,
  type OnboardingKind,
  type OnboardingPlan,
  type OverviewData,
  type TaskStatus,
  type TasksResponse,
} from './addon'
import type { OnboardingContext } from './context'

export interface StartJourneyInput {
  name?: string
  subjectName: string
  subjectEmail?: string
  kind?: OnboardingKind
  department?: string
  managerEmail?: string
  buddyEmail?: string
  startDate?: string
  targetDate?: string
  state?: JourneyState
  notes?: string
  repositoryRef?: string
  crmAccountRef?: string
}

export interface GenerateWelcomeDocInput {
  libraryName?: string
  title?: string
  customNotes?: string
}

export interface GenerateWelcomeDocResult {
  available: boolean
  message?: string
  documentRef?: string
  libraryName?: string
  title?: string
  previewMarkdown?: string
  journey?: OnboardingJourney
}

export interface ProvisionSandboxInput {
  template: string
  namePrefix?: string
  values?: Record<string, unknown>
}

export interface ProvisionSandboxResult {
  available: boolean
  message?: string
  instanceRef?: string
  template?: string
  journey?: OnboardingJourney
}

export interface UpdateTaskInput {
  taskKey: string
  status: TaskStatus
  note?: string
  overrideReason?: string
}

export interface ReassignTaskInput {
  taskKey: string
  assigneeEmail?: string
  dueDate?: string
}

export interface SetJourneyStateInput {
  state: JourneyState
  overrideReason?: string
  notes?: string
}

export interface TasksQuery {
  journey?: string
  status?: string
  phase?: string
  assignee?: string
  overdue?: boolean
  search?: string
  limit?: number
}

export interface OnboardingAPI {
  kube: KubeClient
  listPlans(): Promise<OnboardingPlan[]>
  getPlan(name: string): Promise<OnboardingPlan>
  createPlan(plan: OnboardingPlan): Promise<OnboardingPlan>
  deletePlan(name: string, uid?: string): Promise<void>
  listJourneys(): Promise<OnboardingJourney[]>
  deleteJourney(name: string, uid?: string): Promise<void>
  // Read endpoints
  overview(): Promise<OverviewData>
  journeyDetail(name: string): Promise<JourneyDetailData>
  tasks(query?: TasksQuery): Promise<TasksResponse>
  integrations(): Promise<IntegrationsData>
  exportCSV(): Promise<string>
  // Verbs (all POST {"input": ...})
  startJourney(planName: string, input: StartJourneyInput): Promise<{ journey: OnboardingJourney; tasks: MaterializedTask[]; metrics: JourneyMetrics }>
  updateTask(journeyName: string, input: UpdateTaskInput): Promise<{ task: MaterializedTask; metrics: JourneyMetrics }>
  reassignTask(journeyName: string, input: ReassignTaskInput): Promise<{ task: MaterializedTask; metrics: JourneyMetrics }>
  setJourneyState(journeyName: string, input: SetJourneyStateInput): Promise<{ journey: OnboardingJourney; metrics: JourneyMetrics }>
  generateWelcomeDoc(journeyName: string, input: GenerateWelcomeDocInput): Promise<GenerateWelcomeDocResult>
  provisionSandbox(journeyName: string, input: ProvisionSandboxInput): Promise<ProvisionSandboxResult>
  // Watch targets
  watchPlans(): WatchTarget
  watchJourneys(name?: string): WatchTarget
}

export function onboardingAPI(ctx: Pick<OnboardingContext, 'fetch' | 'cluster'>): OnboardingAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'onboarding-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, name: string | undefined, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value) params.set(key, value)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref, { name }) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const callVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, input: unknown): Promise<T> => {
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
    listPlans: () => kube.listAll<OnboardingPlan>(onboardingPlans),
    getPlan: name => kube.get<OnboardingPlan>(onboardingPlans, name),
    createPlan: plan =>
      kube.create<OnboardingPlan>(onboardingPlans, {
        ...plan,
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'OnboardingPlan',
      }),
    async deletePlan(name, uid) {
      await kube.delete(onboardingPlans, name, uid ? { preconditions: { uid } } : {})
    },
    listJourneys: () => kube.listAll<OnboardingJourney>(onboardingJourneys),
    async deleteJourney(name, uid) {
      await kube.delete(onboardingJourneys, name, uid ? { preconditions: { uid } } : {})
    },
    overview: () => getEndpoint<OverviewData>(overviewEndpoint, undefined),
    journeyDetail: name => getEndpoint<JourneyDetailData>(journeyDetailEndpoint, name),
    integrations: () => getEndpoint<IntegrationsData>(integrationsEndpoint, undefined),
    tasks: (query = {}) =>
      getEndpoint<TasksResponse>(tasksEndpoint, undefined, {
        journey: query.journey,
        status: query.status,
        phase: query.phase,
        assignee: query.assignee,
        overdue: query.overdue ? 'true' : undefined,
        search: query.search,
        limit: query.limit ? String(query.limit) : undefined,
      }),
    async exportCSV() {
      const path = kubeResourcePath(ctx.cluster, exportEndpoint, {})
      const response = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'text/csv' } })
      const text = await response.text()
      if (!response.ok) {
        throw new Error(text || `${response.status} ${response.statusText}`.trim())
      }
      return text
    },
    startJourney: (planName, input) => callVerb(onboardingPlans, planName, 'start-journey', input),
    updateTask: (journeyName, input) => callVerb(onboardingJourneys, journeyName, 'update-task', input),
    reassignTask: (journeyName, input) => callVerb(onboardingJourneys, journeyName, 'reassign-task', input),
    setJourneyState: (journeyName, input) => callVerb(onboardingJourneys, journeyName, 'set-journey-state', input),
    generateWelcomeDoc: (journeyName, input) => callVerb(onboardingJourneys, journeyName, 'generate-welcome-doc', input),
    provisionSandbox: (journeyName, input) => callVerb(onboardingJourneys, journeyName, 'provision-sandbox', input),
    watchPlans: () => ({ cluster: ctx.cluster, ref: onboardingPlans }),
    watchJourneys: name => ({ cluster: ctx.cluster, ref: onboardingJourneys, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response body.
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
