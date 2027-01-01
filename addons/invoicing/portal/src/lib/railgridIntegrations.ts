// Companion cross-addon probes & Worksuite user-session fallback via ctx.fetch.
// Never hardcode tenant-specific addon-<uuid> names inside main.go Uses.
import { kubeResourcePath, type KubeObject, type KubeResourceRef } from '@portal/portalkit/kube'
import type { InvoicingContext } from '../context'

export const CRM_GROUP = 'crm.samples.railgrid.ai'
export const CONTRACTS_GROUP = 'contracts.samples.railgrid.ai'
export const WORKSUITE_GROUP = 'worksuite.railgrid.ai'
const V = 'v1alpha1'

const crmAccountsRef: KubeResourceRef = { group: CRM_GROUP, version: V, resource: 'accounts' }
const crmContactsRef: KubeResourceRef = { group: CRM_GROUP, version: V, resource: 'contacts' }
const crmDealsRef: KubeResourceRef = { group: CRM_GROUP, version: V, resource: 'deals' }
const agreementsRef: KubeResourceRef = { group: CONTRACTS_GROUP, version: V, resource: 'agreements' }
const worksuiteLibrariesRef: KubeResourceRef = { group: WORKSUITE_GROUP, version: V, resource: 'documentlibraries' }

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
  reason?: string
  accounts: CRMAccountItem[]
  contacts: CRMContactItem[]
  deals: CRMDealItem[]
}

export interface MatchedCRMContext {
  account: CRMAccountItem
  arrDollars: number
  contacts: CRMContactItem[]
  deals: CRMDealItem[]
  openPipelineCents: number
}

export interface ContractAgreementItem extends KubeObject {
  spec?: {
    title?: string
    templateRef?: string
    counterparty?: string
    counterpartyEmail?: string
    owner?: string
    category?: string
    valueCents?: number
    currency?: string
    state?: string
    effectiveDate?: string
    expiresAt?: string
    autoRenew?: boolean
    renewalNoticeDays?: number
  }
  status?: {
    signerCount?: number
    signedCount?: number
    chainValid?: boolean
    daysUntilExpiry?: number
    renewalRisk?: string
  }
}

export interface ContractsProbeResult {
  available: boolean
  reason?: string
  agreements: ContractAgreementItem[]
}

export interface UserSessionDocResult {
  ok: boolean
  documentRef?: string
  status: number
  message?: string
}

const unavailableCache = new Map<string, string>()

function cacheKey(cluster: string, group: string): string {
  return `${cluster}::${group}`
}

export function resetIntegrationCache(): void {
  unavailableCache.clear()
}

function normalizeToken(value: string | undefined): string {
  return (value ?? '')
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, ' ')
    .replace(/\b(inc|llc|ltd|corp|co|company|group|industrial|supply|commercial|foods)\b/g, '')
    .replace(/\s+/g, ' ')
    .trim()
}

function emailDomain(email: string | undefined): string {
  const raw = (email ?? '').trim().toLowerCase()
  const idx = raw.indexOf('@')
  if (idx < 0 || idx === raw.length - 1) return ''
  return raw.slice(idx + 1).replace(/^www\./, '')
}

function cleanDomain(domain: string | undefined): string {
  return (domain ?? '').trim().toLowerCase().replace(/^https?:\/\//, '').replace(/^www\./, '').split('/')[0]
}

async function listSafe<T extends KubeObject>(
  ctx: Pick<InvoicingContext, 'fetch' | 'cluster'>,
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
  } catch (err) {
    return { ok: false, items: [], unavailable: true, reason: err instanceof Error ? err.message : String(err) }
  }
}

export async function probeCRM(ctx: Pick<InvoicingContext, 'fetch' | 'cluster'>): Promise<CRMProbeResult> {
  const key = cacheKey(ctx.cluster, CRM_GROUP)
  const cached = unavailableCache.get(key)
  if (cached) {
    return { available: false, reason: cached, accounts: [], contacts: [], deals: [] }
  }
  const accts = await listSafe<CRMAccountItem>(ctx, crmAccountsRef)
  if (!accts.ok) {
    const reason = accts.reason || 'CRM is not bound in this workspace.'
    if (accts.unavailable) unavailableCache.set(key, reason)
    return { available: false, reason, accounts: [], contacts: [], deals: [] }
  }
  const [contacts, deals] = await Promise.all([
    listSafe<CRMContactItem>(ctx, crmContactsRef),
    listSafe<CRMDealItem>(ctx, crmDealsRef),
  ])
  return {
    available: true,
    accounts: accts.items,
    contacts: contacts.ok ? contacts.items : [],
    deals: deals.ok ? deals.items : [],
  }
}

export function matchCustomerToCRM(
  crm: CRMProbeResult,
  customer: { name?: string; displayName?: string; billingEmail?: string },
): MatchedCRMContext | null {
  if (!crm.available || crm.accounts.length === 0) return null
  const cName = (customer.name ?? '').toLowerCase().trim()
  const cNorm = normalizeToken(customer.displayName || customer.name)
  const cDom = emailDomain(customer.billingEmail)
  const cRaw = (customer.displayName ?? '').toLowerCase().trim()

  let best: { account: CRMAccountItem; score: number } | null = null
  for (const acct of crm.accounts) {
    let score = 0
    const aName = (acct.metadata?.name ?? '').toLowerCase().trim()
    const aDisp = (acct.spec?.displayName ?? '').toLowerCase().trim()
    const aNorm = normalizeToken(acct.spec?.displayName || acct.metadata?.name)
    const aDom = cleanDomain(acct.spec?.domain)

    if (cName && aName === cName) score = Math.max(score, 100)
    if (cRaw && aDisp === cRaw) score = Math.max(score, 95)
    if (cDom && aDom && (cDom === aDom || cDom.endsWith('.' + aDom) || aDom.endsWith('.' + cDom))) {
      score = Math.max(score, 90)
    }
    if (cNorm && aNorm) {
      if (cNorm === aNorm) score = Math.max(score, 85)
      else if (cNorm.length >= 4 && aNorm.length >= 4 && (cNorm.includes(aNorm) || aNorm.includes(cNorm))) {
        score = Math.max(score, 60)
      }
    }
    if (score > 0 && (!best || score > best.score)) {
      best = { account: acct, score }
    }
  }
  if (!best) return null

  const ref = best.account.metadata.name
  const contacts = crm.contacts.filter(c => c.spec?.accountRef === ref)
  const deals = crm.deals.filter(d => d.spec?.accountRef === ref)
  const openPipelineCents = deals.reduce((sum, d) => {
    const stage = (d.spec?.stage ?? '').toLowerCase()
    if (stage === 'won' || stage === 'lost' || stage === 'closed_won' || stage === 'closed_lost') return sum
    return sum + Math.trunc(d.spec?.amountCents ?? 0)
  }, 0)
  const arrCents = Math.trunc(best.account.spec?.arrCents ?? 0)
  return {
    account: best.account,
    arrDollars: arrCents / 100,
    contacts,
    deals,
    openPipelineCents: best.account.status?.openPipelineCents ?? openPipelineCents,
  }
}

export function formatArrDollars(arrCents: number | undefined | null): string {
  const cents = Math.trunc(arrCents ?? 0)
  if (cents <= 0) return '$0'
  const dollars = Math.trunc(cents / 100)
  if (dollars >= 1_000_000) {
    const tenths = Math.round(dollars / 100_000)
    return `$${(tenths / 10).toFixed(tenths % 10 === 0 ? 0 : 1)}M`
  }
  if (dollars >= 10_000) {
    const k = Math.round(dollars / 1_000)
    return `$${k}k`
  }
  return `$${String(dollars).replace(/\B(?=(\d{3})+(?!\d))/g, ',')}`
}

export async function probeContracts(ctx: Pick<InvoicingContext, 'fetch' | 'cluster'>): Promise<ContractsProbeResult> {
  const key = cacheKey(ctx.cluster, CONTRACTS_GROUP)
  const cached = unavailableCache.get(key)
  if (cached) {
    return { available: false, reason: cached, agreements: [] }
  }
  const res = await listSafe<ContractAgreementItem>(ctx, agreementsRef)
  if (!res.ok) {
    const reason = res.reason || 'Contracts is not bound in this workspace.'
    if (res.unavailable) unavailableCache.set(key, reason)
    return { available: false, reason, agreements: [] }
  }
  return { available: true, agreements: res.items }
}

const ACTIVE_CONTRACT_STATES = new Set(['signed', 'partially_signed', 'sent'])

export function matchCustomerAgreements(
  contracts: ContractsProbeResult,
  customer: { name?: string; displayName?: string; billingEmail?: string },
): ContractAgreementItem[] {
  if (!contracts.available || contracts.agreements.length === 0) return []
  const cNorm = normalizeToken(customer.displayName || customer.name)
  const cDom = emailDomain(customer.billingEmail)
  const cRaw = (customer.displayName ?? '').toLowerCase().trim()

  const matches = contracts.agreements.filter(ag => {
    const state = (ag.spec?.state ?? '').toLowerCase()
    if (!ACTIVE_CONTRACT_STATES.has(state)) return false
    const cpRaw = (ag.spec?.counterparty ?? '').toLowerCase().trim()
    const cpNorm = normalizeToken(ag.spec?.counterparty)
    const cpDom = emailDomain(ag.spec?.counterpartyEmail)
    if (cRaw && cpRaw && cRaw === cpRaw) return true
    if (cDom && cpDom && cDom === cpDom) return true
    if (cNorm && cpNorm) {
      if (cNorm === cpNorm) return true
      if (cNorm.length >= 4 && cpNorm.length >= 4 && (cNorm.includes(cpNorm) || cpNorm.includes(cNorm))) return true
    }
    return false
  })

  return matches.sort((a, b) => {
    const aSigned = a.spec?.state === 'signed' ? 0 : 1
    const bSigned = b.spec?.state === 'signed' ? 0 : 1
    if (aSigned !== bSigned) return aSigned - bSigned
    return (a.spec?.title ?? a.metadata.name).localeCompare(b.spec?.title ?? b.metadata.name)
  })
}

/**
 * Fallback helper calling Worksuite's virtual default document library directly
 * with the signed-in user's session via ctx.fetch when the add-on backend's
 * cross-addon verbcall returns unavailable (403/404).
 */
export async function publishWorksuiteDocWithUserSession(
  ctx: Pick<InvoicingContext, 'fetch' | 'cluster'>,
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
  } catch (err) {
    return { ok: false, status: 0, message: err instanceof Error ? err.message : String(err) }
  }
}

/**
 * Formula-safe RFC 4180 CSV cell escaping guarding against spreadsheet formula
 * injection (=, +, -, @, tab, CR, LF, or leading whitespace + formula char).
 */
export function csvEscapeCell(raw: string | number | null | undefined): string {
  let s = raw === null || raw === undefined ? '' : String(raw)
  if (typeof raw === 'string' && s.length > 0) {
    const first = s[0]
    const trimmed = s.replace(/^[ \t\r\n]+/, '')
    if (
      first === '=' ||
      first === '+' ||
      first === '-' ||
      first === '@' ||
      first === '\t' ||
      first === '\r' ||
      first === '\n' ||
      (trimmed.length > 0 && /^[=+\-@]/.test(trimmed[0]))
    ) {
      s = `'${s}`
    }
  }
  if (/[",\r\n]/.test(s)) {
    return `"${s.replace(/"/g, '""')}"`
  }
  return s
}

export function triggerMarkdownDownload(filename: string, markdown: string): void {
  const safeName = filename.endsWith('.md') ? filename : `${filename}.md`
  const blob = new Blob([markdown], { type: 'text/markdown;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = safeName
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator?.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // Fallback below.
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
