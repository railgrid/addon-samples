import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  inboxEndpoint,
  integrationsEndpoint,
  messagesEndpoint,
  metricsEndpoint,
  replyMacros,
  supportQueues,
  tickets,
  type EscalateFactoryInput,
  type EscalateFactoryResult,
  type InboxItem,
  type InboxSummary,
  type IntegrationsResponse,
  type LinkPlannerInput,
  type LinkPlannerResult,
  type MessageVisibility,
  type Metrics,
  type PublishKBDocInput,
  type PublishKBDocResult,
  type ReplyMacro,
  type SupportQueue,
  type Ticket,
  type TicketMessage,
  type TicketStatus,
} from './addon'
import type { HelpdeskContext } from './context'

export interface InboxFilter {
  queue?: string
  status?: string
  priority?: string
  assignee?: string
  tag?: string
  q?: string
  breached?: boolean
  limit?: number
}

export interface ReplyInput {
  body: string
  visibility?: MessageVisibility
  author?: string
  macroRef?: string
}

export interface ReplyResult {
  message: TicketMessage
  ticket: InboxItem
}

export interface MessagesResult {
  ticketName: string
  ticketUID: string
  items: TicketMessage[]
  total: number
}

export interface HelpdeskAPI {
  kube: KubeClient
  // SupportQueues
  listQueues(): Promise<SupportQueue[]>
  getQueue(name: string): Promise<SupportQueue>
  createQueue(queue: SupportQueue): Promise<SupportQueue>
  patchQueue(name: string, patch: Record<string, unknown>): Promise<SupportQueue>
  deleteQueue(name: string, uid?: string): Promise<void>
  // Tickets
  listTickets(): Promise<Ticket[]>
  getTicket(name: string): Promise<Ticket>
  createTicket(ticket: Ticket): Promise<Ticket>
  patchTicket(name: string, patch: Record<string, unknown>): Promise<Ticket>
  deleteTicket(name: string, uid?: string): Promise<void>
  // ReplyMacros
  listMacros(): Promise<ReplyMacro[]>
  getMacro(name: string): Promise<ReplyMacro>
  createMacro(macro: ReplyMacro): Promise<ReplyMacro>
  patchMacro(name: string, patch: Record<string, unknown>): Promise<ReplyMacro>
  deleteMacro(name: string, uid?: string): Promise<void>
  // Endpoints
  inbox(filter?: InboxFilter): Promise<InboxSummary>
  messages(ticketName: string, ticketUID?: string): Promise<MessagesResult>
  metrics(): Promise<Metrics>
  integrations(): Promise<IntegrationsResponse>
  // Ticket Verbs
  reply(ticketName: string, input: ReplyInput): Promise<ReplyResult>
  transition(ticketName: string, status: TicketStatus): Promise<{ ticket: InboxItem }>
  assign(ticketName: string, assignee: string): Promise<{ ticket: InboxItem }>
  rate(ticketName: string, rating: number, comment?: string): Promise<{ ticket: InboxItem }>
  escalateFactory(ticketName: string, input: EscalateFactoryInput): Promise<EscalateFactoryResult>
  publishKBDoc(ticketName: string, input: PublishKBDocInput): Promise<PublishKBDocResult>
  linkPlanner(ticketName: string, input: LinkPlannerInput): Promise<LinkPlannerResult>
  // Watch targets
  watchTickets(name?: string): WatchTarget
  watchQueues(name?: string): WatchTarget
  watchMacros(name?: string): WatchTarget
  watchAll(): WatchTarget[]
}

export function helpdeskAPI(ctx: Pick<HelpdeskContext, 'fetch' | 'cluster'>): HelpdeskAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'helpdesk-portal' })

  const getEndpoint = async <T>(
    ref: KubeResourceRef,
    name: string | undefined,
    query: Record<string, string | undefined>,
  ): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined && value !== '') params.set(key, value)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref, { name }) + (qs ? `?${qs}` : '')
    const res = await ctx.fetch(path, {
      method: 'GET',
      credentials: 'same-origin',
      headers: { Accept: 'application/json' },
    })
    return endpointResult<T>(res)
  }

  const postVerb = async <T>(ticketName: string, verb: string, payload: unknown): Promise<T> => {
    const path = kube.verbPath(tickets, ticketName, verb)
    const res = await ctx.fetch(path, {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ input: payload }),
    })
    return endpointResult<T>(res)
  }

  return {
    kube,

    listQueues: () => kube.listAll<SupportQueue>(supportQueues),
    getQueue: name => kube.get<SupportQueue>(supportQueues, name),
    createQueue: queue => kube.create<SupportQueue>(supportQueues, queue),
    patchQueue: (name, patch) => kube.patch<SupportQueue>(supportQueues, name, patch, { type: 'merge' }),
    async deleteQueue(name, uid) {
      await kube.delete(supportQueues, name, uid ? { preconditions: { uid } } : {})
    },

    listTickets: () => kube.listAll<Ticket>(tickets),
    getTicket: name => kube.get<Ticket>(tickets, name),
    createTicket: ticket => kube.create<Ticket>(tickets, ticket),
    patchTicket: (name, patch) => kube.patch<Ticket>(tickets, name, patch, { type: 'merge' }),
    async deleteTicket(name, uid) {
      await kube.delete(tickets, name, uid ? { preconditions: { uid } } : {})
    },

    listMacros: () => kube.listAll<ReplyMacro>(replyMacros),
    getMacro: name => kube.get<ReplyMacro>(replyMacros, name),
    createMacro: macro => kube.create<ReplyMacro>(replyMacros, macro),
    patchMacro: (name, patch) => kube.patch<ReplyMacro>(replyMacros, name, patch, { type: 'merge' }),
    async deleteMacro(name, uid) {
      await kube.delete(replyMacros, name, uid ? { preconditions: { uid } } : {})
    },

    inbox: (filter = {}) =>
      getEndpoint<InboxSummary>(inboxEndpoint, undefined, {
        queue: filter.queue,
        status: filter.status,
        priority: filter.priority,
        assignee: filter.assignee,
        tag: filter.tag,
        q: filter.q,
        breached: filter.breached === undefined ? undefined : String(filter.breached),
        limit: filter.limit !== undefined ? String(filter.limit) : undefined,
      }),

    messages: (ticketName, ticketUID) =>
      getEndpoint<MessagesResult>(messagesEndpoint, undefined, {
        ticket: ticketName,
        ticketUID,
      }),

    metrics: () => getEndpoint<Metrics>(metricsEndpoint, undefined, {}),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint, undefined, {}),

    reply: (ticketName, input) => postVerb<ReplyResult>(ticketName, 'reply', input),
    transition: (ticketName, status) => postVerb<{ ticket: InboxItem }>(ticketName, 'transition', { status }),
    assign: (ticketName, assignee) => postVerb<{ ticket: InboxItem }>(ticketName, 'assign', { assignee }),
    rate: (ticketName, rating, comment) =>
      postVerb<{ ticket: InboxItem }>(ticketName, 'rate', { rating, ...(comment ? { comment } : {}) }),
    escalateFactory: (ticketName, input) => postVerb<EscalateFactoryResult>(ticketName, 'escalate-factory', input),
    publishKBDoc: (ticketName, input) => postVerb<PublishKBDocResult>(ticketName, 'publish-kb-doc', input),
    linkPlanner: (ticketName, input) => postVerb<LinkPlannerResult>(ticketName, 'link-planner', input),

    watchTickets: name => ({
      cluster: ctx.cluster,
      ref: tickets,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
    watchQueues: name => ({
      cluster: ctx.cluster,
      ref: supportQueues,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
    watchMacros: name => ({
      cluster: ctx.cluster,
      ref: replyMacros,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
    watchAll: () => [
      { cluster: ctx.cluster, ref: tickets },
      { cluster: ctx.cluster, ref: supportQueues },
      { cluster: ctx.cluster, ref: replyMacros },
    ],
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON responses fall back to HTTP status text.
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
