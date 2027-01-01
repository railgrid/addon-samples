// Companion SaaS-killer probes via ctx.fetch (never hardcoded into addon Uses).
// Gracefully treats 403/404/501/network errors as unavailable and caches per workspace.
import { createKubeClient, kubeResourcePath, type KubeObject, type KubeResourceRef } from '@portal/portalkit/kube'
import type { CrmContext } from '../context'

export const WORKSUITE_GROUP = 'worksuite.railgrid.ai'
export const SCHEDULER_GROUP = 'scheduler.samples.railgrid.ai'
export const ONBOARDING_GROUP = 'onboarding.samples.railgrid.ai'
export const HELPDESK_GROUP = 'helpdesk.samples.railgrid.ai'
const V1A1 = 'v1alpha1'

export const worksuiteDocLibrariesRef: KubeResourceRef = { group: WORKSUITE_GROUP, version: V1A1, resource: 'documentlibraries' }

export const schedulerEventTypesRef: KubeResourceRef = { group: SCHEDULER_GROUP, version: V1A1, resource: 'eventtypes' }
export const schedulerBookingsRef: KubeResourceRef = { group: SCHEDULER_GROUP, version: V1A1, resource: 'bookings' }
export const schedulerSlotsRef: KubeResourceRef = { group: SCHEDULER_GROUP, version: V1A1, resource: 'slots' }

export const onboardingPlansRef: KubeResourceRef = { group: ONBOARDING_GROUP, version: V1A1, resource: 'onboardingplans' }
export const onboardingJourneysRef: KubeResourceRef = { group: ONBOARDING_GROUP, version: V1A1, resource: 'onboardingjourneys' }

export const helpdeskTicketsRef: KubeResourceRef = { group: HELPDESK_GROUP, version: V1A1, resource: 'tickets' }

export interface SchedulerEventType extends KubeObject {
  spec?: {
    title?: string
    slug?: string
    description?: string
    durationMinutes?: number
    hostEmail?: string
    locationType?: string
    active?: boolean
  }
}

export interface SchedulerBooking {
  id: string
  eventTypeName: string
  hostEmail?: string
  guestName: string
  guestEmail: string
  guestTimezone?: string
  startsAt: string
  endsAt: string
  status: string
  notes?: string
}

export interface SchedulerSlot {
  startsAt: string
  endsAt: string
  displayStart: string
  displayEnd: string
  date: string
  timezone: string
}

export interface OnboardingPlan extends KubeObject {
  spec?: {
    displayName?: string
    kind?: string
    department?: string
    description?: string
    durationDays?: number
    active?: boolean
    tasks?: Array<{ id: string; title: string; phase?: string; dayOffset?: number }>
  }
}

export interface OnboardingJourney extends KubeObject {
  spec?: {
    planRef?: string
    subjectName?: string
    subjectEmail?: string
    kind?: string
    startDate?: string
    targetDate?: string
    state?: string
    notes?: string
  }
  status?: {
    totalTasks?: number
    completedTasks?: number
    overdueTasks?: number
    progressBps?: number
  }
}

export interface HelpdeskTicket extends KubeObject {
  spec?: {
    queueRef?: string
    subject?: string
    requesterEmail?: string
    requesterName?: string
    priority?: string
    status?: string
    assignee?: string
  }
  status?: {
    slaBreached?: boolean
    firstResponseDueAt?: string
    resolutionDueAt?: string
    messageCount?: number
  }
}

export interface CompanionAvailability {
  scheduler: boolean
  onboarding: boolean
  helpdesk: boolean
}

const unavailableCache = new Map<string, number>()
const UNAVAILABLE_TTL_MS = 60_000

function cacheKey(cluster: string, group: string): string {
  return `${cluster}::${group}`
}

function isCachedUnavailable(cluster: string, group: string): boolean {
  const ts = unavailableCache.get(cacheKey(cluster, group))
  if (!ts) return false
  if (Date.now() - ts > UNAVAILABLE_TTL_MS) {
    unavailableCache.delete(cacheKey(cluster, group))
    return false
  }
  return true
}

function markUnavailable(cluster: string, group: string): void {
  unavailableCache.set(cacheKey(cluster, group), Date.now())
}

export function clearCompanionCache(): void {
  unavailableCache.clear()
}

function isUnavailableStatus(status: number): boolean {
  return status === 403 || status === 404 || status === 405 || status === 501
}

function isUnavailableError(err: unknown): boolean {
  const msg = String(err instanceof Error ? err.message : err).toLowerCase()
  return (
    msg.includes('404') ||
    msg.includes('403') ||
    msg.includes('not found') ||
    msg.includes('forbidden') ||
    msg.includes('no matches for kind') ||
    msg.includes('method not allowed')
  )
}

async function parseEnvelope<T>(res: Response): Promise<{ ok: boolean; unavailable: boolean; result?: T; error?: string }> {
  const unavailableByStatus = isUnavailableStatus(res.status)
  const text = await res.text()
  let body: { result?: T; error?: { message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    return { ok: false, unavailable: unavailableByStatus, error: `${res.status} ${res.statusText}`.trim() || `HTTP ${res.status}` }
  }
  if (!res.ok || body.error) {
    const message = body.error?.message || body.message || `${res.status} ${res.statusText}`.trim()
    return { ok: false, unavailable: unavailableByStatus || isUnavailableError(message), error: message }
  }
  return { ok: true, unavailable: false, result: body.result }
}

export function emailDomain(email: string | undefined): string {
  if (!email) return ''
  const idx = email.indexOf('@')
  return idx >= 0 ? email.slice(idx + 1).trim().toLowerCase() : ''
}

export function matchBookingsForEmails(bookings: SchedulerBooking[], emails: string[]): SchedulerBooking[] {
  const normalized = new Set(emails.map(e => e.trim().toLowerCase()).filter(Boolean))
  if (!normalized.size) return []
  return bookings
    .filter(b => b.status !== 'cancelled' && normalized.has((b.guestEmail || '').trim().toLowerCase()))
    .sort((a, b) => a.startsAt.localeCompare(b.startsAt))
}

export function matchTicketsForAccount(tickets: HelpdeskTicket[], domain: string | undefined, emails: string[]): HelpdeskTicket[] {
  const cleanDomain = (domain || '').trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/.*$/, '')
  const normalized = new Set(emails.map(e => e.trim().toLowerCase()).filter(Boolean))
  if (!cleanDomain && !normalized.size) return []
  return tickets.filter(t => {
    const req = (t.spec?.requesterEmail || '').trim().toLowerCase()
    if (!req) return false
    if (normalized.has(req)) return true
    if (cleanDomain && emailDomain(req) === cleanDomain) return true
    return false
  })
}

export function matchJourneysForRecord(journeys: OnboardingJourney[], subjectHints: string[], emails: string[]): OnboardingJourney[] {
  const normHints = subjectHints.map(h => h.trim().toLowerCase()).filter(Boolean)
  const normEmails = new Set(emails.map(e => e.trim().toLowerCase()).filter(Boolean))
  return journeys.filter(j => {
    const em = (j.spec?.subjectEmail || '').trim().toLowerCase()
    if (em && normEmails.has(em)) return true
    const sname = (j.spec?.subjectName || '').trim().toLowerCase()
    const notes = (j.spec?.notes || '').trim().toLowerCase()
    return normHints.some(h => h.length >= 3 && (sname.includes(h) || notes.includes(h)))
  })
}

export function companionClient(ctx: Pick<CrmContext, 'fetch' | 'cluster'>) {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'crm-portal' })

  const safeList = async <T extends KubeObject>(group: string, ref: KubeResourceRef): Promise<{ available: boolean; items: T[] }> => {
    if (!ctx.cluster || isCachedUnavailable(ctx.cluster, group)) return { available: false, items: [] }
    try {
      const items = await kube.listAll<T>(ref)
      return { available: true, items }
    } catch (e) {
      if (isUnavailableError(e)) markUnavailable(ctx.cluster, group)
      return { available: false, items: [] }
    }
  }

  return {
    async probeAvailability(): Promise<CompanionAvailability> {
      const [sched, onb, hd] = await Promise.all([
        safeList<SchedulerEventType>(SCHEDULER_GROUP, schedulerEventTypesRef),
        safeList<OnboardingPlan>(ONBOARDING_GROUP, onboardingPlansRef),
        safeList<HelpdeskTicket>(HELPDESK_GROUP, helpdeskTicketsRef),
      ])
      return { scheduler: sched.available, onboarding: onb.available, helpdesk: hd.available }
    },

    listEventTypes: () => safeList<SchedulerEventType>(SCHEDULER_GROUP, schedulerEventTypesRef),

    async listBookings(limit = 100): Promise<{ available: boolean; bookings: SchedulerBooking[] }> {
      if (!ctx.cluster || isCachedUnavailable(ctx.cluster, SCHEDULER_GROUP)) return { available: false, bookings: [] }
      try {
        const path = `${kubeResourcePath(ctx.cluster, schedulerBookingsRef)}?limit=${limit}`
        const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } })
        const parsed = await parseEnvelope<{ bookings?: SchedulerBooking[] }>(res)
        if (!parsed.ok) {
          if (parsed.unavailable) markUnavailable(ctx.cluster, SCHEDULER_GROUP)
          return { available: false, bookings: [] }
        }
        return { available: true, bookings: parsed.result?.bookings ?? [] }
      } catch {
        markUnavailable(ctx.cluster, SCHEDULER_GROUP)
        return { available: false, bookings: [] }
      }
    },

    async listSlots(eventType: string, date: string, timezone: string): Promise<SchedulerSlot[]> {
      if (!ctx.cluster || !eventType || !date) return []
      try {
        const qs = new URLSearchParams({ eventType, date, days: '1', timezone })
        const path = `${kubeResourcePath(ctx.cluster, schedulerSlotsRef)}?${qs.toString()}`
        const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } })
        const parsed = await parseEnvelope<{ slots?: SchedulerSlot[]; days?: Array<{ slots?: SchedulerSlot[] }> }>(res)
        if (!parsed.ok || !parsed.result) return []
        if (Array.isArray(parsed.result.slots)) return parsed.result.slots
        return (parsed.result.days ?? []).flatMap(d => d.slots ?? [])
      } catch {
        return []
      }
    },

    async bookEvent(
      eventTypeName: string,
      input: {
        startsAt: string
        guestName: string
        guestEmail: string
        guestTimezone?: string
        notes?: string
        skipAvailabilityCheck?: boolean
      },
    ): Promise<SchedulerBooking> {
      const path = kube.verbPath(schedulerEventTypesRef, eventTypeName, 'book')
      const res = await ctx.fetch(path, {
        method: 'POST',
        headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
        body: JSON.stringify({ input }),
      })
      const parsed = await parseEnvelope<{ booking?: SchedulerBooking }>(res)
      if (!parsed.ok) throw new Error(parsed.error || 'Could not book call.')
      return (parsed.result?.booking ?? (parsed.result as unknown)) as SchedulerBooking
    },

    listOnboardingPlans: () => safeList<OnboardingPlan>(ONBOARDING_GROUP, onboardingPlansRef),
    listOnboardingJourneys: () => safeList<OnboardingJourney>(ONBOARDING_GROUP, onboardingJourneysRef),

    async startOnboardingJourney(
      planName: string,
      input: {
        subjectName: string
        subjectEmail?: string
        kind?: string
        startDate: string
        notes?: string
      },
    ): Promise<OnboardingJourney> {
      const path = kube.verbPath(onboardingPlansRef, planName, 'start-journey')
      const res = await ctx.fetch(path, {
        method: 'POST',
        headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
        body: JSON.stringify({ input }),
      })
      const parsed = await parseEnvelope<{ journey?: OnboardingJourney }>(res)
      if (!parsed.ok) throw new Error(parsed.error || 'Could not start onboarding journey.')
      return (parsed.result?.journey ?? (parsed.result as unknown)) as OnboardingJourney
    },

    listHelpdeskTickets: () => safeList<HelpdeskTicket>(HELPDESK_GROUP, helpdeskTicketsRef),
  }
}

export interface SessionPublishResult {
  ok: boolean
  library: string
  document?: { name: string; title: string; uid?: string }
  status?: number
  error?: string
}

// Publishes a Worksuite document directly with the user's browser session via
// ctx.fetch (useful when the add-on's own service-account verbcall lacks a
// DocumentLibrary CR or hits a cross-addon 403 policy).
export async function publishWorksuiteDocWithSession(
  ctx: Pick<CrmContext, 'fetch' | 'cluster'>,
  input: { library?: string; name?: string; title: string; markdown: string },
): Promise<SessionPublishResult> {
  const lib = (input.library || 'default').trim() || 'default'
  if (!ctx.cluster) {
    return { ok: false, library: lib, error: 'No active workspace selected.' }
  }
  const slug =
    input.name?.trim() ||
    `crm-${input.title
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 40) || 'doc'}-${Math.random().toString(36).slice(2, 6)}`
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'crm-portal' })
  const path = kube.verbPath(worksuiteDocLibrariesRef, lib, 'create-document')
  try {
    const res = await ctx.fetch(path, {
      method: 'POST',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify({
        input: {
          name: slug,
          title: input.title,
          markdown: input.markdown,
        },
      }),
    })
    const parsed = await parseEnvelope<{ document?: { name: string; title: string; uid?: string } }>(res)
    if (!parsed.ok) {
      return {
        ok: false,
        library: lib,
        status: res.status,
        error: parsed.error || `Worksuite returned HTTP ${res.status}.`,
      }
    }
    const doc = parsed.result?.document ?? { name: slug, title: input.title }
    return { ok: true, library: lib, status: res.status, document: doc }
  } catch (e) {
    return {
      ok: false,
      library: lib,
      error: e instanceof Error ? e.message : String(e),
    }
  }
}
