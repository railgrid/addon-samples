// Companion SaaS-killer add-on probes via ctx.fetch.
// Never hardcode tenant-specific addon-<uuid> names inside main.go Uses.
import { kubeResourcePath, type KubeObject, type KubeResourceRef } from '@portal/portalkit/kube'
import type { OnboardingContext } from '../context'
import { endpointResult } from '../api'

export const CRM_GROUP = 'crm.samples.railgrid.ai'
export const SCHEDULER_GROUP = 'scheduler.samples.railgrid.ai'
const V = 'v1alpha1'

const crmAccountsRef: KubeResourceRef = { group: CRM_GROUP, version: V, resource: 'accounts' }
const crmContactsRef: KubeResourceRef = { group: CRM_GROUP, version: V, resource: 'contacts' }
const crmDealsRef: KubeResourceRef = { group: CRM_GROUP, version: V, resource: 'deals' }

const schedulerEventTypesRef: KubeResourceRef = { group: SCHEDULER_GROUP, version: V, resource: 'eventtypes' }
const schedulerSlotsRef: KubeResourceRef = { group: SCHEDULER_GROUP, version: V, resource: 'slots' }

export interface CRMAccountItem extends KubeObject {
  spec?: {
    displayName?: string
    domain?: string
    industry?: string
    tier?: string
    arrCents?: number
    owner?: string
    healthScore?: number
  }
  status?: {
    openPipelineCents?: number
    wonRevenueCents?: number
    dealCount?: number
    contactCount?: number
  }
}

export interface CRMContactItem extends KubeObject {
  spec?: {
    accountRef?: string
    fullName?: string
    email?: string
    title?: string
    role?: string
  }
}

export interface CRMDealItem extends KubeObject {
  spec?: {
    accountRef?: string
    displayName?: string
    title?: string
    stage?: string
    amountCents?: number
    expectedCloseDate?: string
    closeDate?: string
  }
}

export interface CRMProbeResult {
  available: boolean
  accounts: CRMAccountItem[]
  contacts: CRMContactItem[]
  deals: CRMDealItem[]
}

export interface MatchedCRMContext {
  account: CRMAccountItem
  contacts: CRMContactItem[]
  deals: CRMDealItem[]
  totalOpenDealCents: number
}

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
  eventTypes: SchedulerEventTypeItem[]
}

const unavailableCache = new Map<string, boolean>()

function cacheKey(cluster: string, group: string): string {
  return `${cluster}::${group}`
}

async function listSafe<T extends KubeObject>(ctx: Pick<OnboardingContext, 'fetch' | 'cluster'>, ref: KubeResourceRef): Promise<{ ok: boolean; items: T[]; unavailable: boolean }> {
  try {
    const path = kubeResourcePath(ctx.cluster, ref, {})
    const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } })
    if (res.status === 404 || res.status === 403 || res.status === 401 || res.status === 405) {
      return { ok: false, items: [], unavailable: true }
    }
    if (!res.ok) {
      return { ok: false, items: [], unavailable: false }
    }
    const body = (await res.json()) as { items?: T[] }
    return { ok: true, items: Array.isArray(body.items) ? body.items : [], unavailable: false }
  } catch {
    return { ok: false, items: [], unavailable: true }
  }
}

export async function probeCRM(ctx: Pick<OnboardingContext, 'fetch' | 'cluster'>): Promise<CRMProbeResult> {
  const key = cacheKey(ctx.cluster, CRM_GROUP)
  if (unavailableCache.get(key)) {
    return { available: false, accounts: [], contacts: [], deals: [] }
  }
  const accts = await listSafe<CRMAccountItem>(ctx, crmAccountsRef)
  if (!accts.ok) {
    if (accts.unavailable) unavailableCache.set(key, true)
    return { available: false, accounts: [], contacts: [], deals: [] }
  }
  const [contacts, deals] = await Promise.all([
    listSafe<CRMContactItem>(ctx, crmContactsRef),
    listSafe<CRMDealItem>(ctx, crmDealsRef),
  ])
  return {
    available: true,
    accounts: accts.items,
    contacts: contacts.items,
    deals: deals.items,
  }
}

export function matchCRMAccount(
  crm: CRMProbeResult,
  opts: { crmAccountRef?: string; subjectName?: string; subjectEmail?: string },
): MatchedCRMContext | null {
  if (!crm.available || crm.accounts.length === 0) return null
  const ref = (opts.crmAccountRef ?? '').trim().toLowerCase()
  const name = (opts.subjectName ?? '').trim().toLowerCase()
  const email = (opts.subjectEmail ?? '').trim().toLowerCase()
  const domain = email.includes('@') ? email.split('@')[1] : ''

  let account: CRMAccountItem | undefined
  if (ref) {
    account = crm.accounts.find(a => a.metadata.name.toLowerCase() === ref)
  }
  if (!account && email) {
    const matchedContact = crm.contacts.find(c => (c.spec?.email ?? '').toLowerCase() === email)
    if (matchedContact?.spec?.accountRef) {
      account = crm.accounts.find(a => a.metadata.name === matchedContact.spec?.accountRef)
    }
  }
  if (!account && domain) {
    account = crm.accounts.find(a => (a.spec?.domain ?? '').toLowerCase() === domain)
  }
  if (!account && name) {
    account = crm.accounts.find(a => {
      const display = (a.spec?.displayName ?? a.metadata.name).toLowerCase()
      return display === name || display.includes(name) || name.includes(display)
    })
  }
  if (!account) return null

  const contacts = crm.contacts.filter(c => c.spec?.accountRef === account!.metadata.name)
  const deals = crm.deals.filter(d => d.spec?.accountRef === account!.metadata.name)
  const totalOpenDealCents = deals
    .filter(d => d.spec?.stage !== 'closed-lost' && d.spec?.stage !== 'closed-won')
    .reduce((sum, d) => sum + (Number(d.spec?.amountCents) || 0), 0)

  return { account, contacts, deals, totalOpenDealCents }
}

export function formatCurrencyCents(cents: number | undefined): string {
  const safe = Number(cents) || 0
  if (safe === 0) return '$0'
  const dollars = safe / 100
  if (dollars >= 1_000_000) return `$${(dollars / 1_000_000).toFixed(1)}M`
  if (dollars >= 1_000) return `$${Math.round(dollars / 1_000)}k`
  return `$${Math.round(dollars)}`
}

export async function probeScheduler(ctx: Pick<OnboardingContext, 'fetch' | 'cluster'>): Promise<SchedulerProbeResult> {
  const key = cacheKey(ctx.cluster, SCHEDULER_GROUP)
  if (unavailableCache.get(key)) {
    return { available: false, eventTypes: [] }
  }
  const evs = await listSafe<SchedulerEventTypeItem>(ctx, schedulerEventTypesRef)
  if (!evs.ok) {
    if (evs.unavailable) unavailableCache.set(key, true)
    return { available: false, eventTypes: [] }
  }
  return {
    available: true,
    eventTypes: evs.items.filter(e => e.spec?.active !== false),
  }
}

export async function fetchSchedulerSlots(
  ctx: Pick<OnboardingContext, 'fetch' | 'cluster'>,
  eventTypeName: string,
  fromDate: string,
  days = 7,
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

export async function bookSchedulerMeeting(
  ctx: Pick<OnboardingContext, 'fetch' | 'cluster'>,
  eventTypeName: string,
  input: {
    startsAt: string
    guestName: string
    guestEmail: string
    guestTimezone?: string
    notes?: string
  },
): Promise<{ booking?: { id?: string; startsAt?: string; status?: string } }> {
  const path = `${kubeResourcePath(ctx.cluster, schedulerEventTypesRef, { name: eventTypeName })}/book`
  const res = await ctx.fetch(path, {
    method: 'POST',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: JSON.stringify({ input }),
  })
  return endpointResult(res)
}

export function resetIntegrationCache(): void {
  unavailableCache.clear()
}

export const WORKSUITE_GROUP = 'worksuite.railgrid.ai'
const worksuiteLibrariesRef: KubeResourceRef = { group: WORKSUITE_GROUP, version: V, resource: 'documentlibraries' }

export interface UserSessionDocResult {
  ok: boolean
  documentRef?: string
  status: number
  message?: string
}

/**
 * Fallback helper calling Worksuite's virtual default document library directly
 * with the signed-in user's session via ctx.fetch when the add-on backend's
 * cross-addon verbcall returns unavailable (403/404).
 */
export async function publishWorksuiteDocWithUserSession(
  ctx: Pick<OnboardingContext, 'fetch' | 'cluster'>,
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
