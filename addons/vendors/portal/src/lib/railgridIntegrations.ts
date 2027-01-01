import type { Vendor } from '../addon'
import type { VendorsContext } from '../context'

export interface ContractAgreementSummary {
  name: string
  title: string
  counterparty: string
  category: string
  state: string
  valueCents: number
  currency: string
  expiresAt?: string
  autoRenew: boolean
  renewalRisk: string
  chainValid: boolean
}

export interface ExpenseReportSummary {
  name: string
  title: string
  employeeEmail: string
  department?: string
  state: string
  totalCents: number
  currency: string
  policyViolationCount: number
  notes?: string
}

export interface CompanionIntegrations {
  contracts: {
    available: boolean
    items: ContractAgreementSummary[]
    reason?: string
  }
  expenses: {
    available: boolean
    items: ExpenseReportSummary[]
    reason?: string
  }
}

export function emptyCompanions(): CompanionIntegrations {
  return {
    contracts: { available: false, items: [], reason: 'not checked' },
    expenses: { available: false, items: [], reason: 'not checked' },
  }
}

async function fetchOptionalList(
  ctx: Pick<VendorsContext, 'fetch' | 'cluster'>,
  path: string,
): Promise<{ ok: boolean; items: Array<Record<string, any>>; reason?: string }> {
  if (!ctx.cluster) return { ok: false, items: [], reason: 'no workspace selected' }
  try {
    const res = await ctx.fetch(`/clusters/${encodeURIComponent(ctx.cluster)}${path}`, {
      method: 'GET',
      headers: { Accept: 'application/json' },
    })
    if (!res.ok) {
      if (res.status === 401 || res.status === 403) {
        return { ok: false, items: [], reason: 'permission denied' }
      }
      if (res.status === 404 || res.status === 405) {
        return { ok: false, items: [], reason: 'not bound in this workspace' }
      }
      return { ok: false, items: [], reason: `HTTP ${res.status}` }
    }
    const body = await res.json()
    const items = Array.isArray(body?.items) ? body.items : []
    return { ok: true, items }
  } catch {
    return { ok: false, items: [], reason: 'unavailable in this workspace' }
  }
}

export async function fetchCompanionIntegrations(
  ctx: Pick<VendorsContext, 'fetch' | 'cluster'>,
): Promise<CompanionIntegrations> {
  const [contractsRes, expensesRes] = await Promise.all([
    fetchOptionalList(ctx, '/apis/contracts.samples.railgrid.ai/v1alpha1/agreements'),
    fetchOptionalList(ctx, '/apis/expenses.samples.railgrid.ai/v1alpha1/expensereports'),
  ])

  const contracts: ContractAgreementSummary[] = contractsRes.ok
    ? contractsRes.items
        .map(raw => ({
          name: String(raw?.metadata?.name || ''),
          title: String(raw?.spec?.title || raw?.metadata?.name || ''),
          counterparty: String(raw?.spec?.counterparty || ''),
          category: String(raw?.spec?.category || 'Vendor'),
          state: String(raw?.spec?.state || 'draft').toLowerCase(),
          valueCents: Number(raw?.spec?.valueCents || 0),
          currency: String(raw?.spec?.currency || 'USD'),
          expiresAt: raw?.spec?.expiresAt ? String(raw.spec.expiresAt) : undefined,
          autoRenew: raw?.spec?.autoRenew === true,
          renewalRisk: String(raw?.status?.renewalRisk || 'none').toLowerCase(),
          chainValid: raw?.status?.chainValid === true,
        }))
        .filter(item => Boolean(item.name))
    : []

  const expenses: ExpenseReportSummary[] = expensesRes.ok
    ? expensesRes.items
        .map(raw => ({
          name: String(raw?.metadata?.name || ''),
          title: String(raw?.spec?.title || raw?.metadata?.name || ''),
          employeeEmail: String(raw?.spec?.employeeEmail || ''),
          department: raw?.spec?.department ? String(raw.spec.department) : undefined,
          state: String(raw?.spec?.state || 'draft').toLowerCase(),
          totalCents: Number(raw?.status?.totalCents || 0),
          currency: String(raw?.spec?.currency || 'USD'),
          policyViolationCount: Number(raw?.status?.policyViolationCount || 0),
          notes: raw?.spec?.notes ? String(raw.spec.notes) : undefined,
        }))
        .filter(item => Boolean(item.name))
    : []

  return {
    contracts: {
      available: contractsRes.ok,
      items: contracts,
      reason: contractsRes.ok ? undefined : contractsRes.reason,
    },
    expenses: {
      available: expensesRes.ok,
      items: expenses,
      reason: expensesRes.ok ? undefined : expensesRes.reason,
    },
  }
}

function vendorTokens(vendor: Pick<Vendor, 'metadata' | 'spec'>): string[] {
  const parts = [
    vendor.metadata?.name || '',
    vendor.spec?.displayName || '',
    (vendor.spec?.domain || '').split('.')[0] || '',
  ]
  const out = new Set<string>()
  for (const raw of parts) {
    const clean = raw
      .toLowerCase()
      .replace(/\b(inc|corp|corporation|llc|ltd|cloud|app|com|io|org|workforce|web|services)\b/g, ' ')
      .trim()
    if (clean.length >= 3) out.add(clean)
    for (const tok of clean.split(/[^a-z0-9]+/)) {
      if (tok.length >= 4) out.add(tok)
    }
  }
  return Array.from(out)
}

export function matchContractsToVendor(
  vendor: Pick<Vendor, 'metadata' | 'spec'>,
  agreements: ContractAgreementSummary[],
): ContractAgreementSummary[] {
  if (!agreements.length) return []
  const tokens = vendorTokens(vendor)
  if (!tokens.length) return []
  return agreements.filter(a => {
    const hay = `${a.name} ${a.title} ${a.counterparty}`.toLowerCase()
    return tokens.some(tok => hay.includes(tok))
  })
}

export function matchExpensesToVendor(
  vendor: Pick<Vendor, 'metadata' | 'spec'>,
  reports: ExpenseReportSummary[],
): ExpenseReportSummary[] {
  if (!reports.length) return []
  const tokens = vendorTokens(vendor)
  const dept = (vendor.spec?.department || '').trim().toLowerCase()
  return reports.filter(r => {
    const hay = `${r.name} ${r.title} ${r.notes || ''}`.toLowerCase()
    if (tokens.some(tok => hay.includes(tok))) return true
    if (dept && r.department && r.department.trim().toLowerCase() === dept) return true
    return false
  })
}

export interface DirectPublishResult {
  ok: boolean
  docName?: string
  title?: string
  error?: string
}

/**
 * Fallback calling Worksuite directly with the signed-in user's session via ctx.fetch.
 * Uses the virtual `documentlibraries/<lib>/create-document` verb directly.
 */
export async function publishWorksuiteDocDirect(
  ctx: Pick<VendorsContext, 'fetch' | 'cluster'>,
  library: string,
  payload: { name: string; title: string; markdown: string },
): Promise<DirectPublishResult> {
  if (!ctx.cluster) return { ok: false, error: 'No workspace selected.' }
  const lib = encodeURIComponent(library.trim() || 'default')
  const url = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/${lib}/create-document`
  try {
    const res = await ctx.fetch(url, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ input: payload }),
    })
    const text = await res.text()
    let body: { result?: { document?: { name?: string; title?: string } }; error?: { message?: string }; message?: string } = {}
    try {
      body = text ? JSON.parse(text) : {}
    } catch {
      // non-JSON response
    }
    if (!res.ok || body.error) {
      return {
        ok: false,
        error: body.error?.message || body.message || `Worksuite returned HTTP ${res.status} ${res.statusText}`.trim(),
      }
    }
    return {
      ok: true,
      docName: body.result?.document?.name || payload.name,
      title: body.result?.document?.title || payload.title,
    }
  } catch (err) {
    return {
      ok: false,
      error: err instanceof Error ? err.message : String(err),
    }
  }
}

export function publishVendorsViewState(
  ctx: VendorsContext,
  mode: string,
  extra?: Record<string, string>,
): void {
  if (typeof ctx.publishViewState !== 'function') return
  const payload: Record<string, unknown> = {
    mode,
    ...(extra ?? {}),
  }
  if (ctx.viewStateSkillTags === true) {
    payload.skillTags = ['vendors', 'security']
  }
  ctx.publishViewState(payload as any)
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // fall through
  }
  try {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.setAttribute('readonly', '')
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    const ok = document.execCommand('copy')
    ta.remove()
    return ok
  } catch {
    return false
  }
}

export function downloadMarkdownFile(filename: string, markdown: string): void {
  const safeName = filename.replace(/[^a-zA-Z0-9._-]+/g, '-').replace(/^-+/, '') || 'risk-memo.md'
  const finalName = safeName.endsWith('.md') ? safeName : `${safeName}.md`
  const blob = new Blob([markdown], { type: 'text/markdown;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = finalName
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}
