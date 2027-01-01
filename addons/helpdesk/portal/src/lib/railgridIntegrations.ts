import type { CodePRSummary, InboxItem, IntegrationsResponse } from '../addon'
import { extractEmailDomain } from '../addon'
import type { HelpdeskContext } from '../context'

const CRM_GROUP = 'crm.samples.railgrid.ai'
const CRM_VERSION = 'v1alpha1'

export interface CRMContactRecord {
  name: string
  fullName: string
  email: string
  title?: string
  accountRef?: string
}

export interface CRMAccountRecord {
  name: string
  displayName: string
  domain?: string
  tier?: string
  arr?: number
  owner?: string
  health?: string
}

export interface CRMDealRecord {
  name: string
  title: string
  accountRef?: string
  stage?: string
  amount?: number
  owner?: string
}

export interface CRMDirectory {
  available: boolean
  reason?: string
  contacts: CRMContactRecord[]
  accounts: CRMAccountRecord[]
  deals: CRMDealRecord[]
}

export interface CRMCustomerMatch {
  available: boolean
  matched: boolean
  contact?: CRMContactRecord
  account?: CRMAccountRecord
  openDeals: CRMDealRecord[]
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
  if (typeof v === 'number' && Number.isFinite(v)) return v
  if (typeof v === 'string') {
    const parsed = Number(v.replace(/[$,\s]/g, ''))
    if (Number.isFinite(parsed)) return parsed
  }
  return undefined
}

function normalizeDomain(raw: string | undefined): string {
  if (!raw) return ''
  return raw
    .trim()
    .toLowerCase()
    .replace(/^https?:\/\//, '')
    .replace(/^www\./, '')
    .split('/')[0]
}

async function listCRMResource(
  ctx: Pick<HelpdeskContext, 'fetch' | 'cluster'>,
  resource: string,
): Promise<{ ok: boolean; status: number; items: NonNullable<RawKubeList['items']> }> {
  const path = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/${CRM_GROUP}/${CRM_VERSION}/${resource}`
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

const crmCache = new Map<string, { at: number; data: CRMDirectory }>()
const CACHE_TTL_MS = 30_000

export function resetCRMCache(): void {
  crmCache.clear()
}

export async function probeCRMDirectory(
  ctx: Pick<HelpdeskContext, 'fetch' | 'cluster'>,
  options?: { force?: boolean },
): Promise<CRMDirectory> {
  if (!ctx.cluster) {
    return { available: false, reason: 'No workspace selected', contacts: [], accounts: [], deals: [] }
  }
  const cached = crmCache.get(ctx.cluster)
  if (!options?.force && cached && Date.now() - cached.at < CACHE_TTL_MS) {
    return cached.data
  }

  const [contactsRes, accountsRes, dealsRes] = await Promise.all([
    listCRMResource(ctx, 'contacts'),
    listCRMResource(ctx, 'accounts'),
    listCRMResource(ctx, 'deals'),
  ])

  if (!contactsRes.ok && !accountsRes.ok) {
    const result: CRMDirectory = {
      available: false,
      reason: contactsRes.status === 403 ? 'CRM access forbidden' : 'CRM add-on not bound in workspace',
      contacts: [],
      accounts: [],
      deals: [],
    }
    crmCache.set(ctx.cluster, { at: Date.now(), data: result })
    return result
  }

  const contacts: CRMContactRecord[] = contactsRes.items
    .map(item => {
      const name = item.metadata?.name ?? ''
      const spec = item.spec ?? {}
      const email = asString(spec.email) ?? ''
      const fullName =
        asString(spec.displayName) ??
        asString(spec.fullName) ??
        asString(spec.name) ??
        [asString(spec.firstName), asString(spec.lastName)].filter(Boolean).join(' ') ??
        email
      return {
        name,
        fullName: fullName || email || name,
        email,
        title: asString(spec.title) ?? asString(spec.role),
        accountRef: asString(spec.accountRef) ?? asString(spec.companyRef) ?? asString(spec.account),
      }
    })
    .filter(c => c.name)

  const accounts: CRMAccountRecord[] = accountsRes.items
    .map(item => {
      const name = item.metadata?.name ?? ''
      const spec = item.spec ?? {}
      const status = item.status ?? {}
      const rawDomain = asString(spec.domain) ?? asString(spec.website)
      const arrCents = asNumber(spec.arrCents)
      const pipelineCents = asNumber(status.openPipelineCents)
      const healthScore = asNumber(spec.healthScore)
      return {
        name,
        displayName: asString(spec.displayName) ?? asString(spec.name) ?? asString(spec.companyName) ?? name,
        domain: rawDomain ? normalizeDomain(rawDomain) : undefined,
        tier: asString(spec.tier) ?? asString(spec.plan) ?? asString(spec.segment),
        arr:
          arrCents !== undefined
            ? arrCents / 100
            : pipelineCents !== undefined
              ? pipelineCents / 100
              : (asNumber(spec.arr) ?? asNumber(spec.annualValue) ?? asNumber(status.arr) ?? asNumber(status.openPipelineValue)),
        owner: asString(spec.owner) ?? asString(spec.ownerEmail) ?? asString(spec.accountOwner),
        health:
          asString(spec.health) ??
          asString(status.health) ??
          (healthScore !== undefined ? `${Math.round(healthScore)}/100` : undefined),
      }
    })
    .filter(a => a.name)

  const deals: CRMDealRecord[] = dealsRes.items
    .map(item => {
      const name = item.metadata?.name ?? ''
      const spec = item.spec ?? {}
      const amountCents = asNumber(spec.amountCents)
      return {
        name,
        title: asString(spec.displayName) ?? asString(spec.title) ?? asString(spec.name) ?? name,
        accountRef: asString(spec.accountRef) ?? asString(spec.companyRef) ?? asString(spec.account),
        stage: asString(spec.stage) ?? asString(spec.status),
        amount: amountCents !== undefined ? amountCents / 100 : (asNumber(spec.amount) ?? asNumber(spec.value)),
        owner: asString(spec.owner) ?? asString(spec.ownerEmail),
      }
    })
    .filter(d => d.name)

  const result: CRMDirectory = { available: true, contacts, accounts, deals }
  crmCache.set(ctx.cluster, { at: Date.now(), data: result })
  return result
}

const CLOSED_DEAL_STAGES = new Set(['closed-won', 'closed-lost', 'won', 'lost', 'closed'])

export function matchCRMCustomer(crm: CRMDirectory, email: string | undefined): CRMCustomerMatch {
  if (!crm.available) return { available: false, matched: false, openDeals: [] }
  const normalizedEmail = (email ?? '').trim().toLowerCase()
  const domain = extractEmailDomain(normalizedEmail)
  if (!normalizedEmail) return { available: true, matched: false, openDeals: [] }

  const contact = crm.contacts.find(c => c.email.trim().toLowerCase() === normalizedEmail)
  let account: CRMAccountRecord | undefined
  if (contact?.accountRef) {
    account = crm.accounts.find(a => a.name === contact.accountRef || a.displayName.toLowerCase() === contact.accountRef?.toLowerCase())
  }
  if (!account && domain) {
    account = crm.accounts.find(a => a.domain && (a.domain === domain || domain.endsWith(`.${a.domain}`)))
  }
  if (!account && domain) {
    const slug = domain.split('.')[0]
    account = crm.accounts.find(a => a.name.toLowerCase() === slug || a.displayName.toLowerCase().includes(slug))
  }

  const openDeals = account
    ? crm.deals.filter(d => {
        const refMatch = d.accountRef === account!.name || d.accountRef?.toLowerCase() === account!.displayName.toLowerCase()
        const isOpen = !d.stage || !CLOSED_DEAL_STAGES.has(d.stage.toLowerCase())
        return refMatch && isOpen
      })
    : []

  return {
    available: true,
    matched: Boolean(contact || account),
    contact,
    account,
    openDeals,
  }
}

export function matchCodePRs(
  integrations: IntegrationsResponse | null,
  ticket: Pick<InboxItem, 'name' | 'subject' | 'tags' | 'factoryPipeline' | 'plannerIssue'> | null,
): CodePRSummary[] {
  if (!integrations?.code?.available || !ticket) return []
  const prs = integrations.code.pullRequests ?? []
  if (!prs.length) return []

  const keywords = new Set<string>()
  keywords.add(ticket.name.toLowerCase())
  if (ticket.plannerIssue) keywords.add(ticket.plannerIssue.toLowerCase())
  for (const tag of ticket.tags ?? []) {
    if (tag.length >= 3) keywords.add(tag.toLowerCase())
  }

  const linkedRepo = ticket.factoryPipeline
    ? integrations.factory?.pipelines?.find(p => p.name === ticket.factoryPipeline)?.repositoryRef
    : undefined

  const scored = prs.map(pr => {
    let score = 0
    const haystack = `${pr.name} ${pr.title ?? ''} ${pr.branch ?? ''}`.toLowerCase()
    if (linkedRepo && pr.repositoryRef === linkedRepo) score += 2
    for (const kw of keywords) {
      if (kw && haystack.includes(kw)) score += 3
    }
    return { pr, score }
  })

  const matched = scored.filter(s => s.score > 0).sort((a, b) => b.score - a.score).slice(0, 4).map(s => s.pr)
  return matched
}
