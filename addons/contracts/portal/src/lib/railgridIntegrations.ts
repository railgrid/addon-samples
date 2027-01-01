// Companion cross-addon integrations via ctx.fetch (crm.samples.railgrid.ai &
// invoicing.samples.railgrid.ai), Code PR correlation, contract clause extraction,
// and formula-safe RFC 4180 CSV & Markdown export utilities.

import type { AgreementSummary, CodePRSummary, IntegrationsResponse } from '../addon'
import type { ContractsContext } from '../context'

export const CRM_GROUP = 'crm.samples.railgrid.ai'
export const CRM_VERSION = 'v1alpha1'

export const INVOICING_GROUP = 'invoicing.samples.railgrid.ai'
export const INVOICING_VERSION = 'v1alpha1'

export interface CRMAccountRecord {
  name: string
  displayName: string
  domain?: string
  industry?: string
  tier: string
  arrCents: number
  arrDollars: number
  owner?: string
  healthScore?: number
  dealCount: number
  openPipelineCents: number
  wonRevenueCents: number
}

export interface CRMDealRecord {
  name: string
  accountRef: string
  displayName: string
  amountCents: number
  currency: string
  stage: string
  probability?: number
  expectedCloseDate?: string
  owner?: string
  nextStep?: string
}

export interface CRMDirectory {
  available: boolean
  reason?: string
  accounts: CRMAccountRecord[]
  deals: CRMDealRecord[]
}

export interface CRMMatch {
  account: CRMAccountRecord
  deals: CRMDealRecord[]
  liveARRDollars: number
  openPipelineCents: number
  varianceCents: number
}

export interface InvoicingCustomerRecord {
  name: string
  displayName: string
  billingEmail?: string
  paymentTermsDays: number
  currency: string
  invoiceCount: number
  openBalanceCents: number
  totalPaidCents: number
  overdueCount: number
}

export interface InvoiceRecord {
  name: string
  invoiceNumber: string
  customerRef: string
  currency: string
  state: string
  issuedAt?: string
  dueAt?: string
  totalCents: number
  paidCents: number
  balanceDueCents: number
  overdue: boolean
  daysPastDue: number
}

export interface InvoicingDirectory {
  available: boolean
  reason?: string
  customers: InvoicingCustomerRecord[]
  invoices: InvoiceRecord[]
}

export type ARStatus = 'overdue' | 'open' | 'paid' | 'draft' | 'none'

export interface InvoicingMatch {
  customer: InvoicingCustomerRecord
  invoices: InvoiceRecord[]
  arStatus: ARStatus
  openBalanceCents: number
  totalPaidCents: number
  overdueCount: number
  overdueBalanceCents: number
}

export interface ContractClauseItem {
  id: string
  index: number
  title: string
  snippet: string
  riskArea?: 'liability' | 'renewal' | 'security' | 'payment' | 'standard'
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

function asBool(v: unknown): boolean {
  return v === true
}

async function listCompanionResource(
  ctx: Pick<ContractsContext, 'fetch' | 'cluster'>,
  group: string,
  version: string,
  resource: string,
): Promise<{ ok: boolean; status: number; items: NonNullable<RawKubeList['items']> }> {
  const path = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/${group}/${version}/${resource}`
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

const CACHE_TTL_MS = 30_000
const crmCache = new Map<string, { at: number; data: CRMDirectory }>()
const invoicingCache = new Map<string, { at: number; data: InvoicingDirectory }>()

export function resetCompanionCaches(): void {
  crmCache.clear()
  invoicingCache.clear()
}

/**
 * Probes companion addon-crm (crm.samples.railgrid.ai) for Accounts & Deals via
 * ctx.fetch. Degrades cleanly to { available: false } on 404/403/network error.
 */
export async function probeCRMDirectory(
  ctx: Pick<ContractsContext, 'fetch' | 'cluster'>,
  options?: { force?: boolean },
): Promise<CRMDirectory> {
  if (!ctx.cluster) {
    return { available: false, reason: 'No workspace selected', accounts: [], deals: [] }
  }
  const cached = crmCache.get(ctx.cluster)
  if (!options?.force && cached && Date.now() - cached.at < CACHE_TTL_MS) {
    return cached.data
  }

  const [accountsRes, dealsRes] = await Promise.all([
    listCompanionResource(ctx, CRM_GROUP, CRM_VERSION, 'accounts'),
    listCompanionResource(ctx, CRM_GROUP, CRM_VERSION, 'deals'),
  ])

  if (!accountsRes.ok && !dealsRes.ok) {
    const result: CRMDirectory = {
      available: false,
      reason:
        accountsRes.status === 403 || dealsRes.status === 403
          ? 'CRM access not permitted in workspace'
          : 'CRM add-on (crm.samples.railgrid.ai) not bound',
      accounts: [],
      deals: [],
    }
    crmCache.set(ctx.cluster, { at: Date.now(), data: result })
    return result
  }

  const accounts: CRMAccountRecord[] = accountsRes.items
    .map(item => {
      const name = item.metadata?.name ?? ''
      const spec = item.spec ?? {}
      const status = item.status ?? {}
      const arrCents = asNumber(spec.arrCents) ?? 0
      return {
        name,
        displayName: asString(spec.displayName) ?? name,
        domain: asString(spec.domain),
        industry: asString(spec.industry),
        tier: asString(spec.tier) ?? 'mid-market',
        arrCents,
        arrDollars: arrCents / 100,
        owner: asString(spec.owner),
        healthScore: asNumber(spec.healthScore),
        dealCount: asNumber(status.dealCount) ?? 0,
        openPipelineCents: asNumber(status.openPipelineCents) ?? 0,
        wonRevenueCents: asNumber(status.wonRevenueCents) ?? 0,
      }
    })
    .filter(a => a.name)

  const deals: CRMDealRecord[] = dealsRes.items
    .map(item => {
      const name = item.metadata?.name ?? ''
      const spec = item.spec ?? {}
      return {
        name,
        accountRef: asString(spec.accountRef) ?? '',
        displayName: asString(spec.displayName) ?? name,
        amountCents: asNumber(spec.amountCents) ?? 0,
        currency: asString(spec.currency) ?? 'USD',
        stage: asString(spec.stage) ?? 'lead',
        probability: asNumber(spec.probability),
        expectedCloseDate: asString(spec.expectedCloseDate),
        owner: asString(spec.owner),
        nextStep: asString(spec.nextStep),
      }
    })
    .filter(d => d.name)

  const result: CRMDirectory = { available: true, accounts, deals }
  crmCache.set(ctx.cluster, { at: Date.now(), data: result })
  return result
}

/**
 * Probes companion addon-invoicing (invoicing.samples.railgrid.ai) for
 * CustomerAccounts & Invoices via ctx.fetch. Degrades cleanly on 404/403.
 */
export async function probeInvoicingDirectory(
  ctx: Pick<ContractsContext, 'fetch' | 'cluster'>,
  options?: { force?: boolean },
): Promise<InvoicingDirectory> {
  if (!ctx.cluster) {
    return { available: false, reason: 'No workspace selected', customers: [], invoices: [] }
  }
  const cached = invoicingCache.get(ctx.cluster)
  if (!options?.force && cached && Date.now() - cached.at < CACHE_TTL_MS) {
    return cached.data
  }

  const [customersRes, invoicesRes] = await Promise.all([
    listCompanionResource(ctx, INVOICING_GROUP, INVOICING_VERSION, 'customeraccounts'),
    listCompanionResource(ctx, INVOICING_GROUP, INVOICING_VERSION, 'invoices'),
  ])

  if (!customersRes.ok && !invoicesRes.ok) {
    const result: InvoicingDirectory = {
      available: false,
      reason:
        customersRes.status === 403 || invoicesRes.status === 403
          ? 'Invoicing access not permitted in workspace'
          : 'Invoicing add-on (invoicing.samples.railgrid.ai) not bound',
      customers: [],
      invoices: [],
    }
    invoicingCache.set(ctx.cluster, { at: Date.now(), data: result })
    return result
  }

  const customers: InvoicingCustomerRecord[] = customersRes.items
    .map(item => {
      const name = item.metadata?.name ?? ''
      const spec = item.spec ?? {}
      const status = item.status ?? {}
      return {
        name,
        displayName: asString(spec.displayName) ?? name,
        billingEmail: asString(spec.billingEmail),
        paymentTermsDays: asNumber(spec.paymentTermsDays) ?? 30,
        currency: asString(spec.currency) ?? 'USD',
        invoiceCount: asNumber(status.invoiceCount) ?? 0,
        openBalanceCents: asNumber(status.openBalanceCents) ?? 0,
        totalPaidCents: asNumber(status.totalPaidCents) ?? 0,
        overdueCount: asNumber(status.overdueCount) ?? 0,
      }
    })
    .filter(c => c.name)

  const invoices: InvoiceRecord[] = invoicesRes.items
    .map(item => {
      const name = item.metadata?.name ?? ''
      const spec = item.spec ?? {}
      const status = item.status ?? {}
      return {
        name,
        invoiceNumber: asString(spec.invoiceNumber) ?? name,
        customerRef: asString(spec.customerRef) ?? '',
        currency: asString(spec.currency) ?? 'USD',
        state: asString(spec.state) ?? 'draft',
        issuedAt: asString(spec.issuedAt),
        dueAt: asString(spec.dueAt),
        totalCents: asNumber(status.totalCents) ?? 0,
        paidCents: asNumber(status.paidCents) ?? 0,
        balanceDueCents: asNumber(status.balanceDueCents) ?? 0,
        overdue: asBool(status.overdue),
        daysPastDue: asNumber(status.daysPastDue) ?? 0,
      }
    })
    .filter(inv => inv.name)

  const result: InvoicingDirectory = { available: true, customers, invoices }
  invoicingCache.set(ctx.cluster, { at: Date.now(), data: result })
  return result
}

const COMPANY_SUFFIXES = new Set([
  'inc',
  'incorporated',
  'llc',
  'ltd',
  'limited',
  'corp',
  'corporation',
  'co',
  'company',
  'systems',
  'technologies',
  'tech',
  'group',
  'holdings',
  'gmbh',
  'plc',
])

export function normalizeEntityName(raw: string | undefined): string {
  if (!raw) return ''
  const tokens = raw
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, ' ')
    .trim()
    .split(/\s+/)
    .filter(t => t && !COMPANY_SUFFIXES.has(t))
  return tokens.join(' ')
}

function emailRootDomain(email: string | undefined): string {
  if (!email || !email.includes('@')) return ''
  const host = email.split('@')[1]?.trim().toLowerCase() ?? ''
  return host.split('.')[0] ?? ''
}

function hostRootDomain(domain: string | undefined): string {
  if (!domain) return ''
  const cleaned = domain.toLowerCase().replace(/^https?:\/\//, '').replace(/^www\./, '').split('/')[0] ?? ''
  return cleaned.split('.')[0] ?? ''
}

function scoreEntityMatch(
  counterparty: string | undefined,
  counterpartyEmail: string | undefined,
  candidateDisplayName: string,
  candidateResourceName: string,
  candidateDomainOrEmail?: string,
): number {
  const normCP = normalizeEntityName(counterparty)
  const normCand = normalizeEntityName(candidateDisplayName)
  const normRes = normalizeEntityName(candidateResourceName)
  const cpRoot = emailRootDomain(counterpartyEmail)
  const candRoot = candidateDomainOrEmail?.includes('@')
    ? emailRootDomain(candidateDomainOrEmail)
    : hostRootDomain(candidateDomainOrEmail)

  if (normCP && normCand && normCP === normCand) return 100
  if (cpRoot && candRoot && cpRoot.length >= 3 && cpRoot === candRoot) return 90
  if (normCP && normCand && (normCP.includes(normCand) || normCand.includes(normCP))) return 75
  if (normCP && normRes && (normCP.includes(normRes) || normRes.includes(normCP))) return 65

  const cpTokens = new Set(normCP.split(' ').filter(t => t.length >= 3))
  const candTokens = normCand.split(' ').filter(t => t.length >= 3)
  let shared = 0
  for (const tok of candTokens) {
    if (cpTokens.has(tok)) shared++
  }
  if (shared > 0) return shared * 30
  return 0
}

/**
 * Matches an agreement to a live CRM Account (using spec.displayName & domain)
 * and its Deals, exposing live ARR in dollars via spec.arrCents / 100.
 */
export function matchAgreementCRM(
  crm: CRMDirectory | null | undefined,
  opts: { counterparty?: string; counterpartyEmail?: string; valueCents?: number },
): CRMMatch | null {
  if (!crm?.available || crm.accounts.length === 0) return null

  let best: CRMAccountRecord | null = null
  let bestScore = 0
  for (const acc of crm.accounts) {
    const score = scoreEntityMatch(opts.counterparty, opts.counterpartyEmail, acc.displayName, acc.name, acc.domain)
    if (score > bestScore) {
      bestScore = score
      best = acc
    }
  }
  if (!best || bestScore < 30) return null

  const deals = crm.deals
    .filter(d => d.accountRef === best.name)
    .sort((a, b) => b.amountCents - a.amountCents)
  const openPipelineCents = deals
    .filter(d => d.stage !== 'closed-won' && d.stage !== 'closed-lost')
    .reduce((sum, d) => sum + d.amountCents, 0)

  return {
    account: best,
    deals,
    liveARRDollars: best.arrCents / 100,
    openPipelineCents: openPipelineCents || best.openPipelineCents,
    varianceCents: (opts.valueCents ?? 0) - best.arrCents,
  }
}

/**
 * Matches an agreement to an Invoicing CustomerAccount and its Invoices,
 * surfacing live AR status (overdue / open / paid / draft).
 */
export function matchAgreementInvoicing(
  invoicing: InvoicingDirectory | null | undefined,
  opts: { counterparty?: string; counterpartyEmail?: string },
): InvoicingMatch | null {
  if (!invoicing?.available || invoicing.customers.length === 0) return null

  let best: InvoicingCustomerRecord | null = null
  let bestScore = 0
  for (const cust of invoicing.customers) {
    const score = scoreEntityMatch(opts.counterparty, opts.counterpartyEmail, cust.displayName, cust.name, cust.billingEmail)
    if (score > bestScore) {
      bestScore = score
      best = cust
    }
  }
  if (!best || bestScore < 30) return null

  const invoices = invoicing.invoices
    .filter(inv => inv.customerRef === best.name && inv.state !== 'voided')
    .sort((a, b) => (b.dueAt ?? b.issuedAt ?? '').localeCompare(a.dueAt ?? a.issuedAt ?? ''))

  const overdueInvoices = invoices.filter(inv => inv.overdue && inv.balanceDueCents > 0)
  const overdueCount = Math.max(best.overdueCount, overdueInvoices.length)
  const overdueBalanceCents = overdueInvoices.reduce((sum, inv) => sum + inv.balanceDueCents, 0)
  const openBalanceCents =
    invoices.length > 0
      ? invoices.reduce((sum, inv) => sum + (inv.state === 'issued' || inv.state === 'partially_paid' ? inv.balanceDueCents : 0), 0)
      : best.openBalanceCents
  const totalPaidCents =
    invoices.length > 0
      ? invoices.reduce((sum, inv) => sum + inv.paidCents, 0)
      : best.totalPaidCents

  let arStatus: ARStatus = 'none'
  if (overdueCount > 0 || overdueBalanceCents > 0) arStatus = 'overdue'
  else if (openBalanceCents > 0) arStatus = 'open'
  else if (totalPaidCents > 0 || invoices.some(i => i.state === 'paid')) arStatus = 'paid'
  else if (invoices.some(i => i.state === 'draft')) arStatus = 'draft'

  return {
    customer: best,
    invoices,
    arStatus,
    openBalanceCents,
    totalPaidCents,
    overdueCount,
    overdueBalanceCents,
  }
}

/**
 * Matches Code PullRequests relevant to a contract's category, template, or counterparty.
 */
export function matchAgreementCodePRs(
  integrations: IntegrationsResponse | null | undefined,
  opts: { title?: string; counterparty?: string; category?: string; templateRef?: string },
): CodePRSummary[] {
  if (!integrations?.code?.available) return []
  const prs = integrations.code.pullRequests ?? []
  if (prs.length === 0) return []

  const tokens = new Set<string>(
    [opts.title, opts.counterparty, opts.category, opts.templateRef]
      .flatMap(raw =>
        (raw ?? '')
          .toLowerCase()
          .split(/[^a-z0-9]+/)
          .filter(t => t.length >= 3),
      ),
  )

  const scored = prs.map(pr => {
    let score = pr.merged ? 0 : 1
    const hay = `${pr.name} ${pr.title ?? ''} ${pr.branch ?? ''} ${pr.repositoryRef ?? ''}`.toLowerCase()
    for (const tok of tokens) {
      if (hay.includes(tok)) score += 3
    }
    return { pr, score }
  })

  const matched = scored.filter(s => s.score > 1).sort((a, b) => b.score - a.score).slice(0, 4).map(s => s.pr)
  return matched.length > 0 ? matched : prs.slice(0, 3)
}

/**
 * Extracts structured contract clauses from Markdown headings (## / ###) for
 * the Clause & Signature Stepper on AgreementDetail.
 */
export function extractContractClauses(markdown: string | undefined): ContractClauseItem[] {
  if (!markdown) return []
  const lines = markdown.replace(/\r\n/g, '\n').split('\n')
  const items: ContractClauseItem[] = []
  for (let i = 0; i < lines.length; i++) {
    const match = lines[i].match(/^#{2,3}\s+(.+)$/)
    if (!match) continue
    const rawTitle = match[1].trim().replace(/^\d+\.\s*/, '')
    let snippet = ''
    for (let j = i + 1; j < Math.min(lines.length, i + 6); j++) {
      const next = lines[j].trim()
      if (!next) continue
      if (next.startsWith('#')) break
      snippet = next.replace(/^[-*]\s+/, '').replace(/\*\*/g, '').slice(0, 110)
      break
    }
    const lower = `${rawTitle} ${snippet}`.toLowerCase()
    let riskArea: ContractClauseItem['riskArea'] = 'standard'
    if (lower.includes('liability') || lower.includes('indemn') || lower.includes('warranty')) {
      riskArea = 'liability'
    } else if (lower.includes('fee') || lower.includes('payment') || lower.includes('invoic') || lower.includes('price')) {
      riskArea = 'payment'
    } else if (lower.includes('renew') || /\bterm\b/.test(lower) || lower.includes('termination')) {
      riskArea = 'renewal'
    } else if (lower.includes('security') || lower.includes('confidential') || lower.includes('gdpr') || lower.includes('data') || lower.includes('breach')) {
      riskArea = 'security'
    }
    items.push({
      id: `clause-${items.length + 1}`,
      index: items.length + 1,
      title: rawTitle,
      snippet,
      riskArea,
    })
  }
  return items
}

/**
 * Formula-safe RFC 4180 CSV cell escaping (CWE-1236).
 * Neutralizes leading =, +, -, @, \t, \r, \n and leading whitespace before
 * formula triggers (or whitespace-leading cells that spreadsheets may trim) with
 * a leading single quote, then quotes RFC 4180 delimiters (", ,, \r, \n).
 */
export function escapeCSVCell(raw: string | number | boolean | null | undefined): string {
  if (raw === null || raw === undefined) return ''
  if (typeof raw === 'number') {
    return Number.isFinite(raw) ? String(raw) : ''
  }
  const value = String(raw)
  let safe = value
  if (safe.length > 0) {
    const first = safe[0]
    const trimmed = safe.replace(/^\s+/, '')
    if (
      first === '=' ||
      first === '+' ||
      first === '-' ||
      first === '@' ||
      first === '\t' ||
      first === '\r' ||
      first === '\n' ||
      /^\s/.test(safe) && (trimmed.length === 0 || /^[=+\-@\t\r\n]/.test(trimmed) || /^\s+[\t\r\n]/.test(safe)) ||
      /^\s+[=+\-@\t\r\n]/.test(safe)
    ) {
      safe = `'${safe}`
    }
  }
  if (/[",\r\n]/.test(safe)) {
    return `"${safe.replace(/"/g, '""')}"`
  }
  return safe
}

export function buildAgreementsCSV(
  rows: AgreementSummary[],
  crm?: CRMDirectory | null,
  invoicing?: InvoicingDirectory | null,
): string {
  const headers = [
    'Agreement',
    'Title',
    'Counterparty',
    'Category',
    'State',
    'ValueCents',
    'Currency',
    'Owner',
    'EffectiveDate',
    'ExpiresAt',
    'AutoRenew',
    'RenewalNoticeDays',
    'RenewalRisk',
    'DaysUntilExpiry',
    'SignedCount',
    'SignerCount',
    'ChainValid',
    'DocumentSHA256',
    'WorksuiteRedlineDoc',
    'CRMAccount',
    'CRMLiveARRDollars',
    'InvoicingARStatus',
    'InvoicingOpenBalanceCents',
  ]
  const lines = [headers.join(',')]
  for (const r of rows) {
    const crmMatch = matchAgreementCRM(crm, r)
    const invMatch = matchAgreementInvoicing(invoicing, r)
    lines.push(
      [
        r.name,
        r.title,
        r.counterparty,
        r.category,
        r.state,
        r.valueCents,
        r.currency,
        r.owner ?? '',
        r.effectiveDate ?? '',
        r.expiresAt ?? '',
        r.autoRenew ? 'true' : 'false',
        r.renewalNoticeDays,
        r.renewalRisk,
        r.daysUntilExpiry ?? '',
        r.signedCount,
        r.signerCount,
        r.chainValid ? 'true' : 'false',
        r.documentSHA256 ?? '',
        r.redlineDoc ?? '',
        crmMatch?.account.displayName ?? '',
        crmMatch ? crmMatch.liveARRDollars.toFixed(2) : '',
        invMatch?.arStatus ?? '',
        invMatch ? invMatch.openBalanceCents : '',
      ]
        .map(escapeCSVCell)
        .join(','),
    )
  }
  return `${lines.join('\r\n')}\r\n`
}

export function downloadTextFile(content: string, filename: string, mimeType = 'text/plain;charset=utf-8'): void {
  const blob = new Blob([content], { type: mimeType })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}
