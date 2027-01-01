// Companion cross-addon integration probes via ctx.fetch:
//   - expenses  (expenses.samples.railgrid.ai/v1alpha1)   expensereports
//   - contracts (contracts.samples.railgrid.ai/v1alpha1)  agreements
//   - vendors   (vendors.samples.railgrid.ai/v1alpha1)    vendors
// Plus direct Worksuite session-publish fallback for DocumentLibraries.

import type { ApprovalRequest, CodePRSummary } from '../addon'
import type { ApprovalsContext } from '../context'

export const EXPENSES_GROUP = 'expenses.samples.railgrid.ai'
export const CONTRACTS_GROUP = 'contracts.samples.railgrid.ai'
export const VENDORS_GROUP = 'vendors.samples.railgrid.ai'
export const COMPANION_VERSION = 'v1alpha1'

export interface CompanionExpenseRecord {
  name: string
  title: string
  employeeEmail?: string
  department?: string
  state?: string
  totalCents?: number
  currency?: string
}

export interface CompanionContractRecord {
  name: string
  title: string
  counterparty: string
  state?: string
  category?: string
  renewalRisk?: string
}

export interface CompanionVendorRecord {
  name: string
  displayName: string
  category?: string
  riskTier?: string
  riskScore?: number
  annualSpendCents?: number
  renewalDate?: string
  status?: string
  dpaSigned?: boolean
  ssoEnabled?: boolean
}

export interface CompanionDirectory {
  expenses: { available: boolean; reason?: string; items: CompanionExpenseRecord[] }
  contracts: { available: boolean; reason?: string; items: CompanionContractRecord[] }
  vendors: { available: boolean; reason?: string; items: CompanionVendorRecord[] }
}

interface RawKubeList {
  items?: Array<{
    metadata?: { name?: string }
    spec?: Record<string, unknown>
    status?: Record<string, unknown>
  }>
}

function asString(v: unknown): string | undefined {
  return typeof v === 'string' && v.trim() ? v.trim() : undefined
}

function asNumber(v: unknown): number | undefined {
  return typeof v === 'number' && Number.isFinite(v) ? v : undefined
}

function asBool(v: unknown): boolean | undefined {
  return typeof v === 'boolean' ? v : undefined
}

async function listCompanion(
  ctx: Pick<ApprovalsContext, 'fetch' | 'cluster'>,
  group: string,
  resource: string,
): Promise<{ ok: boolean; status: number; items: NonNullable<RawKubeList['items']> }> {
  const path = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/${group}/${COMPANION_VERSION}/${resource}`
  try {
    const res = await ctx.fetch(path, {
      method: 'GET',
      credentials: 'same-origin',
      headers: { Accept: 'application/json' },
    })
    if (!res.ok) return { ok: false, status: res.status, items: [] }
    const data = (await res.json()) as RawKubeList
    return { ok: true, status: res.status, items: Array.isArray(data.items) ? data.items : [] }
  } catch {
    return { ok: false, status: 0, items: [] }
  }
}

function unavailableMsg(status: number, label: string): string {
  if (status === 404) return `${label} not installed`
  if (status === 403 || status === 401) return `${label} access denied`
  return `${label} unreachable`
}

const directoryCache = new Map<string, { at: number; data: CompanionDirectory }>()
const CACHE_TTL_MS = 30_000

export function resetCompanionCache(): void {
  directoryCache.clear()
}

export async function probeCompanionDirectory(
  ctx: Pick<ApprovalsContext, 'fetch' | 'cluster'>,
  options?: { force?: boolean },
): Promise<CompanionDirectory> {
  const key = ctx.cluster || '__default__'
  const cached = directoryCache.get(key)
  if (!options?.force && cached && Date.now() - cached.at < CACHE_TTL_MS) {
    return cached.data
  }
  const [expRes, ctrRes, vndRes] = await Promise.all([
    listCompanion(ctx, EXPENSES_GROUP, 'expensereports'),
    listCompanion(ctx, CONTRACTS_GROUP, 'agreements'),
    listCompanion(ctx, VENDORS_GROUP, 'vendors'),
  ])

  const data: CompanionDirectory = {
    expenses: expRes.ok
      ? {
          available: true,
          items: expRes.items.slice(0, 50).map(item => ({
            name: item.metadata?.name ?? '',
            title: asString(item.spec?.title) ?? item.metadata?.name ?? 'Expense',
            employeeEmail: asString(item.spec?.employeeEmail),
            department: asString(item.spec?.department),
            state: asString(item.spec?.state),
            totalCents: asNumber(item.status?.totalCents),
            currency: asString(item.spec?.currency) ?? 'USD',
          })).filter(x => x.name),
        }
      : { available: false, reason: unavailableMsg(expRes.status, 'Expenses'), items: [] },

    contracts: ctrRes.ok
      ? {
          available: true,
          items: ctrRes.items.slice(0, 50).map(item => ({
            name: item.metadata?.name ?? '',
            title: asString(item.spec?.title) ?? item.metadata?.name ?? 'Agreement',
            counterparty: asString(item.spec?.counterparty) ?? '',
            state: asString(item.spec?.state),
            category: asString(item.spec?.category),
            renewalRisk: asString(item.status?.renewalRisk),
          })).filter(x => x.name),
        }
      : { available: false, reason: unavailableMsg(ctrRes.status, 'Contracts'), items: [] },

    vendors: vndRes.ok
      ? {
          available: true,
          items: vndRes.items.slice(0, 50).map(item => ({
            name: item.metadata?.name ?? '',
            displayName: asString(item.spec?.displayName) ?? item.metadata?.name ?? 'Vendor',
            category: asString(item.spec?.category),
            riskTier: asString(item.spec?.riskTier),
            riskScore: asNumber(item.status?.riskScore),
            annualSpendCents: asNumber(item.spec?.annualSpendCents),
            renewalDate: asString(item.spec?.renewalDate),
            status: asString(item.spec?.status),
            dpaSigned: asBool(item.spec?.dpaSigned),
            ssoEnabled: asBool(item.spec?.ssoEnabled),
          })).filter(x => x.name),
        }
      : { available: false, reason: unavailableMsg(vndRes.status, 'Vendors'), items: [] },
  }

  directoryCache.set(key, { at: Date.now(), data })
  return data
}

const STOP_WORDS = new Set([
  'the', 'and', 'for', 'with', 'annual', 'renewal', 'enterprise', 'team',
  'seat', 'seats', 'tier', 'access', 'request', 'prod', 'production', 'upgrade',
  'expansion', 'new', 'review', 'plan', 'add', 'from', 'into', 'this', 'that',
])

function tokenize(input: string | undefined): string[] {
  if (!input) return []
  return input
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter(w => w.length >= 3 && !STOP_WORDS.has(w))
}

function matchesAny(haystack: string, tokens: string[]): boolean {
  if (!haystack || tokens.length === 0) return false
  const lower = haystack.toLowerCase()
  return tokens.some(t => lower.includes(t))
}

export interface CorrelatedContext {
  expenses: CompanionExpenseRecord[]
  contracts: CompanionContractRecord[]
  vendors: CompanionVendorRecord[]
  pullRequests: CodePRSummary[]
}

export function correlateRequestContext(
  request: ApprovalRequest | null,
  directory: CompanionDirectory | null,
  pullRequests: ReadonlyArray<CodePRSummary> = [],
): CorrelatedContext {
  if (!request) {
    return { expenses: [], contracts: [], vendors: [], pullRequests: [] }
  }
  const tokens = [
    ...tokenize(request.metadata.name),
    ...tokenize(request.spec?.title),
    ...tokenize(request.spec?.team),
  ]
  const uniqueTokens = [...new Set(tokens)]
  const requester = (request.spec?.requester ?? '').toLowerCase()

  const expenses = (directory?.expenses.items ?? []).filter(e =>
    matchesAny(`${e.name} ${e.title} ${e.department ?? ''}`, uniqueTokens) ||
    (!!requester && (e.employeeEmail ?? '').toLowerCase() === requester),
  ).slice(0, 4)

  const contracts = (directory?.contracts.items ?? []).filter(c =>
    matchesAny(`${c.name} ${c.title} ${c.counterparty}`, uniqueTokens),
  ).slice(0, 4)

  const vendors = (directory?.vendors.items ?? []).filter(v =>
    matchesAny(`${v.name} ${v.displayName} ${v.category ?? ''}`, uniqueTokens),
  ).slice(0, 4)

  const matchedPRs = pullRequests.filter(pr =>
    matchesAny(`${pr.name} ${pr.title ?? ''} ${pr.repositoryRef ?? ''}`, uniqueTokens),
  ).slice(0, 4)

  return { expenses, contracts, vendors, pullRequests: matchedPRs }
}

/**
 * Fallback: publishes a Worksuite audit document directly under the signed-in
 * user's session via ctx.fetch when the add-on service account cannot reach Worksuite.
 */
export async function publishWorksuiteDocWithSession(
  ctx: Pick<ApprovalsContext, 'fetch' | 'cluster'>,
  payload: { library: string; name: string; title: string; markdown: string },
): Promise<{ ok: boolean; status: number; document?: string; error?: string }> {
  const lib = encodeURIComponent(payload.library || 'default')
  const path = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/${lib}/create-document`
  try {
    const res = await ctx.fetch(path, {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        input: {
          name: payload.name,
          title: payload.title,
          markdown: payload.markdown,
        },
      }),
    })
    const text = await res.text()
    let parsed: {
      result?: { document?: { name?: string; title?: string } }
      error?: { message?: string }
      message?: string
    } = {}
    try {
      parsed = text ? JSON.parse(text) : {}
    } catch {
      // ignore non-JSON body
    }
    if (!res.ok || parsed.error) {
      return {
        ok: false,
        status: res.status,
        error: parsed.error?.message || parsed.message || `Worksuite returned HTTP ${res.status}`,
      }
    }
    return {
      ok: true,
      status: res.status,
      document: parsed.result?.document?.name || payload.name,
    }
  } catch (err) {
    return {
      ok: false,
      status: 0,
      error: err instanceof Error ? err.message : String(err),
    }
  }
}

export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator?.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // Fallback below
  }
  try {
    const area = document.createElement('textarea')
    area.value = text
    area.style.position = 'fixed'
    area.style.opacity = '0'
    document.body.appendChild(area)
    area.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(area)
    return ok
  } catch {
    return false
  }
}
