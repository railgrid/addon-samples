import { kubeResourcePath, kubeVerbPath } from '@portal/portalkit/kube'
import type { ExpenseItem, ExpenseReport } from '../addon'
import type { ExpensesContext } from '../context'

export const WORKSUITE_GROUP = 'worksuite.railgrid.ai'
export const WORKSUITE_VERSION = 'v1alpha1'
export const APPROVALS_GROUP = 'approvals.samples.railgrid.ai'
export const APPROVALS_VERSION = 'v1alpha1'
export const VENDORS_GROUP = 'vendors.samples.railgrid.ai'
export const VENDORS_VERSION = 'v1alpha1'

export interface CompanionApproval {
  name: string
  title: string
  category: string
  state: string
  priority: string
  requester: string
  team: string
  amountCents: number
  currency: string
  slaBreached: boolean
  currentStageIndex: number
  stageCount: number
  dueAt?: string
  matchedReason?: string
}

export interface CompanionVendor {
  name: string
  displayName: string
  slug: string
  domain: string
  category: string
  status: string
  riskTier: 'critical' | 'high' | 'medium' | 'low'
  riskScore: number
  soc2Expired: boolean
  soc2ExpiringSoon: boolean
  dpaSigned: boolean
  ssoEnabled: boolean
  annualSpendCents: number
}

export interface CompanionResult<T> {
  available: boolean
  items: T[]
  reason?: string
}

export interface SessionWorksuitePublishResult {
  documentName: string
  title: string
  document?: Record<string, unknown>
}

interface RawList<T> {
  items?: T[]
}

function isUnavailableStatus(status: number): boolean {
  return status === 401 || status === 403 || status === 404 || status === 405
}

export async function fetchCompanionApprovals(
  ctx: Pick<ExpensesContext, 'fetch' | 'cluster'>,
): Promise<CompanionResult<CompanionApproval>> {
  if (!ctx.cluster) return { available: false, items: [], reason: 'No workspace selected' }
  try {
    const path = kubeResourcePath(ctx.cluster, {
      group: APPROVALS_GROUP,
      version: APPROVALS_VERSION,
      resource: 'approvalrequests',
    })
    const resp = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } })
    if (isUnavailableStatus(resp.status)) {
      return { available: false, items: [], reason: 'Approvals add-on not installed or access denied' }
    }
    if (!resp.ok) {
      return { available: false, items: [], reason: `HTTP ${resp.status}` }
    }
    const data = (await resp.json()) as RawList<{
      metadata?: { name?: string }
      spec?: {
        title?: string
        category?: string
        state?: string
        priority?: string
        requester?: string
        team?: string
        amountCents?: number
        currency?: string
        currentStageIndex?: number
        dueAt?: string
      }
      status?: {
        slaBreached?: boolean
        stageCount?: number
      }
    }>
    const items: CompanionApproval[] = (data.items ?? []).map(raw => ({
      name: raw.metadata?.name ?? '',
      title: raw.spec?.title || raw.metadata?.name || 'Approval Request',
      category: raw.spec?.category || 'purchase',
      state: raw.spec?.state || 'pending',
      priority: raw.spec?.priority || 'normal',
      requester: raw.spec?.requester || '',
      team: raw.spec?.team || '',
      amountCents: raw.spec?.amountCents ?? 0,
      currency: raw.spec?.currency || 'USD',
      slaBreached: !!raw.status?.slaBreached,
      currentStageIndex: raw.spec?.currentStageIndex ?? 0,
      stageCount: raw.status?.stageCount ?? 1,
      dueAt: raw.spec?.dueAt,
    }))
    return { available: true, items: items.filter(it => !!it.name) }
  } catch (err) {
    return {
      available: false,
      items: [],
      reason: err instanceof Error ? err.message : 'Approvals unavailable',
    }
  }
}

export async function fetchCompanionVendors(
  ctx: Pick<ExpensesContext, 'fetch' | 'cluster'>,
): Promise<CompanionResult<CompanionVendor>> {
  if (!ctx.cluster) return { available: false, items: [], reason: 'No workspace selected' }
  try {
    const path = kubeResourcePath(ctx.cluster, {
      group: VENDORS_GROUP,
      version: VENDORS_VERSION,
      resource: 'vendors',
    })
    const resp = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } })
    if (isUnavailableStatus(resp.status)) {
      return { available: false, items: [], reason: 'Vendors add-on not installed or access denied' }
    }
    if (!resp.ok) {
      return { available: false, items: [], reason: `HTTP ${resp.status}` }
    }
    const data = (await resp.json()) as RawList<{
      metadata?: { name?: string }
      spec?: {
        displayName?: string
        slug?: string
        domain?: string
        category?: string
        status?: string
        riskTier?: string
        dpaSigned?: boolean
        ssoEnabled?: boolean
        annualSpendCents?: number
      }
      status?: {
        riskScore?: number
        soc2Expired?: boolean
        soc2ExpiringSoon?: boolean
      }
    }>
    const normalizeTier = (t: string | undefined): CompanionVendor['riskTier'] => {
      if (t === 'critical' || t === 'high' || t === 'low') return t
      return 'medium'
    }
    const items: CompanionVendor[] = (data.items ?? []).map(raw => ({
      name: raw.metadata?.name ?? '',
      displayName: raw.spec?.displayName || raw.metadata?.name || 'Vendor',
      slug: raw.spec?.slug || raw.metadata?.name || '',
      domain: raw.spec?.domain || '',
      category: raw.spec?.category || 'other',
      status: raw.spec?.status || 'active',
      riskTier: normalizeTier(raw.spec?.riskTier),
      riskScore: raw.status?.riskScore ?? 0,
      soc2Expired: !!raw.status?.soc2Expired,
      soc2ExpiringSoon: !!raw.status?.soc2ExpiringSoon,
      dpaSigned: !!raw.spec?.dpaSigned,
      ssoEnabled: !!raw.spec?.ssoEnabled,
      annualSpendCents: raw.spec?.annualSpendCents ?? 0,
    }))
    return { available: true, items: items.filter(it => !!it.name) }
  } catch (err) {
    return {
      available: false,
      items: [],
      reason: err instanceof Error ? err.message : 'Vendors unavailable',
    }
  }
}

function normalizeToken(s: string): string {
  return s.toLowerCase().replace(/[^a-z0-9]+/g, ' ').trim()
}

export function matchApprovalsForReport(
  approvals: CompanionApproval[],
  report: ExpenseReport,
  totalCents: number,
): CompanionApproval[] {
  const rName = (report.metadata.name || '').toLowerCase()
  const rTitle = normalizeToken(report.spec?.title || '')
  const rEmail = (report.spec?.employeeEmail || '').toLowerCase()
  const rDept = (report.spec?.department || '').toLowerCase()

  const out: CompanionApproval[] = []
  for (const a of approvals) {
    const aTitle = normalizeToken(a.title)
    const aReq = a.requester.toLowerCase()
    const aTeam = a.team.toLowerCase()
    let reason = ''
    if (rName && (a.name.toLowerCase().includes(rName) || aTitle.includes(normalizeToken(rName)))) {
      reason = 'Report reference match'
    } else if (rTitle && aTitle && (aTitle.includes(rTitle) || rTitle.includes(aTitle))) {
      reason = 'Title match'
    } else if (rEmail && aReq === rEmail && (a.category === 'purchase' || (totalCents > 0 && a.amountCents === totalCents))) {
      reason = 'Requester purchase match'
    } else if (rDept && aTeam === rDept && a.category === 'purchase') {
      reason = 'Department purchase'
    }
    if (reason) {
      out.push({ ...a, matchedReason: reason })
    }
  }
  return out
}

export function matchVendorForMerchant(
  vendors: CompanionVendor[],
  merchant: string,
): CompanionVendor | null {
  const m = normalizeToken(merchant)
  if (!m) return null
  for (const v of vendors) {
    const names = [v.displayName, v.name, v.slug, v.domain.split('.')[0] ?? '']
      .map(normalizeToken)
      .filter(s => s.length >= 3)
    if (names.some(n => m === n || m.includes(n) || n.includes(m))) {
      return v
    }
  }
  return null
}

export function matchVendorsForItems(
  vendors: CompanionVendor[],
  items: ExpenseItem[],
): CompanionVendor[] {
  const seen = new Set<string>()
  const out: CompanionVendor[] = []
  for (const item of items) {
    const match = matchVendorForMerchant(vendors, item.merchant)
    if (match && !seen.has(match.name)) {
      seen.add(match.name)
      out.push(match)
    }
  }
  return out
}

export function vendorRiskTone(tier: CompanionVendor['riskTier']): 'danger' | 'warning' | 'muted' | 'success' {
  switch (tier) {
    case 'critical':
    case 'high':
      return 'danger'
    case 'medium':
      return 'warning'
    case 'low':
      return 'success'
  }
}

export async function publishWorksuiteDocumentWithSession(
  ctx: Pick<ExpensesContext, 'fetch' | 'cluster'>,
  input: { name: string; title: string; markdown: string; parentName?: string },
): Promise<SessionWorksuitePublishResult> {
  const path = kubeVerbPath(
    ctx.cluster,
    { group: WORKSUITE_GROUP, version: WORKSUITE_VERSION, resource: 'documentlibraries' },
    'default',
    'create-document',
  )
  const payload: Record<string, string> = {
    name: input.name,
    title: input.title,
    markdown: input.markdown,
  }
  if (input.parentName?.trim()) {
    payload.parentName = input.parentName.trim()
  }
  const resp = await ctx.fetch(path, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'application/json',
    },
    body: JSON.stringify({ input: payload }),
  })
  const text = await resp.text()
  let parsed: {
    result?: { document?: Record<string, unknown> }
    error?: { message?: string; code?: string }
    message?: string
  } = {}
  try {
    parsed = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response
  }
  if (!resp.ok || parsed.error) {
    throw new Error(
      parsed.error?.message ||
        parsed.message ||
        `Worksuite returned HTTP ${resp.status}. You can copy or download the Markdown packet instead.`,
    )
  }
  const doc = parsed.result?.document
  const createdName = typeof doc?.name === 'string' && doc.name.trim() ? doc.name.trim() : input.name
  return {
    documentName: createdName,
    title: input.title,
    document: doc,
  }
}
