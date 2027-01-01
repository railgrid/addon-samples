// Every HTTP request made by the CRM console pages goes through ctx.fetch.
import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  accountsRef,
  activitiesEndpoint,
  contactsRef,
  dealsRef,
  integrationsEndpoint,
  pipelineEndpoint,
  searchEndpoint,
  type Account,
  type Activity,
  type ActivityType,
  type Contact,
  type Deal,
  type DealStage,
  type IntegrationsResponse,
  type PipelineSummary,
  type SearchResponse,
  type UserActivityType,
  type WorksuiteDocResult,
} from './addon'
import type { CrmContext } from './context'

export interface ActivitiesQuery {
  entityKind?: 'Account' | 'Deal'
  entityUID?: string
  type?: ActivityType
  includeDeals?: boolean
  limit?: number
}

export interface AdvanceStageInput {
  stage: DealStage
  note?: string
  lossReason?: string
  probability?: number
}

export interface LogActivityInput {
  activityType: UserActivityType
  subject: string
  body?: string
  occurredAt?: string
}

export interface CreateDocInput {
  library?: string
  title?: string
}

export interface CrmAPI {
  kube: KubeClient
  listAccounts(): Promise<Account[]>
  getAccount(name: string): Promise<Account>
  createAccount(obj: Account): Promise<Account>
  updateAccount(obj: Account): Promise<Account>
  deleteAccount(name: string, uid?: string): Promise<void>
  listContacts(): Promise<Contact[]>
  getContact(name: string): Promise<Contact>
  createContact(obj: Contact): Promise<Contact>
  deleteContact(name: string, uid?: string): Promise<void>
  listDeals(): Promise<Deal[]>
  getDeal(name: string): Promise<Deal>
  createDeal(obj: Deal): Promise<Deal>
  updateDeal(obj: Deal): Promise<Deal>
  deleteDeal(name: string, uid?: string): Promise<void>
  pipeline(): Promise<PipelineSummary>
  integrations(): Promise<IntegrationsResponse>
  activities(query?: ActivitiesQuery): Promise<{ activities: Activity[] }>
  search(q: string, limit?: number): Promise<SearchResponse>
  advanceDealStage(name: string, input: AdvanceStageInput): Promise<{ deal: Deal; previousStage: string; stage: string; activity: Activity }>
  logDealActivity(name: string, input: LogActivityInput): Promise<{ activity: Activity }>
  logAccountActivity(name: string, input: LogActivityInput): Promise<{ activity: Activity }>
  createDealBrief(name: string, input?: CreateDocInput): Promise<WorksuiteDocResult>
  createAccountQbrDoc(name: string, input?: CreateDocInput): Promise<WorksuiteDocResult>
  watchAccounts(name?: string): WatchTarget
  watchContacts(name?: string): WatchTarget
  watchDeals(name?: string): WatchTarget
}

export function crmAPI(ctx: Pick<CrmContext, 'fetch' | 'cluster'>): CrmAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'crm-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v !== undefined && v !== '') params.set(k, v)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } })
    return endpointResult<T>(res)
  }

  const postVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, input: unknown): Promise<T> => {
    const path = kube.verbPath(ref, name, verb)
    const res = await ctx.fetch(path, {
      method: 'POST',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(res)
  }

  return {
    kube,
    listAccounts: () => kube.listAll<Account>(accountsRef),
    getAccount: name => kube.get<Account>(accountsRef, name),
    createAccount: obj => kube.create<Account>(accountsRef, obj),
    updateAccount: obj => kube.update<Account>(accountsRef, obj),
    async deleteAccount(name, uid) {
      await kube.delete(accountsRef, name, uid ? { preconditions: { uid } } : {})
    },
    listContacts: () => kube.listAll<Contact>(contactsRef),
    getContact: name => kube.get<Contact>(contactsRef, name),
    createContact: obj => kube.create<Contact>(contactsRef, obj),
    async deleteContact(name, uid) {
      await kube.delete(contactsRef, name, uid ? { preconditions: { uid } } : {})
    },
    listDeals: () => kube.listAll<Deal>(dealsRef),
    getDeal: name => kube.get<Deal>(dealsRef, name),
    createDeal: obj => kube.create<Deal>(dealsRef, obj),
    updateDeal: obj => kube.update<Deal>(dealsRef, obj),
    async deleteDeal(name, uid) {
      await kube.delete(dealsRef, name, uid ? { preconditions: { uid } } : {})
    },
    pipeline: () => getEndpoint<PipelineSummary>(pipelineEndpoint, {}),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint, {}),
    activities: (q = {}) =>
      getEndpoint<{ activities: Activity[] }>(activitiesEndpoint, {
        entityKind: q.entityKind,
        entityUID: q.entityUID,
        type: q.type,
        includeDeals: q.includeDeals ? 'true' : undefined,
        limit: q.limit ? String(q.limit) : undefined,
      }),
    search: (q, limit) =>
      getEndpoint<SearchResponse>(searchEndpoint, {
        q,
        limit: limit ? String(limit) : undefined,
      }),
    advanceDealStage: (name, input) => postVerb(dealsRef, name, 'advance-stage', input),
    logDealActivity: (name, input) => postVerb(dealsRef, name, 'log-activity', input),
    logAccountActivity: (name, input) => postVerb(accountsRef, name, 'log-activity', input),
    createDealBrief: (name, input = {}) => postVerb(dealsRef, name, 'create-brief', input),
    createAccountQbrDoc: (name, input = {}) => postVerb(accountsRef, name, 'create-qbr-doc', input),
    watchAccounts: name => ({ cluster: ctx.cluster, ref: accountsRef, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    watchContacts: name => ({ cluster: ctx.cluster, ref: contactsRef, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    watchDeals: name => ({ cluster: ctx.cluster, ref: dealsRef, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response falls through to HTTP status text.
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
