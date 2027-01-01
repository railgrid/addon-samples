// Companion SaaS-killer add-on probes & session fallbacks via ctx.fetch.
// Never hardcode tenant-specific addon-<uuid> names inside main.go Uses.
import { kubeResourcePath, type KubeObject, type KubeResourceRef } from '@portal/portalkit/kube'
import { endpointResult } from '../api'
import type { RecruitingContext } from '../context'

export const SCHEDULER_GROUP = 'scheduler.samples.railgrid.ai'
export const ONBOARDING_GROUP = 'onboarding.samples.railgrid.ai'
export const WORKSUITE_GROUP = 'worksuite.railgrid.ai'
const V = 'v1alpha1'

const schedulerEventTypesRef: KubeResourceRef = { group: SCHEDULER_GROUP, version: V, resource: 'eventtypes' }
const schedulerSlotsRef: KubeResourceRef = { group: SCHEDULER_GROUP, version: V, resource: 'slots' }
const onboardingPlansRef: KubeResourceRef = { group: ONBOARDING_GROUP, version: V, resource: 'onboardingplans' }
const worksuiteLibrariesRef: KubeResourceRef = { group: WORKSUITE_GROUP, version: V, resource: 'documentlibraries' }

export interface SchedulerEventTypeItem extends KubeObject {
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

export interface SchedulerSlot {
  startsAt: string
  endsAt: string
}

export interface SchedulerProbeResult {
  available: boolean
  reason?: string
  eventTypes: SchedulerEventTypeItem[]
}

export interface OnboardingPlanItem extends KubeObject {
  spec?: {
    displayName?: string
    slug?: string
    kind?: string
    department?: string
    ownerEmail?: string
    description?: string
    durationDays?: number
    active?: boolean
  }
}

export interface OnboardingProbeResult {
  available: boolean
  reason?: string
  plans: OnboardingPlanItem[]
}

export interface UserSessionDocResult {
  ok: boolean
  documentRef?: string
  status: number
  message?: string
}

const unavailableCache = new Map<string, boolean>()

function cacheKey(cluster: string, group: string): string {
  return `${cluster}::${group}`
}

async function listSafe<T extends KubeObject>(
  ctx: Pick<RecruitingContext, 'fetch' | 'cluster'>,
  ref: KubeResourceRef,
): Promise<{ ok: boolean; items: T[]; unavailable: boolean; reason?: string }> {
  try {
    const path = kubeResourcePath(ctx.cluster, ref, {})
    const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } })
    if (res.status === 401 || res.status === 403 || res.status === 404 || res.status === 405) {
      return { ok: false, items: [], unavailable: true, reason: `HTTP ${res.status}` }
    }
    if (!res.ok) {
      return { ok: false, items: [], unavailable: false, reason: `HTTP ${res.status}` }
    }
    const body = (await res.json()) as { items?: T[] }
    return { ok: true, items: Array.isArray(body.items) ? body.items : [], unavailable: false }
  } catch (e) {
    return { ok: false, items: [], unavailable: true, reason: e instanceof Error ? e.message : String(e) }
  }
}

export async function probeScheduler(ctx: Pick<RecruitingContext, 'fetch' | 'cluster'>): Promise<SchedulerProbeResult> {
  const key = cacheKey(ctx.cluster, SCHEDULER_GROUP)
  if (unavailableCache.get(key)) {
    return { available: false, reason: 'Scheduler is not bound in this workspace.', eventTypes: [] }
  }
  const res = await listSafe<SchedulerEventTypeItem>(ctx, schedulerEventTypesRef)
  if (!res.ok) {
    if (res.unavailable) unavailableCache.set(key, true)
    return { available: false, reason: res.reason || 'Scheduler is not bound in this workspace.', eventTypes: [] }
  }
  return {
    available: true,
    eventTypes: res.items.filter(e => e.spec?.active !== false),
  }
}

export async function fetchSchedulerSlots(
  ctx: Pick<RecruitingContext, 'fetch' | 'cluster'>,
  eventTypeName: string,
  fromDate: string,
  days = 5,
  timezone = 'UTC',
): Promise<SchedulerSlot[]> {
  const params = new URLSearchParams({
    eventType: eventTypeName,
    date: fromDate,
    days: String(days),
    timezone,
  })
  const path = `${kubeResourcePath(ctx.cluster, schedulerSlotsRef, {})}?${params.toString()}`
  const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } })
  if (!res.ok) return []
  const data = await endpointResult<{ slots?: SchedulerSlot[] }>(res)
  return Array.isArray(data?.slots) ? data.slots : []
}

export async function bookSchedulerInterview(
  ctx: Pick<RecruitingContext, 'fetch' | 'cluster'>,
  eventTypeName: string,
  input: {
    startsAt: string
    guestName: string
    guestEmail: string
    guestTimezone?: string
    notes?: string
  },
): Promise<{ id?: string; startsAt?: string; status?: string; booking?: { id?: string; startsAt?: string; status?: string } }> {
  const path = `${kubeResourcePath(ctx.cluster, schedulerEventTypesRef, { name: eventTypeName })}/book`
  const res = await ctx.fetch(path, {
    method: 'POST',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: JSON.stringify({ input }),
  })
  return endpointResult(res)
}

export async function probeOnboarding(ctx: Pick<RecruitingContext, 'fetch' | 'cluster'>): Promise<OnboardingProbeResult> {
  const key = cacheKey(ctx.cluster, ONBOARDING_GROUP)
  if (unavailableCache.get(key)) {
    return { available: false, reason: 'Onboarding is not bound in this workspace.', plans: [] }
  }
  const res = await listSafe<OnboardingPlanItem>(ctx, onboardingPlansRef)
  if (!res.ok) {
    if (res.unavailable) unavailableCache.set(key, true)
    return { available: false, reason: res.reason || 'Onboarding is not bound in this workspace.', plans: [] }
  }
  const active = res.items.filter(p => p.spec?.active !== false)
  const employee = active.filter(p => !p.spec?.kind || p.spec.kind === 'employee')
  return {
    available: true,
    plans: employee.length > 0 ? employee : active,
  }
}

export async function startOnboardingJourney(
  ctx: Pick<RecruitingContext, 'fetch' | 'cluster'>,
  planName: string,
  input: {
    name?: string
    subjectName: string
    subjectEmail?: string
    kind?: string
    department?: string
    managerEmail?: string
    buddyEmail?: string
    startDate: string
    notes?: string
    repositoryRef?: string
  },
): Promise<{ journey?: { metadata?: { name?: string } }; name?: string }> {
  const path = `${kubeResourcePath(ctx.cluster, onboardingPlansRef, { name: planName })}/start-journey`
  const res = await ctx.fetch(path, {
    method: 'POST',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: JSON.stringify({ input }),
  })
  return endpointResult(res)
}

/**
 * Fallback helper calling Worksuite's virtual default document library directly
 * with the signed-in user's session via ctx.fetch when the add-on backend's
 * cross-addon verbcall returns unavailable (403/404).
 */
export async function publishWorksuiteDocWithUserSession(
  ctx: Pick<RecruitingContext, 'fetch' | 'cluster'>,
  input: { name?: string; title: string; markdown: string; libraryName?: string },
): Promise<UserSessionDocResult> {
  const lib = (input.libraryName || 'default').trim() || 'default'
  const path = `${kubeResourcePath(ctx.cluster, worksuiteLibrariesRef, { name: lib })}/create-document`
  try {
    const res = await ctx.fetch(path, {
      method: 'POST',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify({
        input: {
          ...(input.name ? { name: input.name } : {}),
          title: input.title,
          markdown: input.markdown,
        },
      }),
    })
    const text = await res.text()
    let parsed: { result?: { document?: { name?: string } }; error?: { message?: string }; message?: string } = {}
    try {
      parsed = text ? JSON.parse(text) : {}
    } catch {
      // Non-JSON response body.
    }
    if (!res.ok || parsed.error) {
      const msg = parsed.error?.message || parsed.message || `HTTP ${res.status} ${res.statusText}`.trim()
      return { ok: false, status: res.status, message: msg }
    }
    const documentRef = parsed.result?.document?.name || input.name || ''
    return { ok: true, status: res.status, documentRef }
  } catch (e) {
    return { ok: false, status: 0, message: e instanceof Error ? e.message : String(e) }
  }
}

export function resetIntegrationCache(): void {
  unavailableCache.clear()
}
