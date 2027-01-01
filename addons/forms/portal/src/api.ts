// Every HTTP request from the forms add-on console pages, routed strictly
// through ctx.fetch (authenticated by the Console host). All verb POST calls
// wrap their payload in the sdk/addon.Input {"input": ...} envelope.
import { createKubeClient, kubeResourcePath, kubeVerbPath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  analyticsEndpoint,
  exportEndpoint,
  formsResource,
  overviewEndpoint,
  submissionsEndpoint,
  type ExportPayload,
  type Form,
  type FormAnalytics,
  type FormOverview,
  type FormSubmission,
  type SubmitResponse,
} from './addon'
import type { FormsContext } from './context'

export interface SubmitRequest {
  answers: Record<string, unknown>
  submittedBy?: string
  source?: string
  durationSeconds?: number
  submittedAt?: string
}

export interface SubmissionsQuery {
  formUID?: string
  form?: string
  limit?: number
}

export interface FormsAPI {
  kube: KubeClient
  list(): Promise<Form[]>
  get(name: string): Promise<Form>
  create(form: Form): Promise<Form>
  update(form: Form): Promise<Form>
  remove(name: string, uid?: string): Promise<void>
  submit(name: string, input: SubmitRequest): Promise<SubmitResponse>
  publish(name: string): Promise<{ name: string; status: string }>
  close(name: string): Promise<{ name: string; status: string }>
  deleteSubmission(name: string, id: string): Promise<{ deleted: boolean; id: string; submissionCount: number }>
  overview(): Promise<FormOverview>
  submissions(query?: SubmissionsQuery): Promise<{ submissions: FormSubmission[]; count: number }>
  analytics(query: { form?: string; formUID?: string }): Promise<FormAnalytics>
  exportCSV(query: { form?: string; formUID?: string }): Promise<ExportPayload>
  watchTarget(name?: string): WatchTarget
}

export function formsAPI(ctx: Pick<FormsContext, 'fetch' | 'cluster'>): FormsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'forms-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | number | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined && value !== '') params.set(key, String(value))
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return envelopeResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(name: string, verb: string, input: Record<string, unknown> = {}): Promise<T> => {
    const path = kubeVerbPath(ctx.cluster, formsResource, name, verb)
    return envelopeResult<T>(
      await ctx.fetch(path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        // sdk/addon.Input unwraps {"input": ...} envelopes.
        body: JSON.stringify({ input }),
      }),
    )
  }

  return {
    kube,
    list: () => kube.listAll<Form>(formsResource),
    get: name => kube.get<Form>(formsResource, name),
    create: form => kube.create<Form>(formsResource, form),
    update: form => kube.update<Form>(formsResource, form),
    async remove(name, uid) {
      await kube.delete(formsResource, name, uid ? { preconditions: { uid } } : {})
    },
    submit: (name, input) => postVerb<SubmitResponse>(name, 'submit', { ...input }),
    publish: name => postVerb<{ name: string; status: string }>(name, 'publish', {}),
    close: name => postVerb<{ name: string; status: string }>(name, 'close', {}),
    deleteSubmission: (name, id) => postVerb<{ deleted: boolean; id: string; submissionCount: number }>(name, 'delete-submission', { id }),
    overview: () => getEndpoint<FormOverview>(overviewEndpoint),
    submissions: (query = {}) => getEndpoint<{ submissions: FormSubmission[]; count: number }>(submissionsEndpoint, {
      formUID: query.formUID,
      form: query.form,
      limit: query.limit ?? 100,
    }),
    analytics: query => getEndpoint<FormAnalytics>(analyticsEndpoint, { form: query.form, formUID: query.formUID }),
    exportCSV: query => getEndpoint<ExportPayload>(exportEndpoint, { form: query.form, formUID: query.formUID }),
    watchTarget: name => ({ cluster: ctx.cluster, ref: formsResource, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
  }
}

export async function envelopeResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response: fall back to HTTP status line.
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
