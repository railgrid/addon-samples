import type { IntegrationResource, IntegrationsResponse, Vote } from '../addon'
import type { FeedbackContext } from '../context'

export interface CRMAccount {
  name: string
  displayName: string
  domain?: string
  tier: string
  arrCents: number
  healthScore?: number
  owner?: string
}

export interface CRMContact {
  name: string
  accountRef: string
  fullName: string
  email?: string
  role?: string
}

export interface ExperimentSummary {
  name: string
  displayName: string
  state: string
  featureFlagKey?: string
  tags: string[]
  bestLiftPct?: string
  pValue?: string
  significant: boolean
  hypothesis?: string
}

export interface CompanionIntegrations {
  crm: {
    available: boolean
    accounts: CRMAccount[]
    contacts: CRMContact[]
    reason?: string
  }
  experiments: {
    available: boolean
    items: ExperimentSummary[]
    reason?: string
  }
}

export interface MatchedCRMAccount {
  account: CRMAccount
  matchedBy: 'contact-email' | 'domain' | 'account-name'
}

export function emptyCompanions(): CompanionIntegrations {
  return {
    crm: { available: false, accounts: [], contacts: [], reason: 'not checked' },
    experiments: { available: false, items: [], reason: 'not checked' },
  }
}

async function fetchOptionalList(
  ctx: Pick<FeedbackContext, 'fetch' | 'cluster'>,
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
  ctx: Pick<FeedbackContext, 'fetch' | 'cluster'>,
): Promise<CompanionIntegrations> {
  const [acctRes, contactRes, expRes] = await Promise.all([
    fetchOptionalList(ctx, '/apis/crm.samples.railgrid.ai/v1alpha1/accounts'),
    fetchOptionalList(ctx, '/apis/crm.samples.railgrid.ai/v1alpha1/contacts'),
    fetchOptionalList(ctx, '/apis/experiments.samples.railgrid.ai/v1alpha1/experiments'),
  ])

  const accounts: CRMAccount[] = acctRes.ok
    ? acctRes.items.map(raw => ({
        name: String(raw?.metadata?.name || ''),
        displayName: String(raw?.spec?.displayName || raw?.metadata?.name || ''),
        domain: raw?.spec?.domain ? String(raw.spec.domain).toLowerCase().trim() : undefined,
        tier: String(raw?.spec?.tier || 'mid-market').toLowerCase(),
        arrCents: Number(raw?.spec?.arrCents || 0),
        healthScore: raw?.spec?.healthScore !== undefined ? Number(raw.spec.healthScore) : undefined,
        owner: raw?.spec?.owner ? String(raw.spec.owner) : undefined,
      })).filter(a => !!a.name)
    : []

  const contacts: CRMContact[] = contactRes.ok
    ? contactRes.items.map(raw => ({
        name: String(raw?.metadata?.name || ''),
        accountRef: String(raw?.spec?.accountRef || ''),
        fullName: String(raw?.spec?.fullName || ''),
        email: raw?.spec?.email ? String(raw.spec.email).toLowerCase().trim() : undefined,
        role: raw?.spec?.role ? String(raw.spec.role) : undefined,
      })).filter(c => !!c.accountRef)
    : []

  const experiments: ExperimentSummary[] = expRes.ok
    ? expRes.items.map(raw => ({
        name: String(raw?.metadata?.name || ''),
        displayName: String(raw?.spec?.displayName || raw?.metadata?.name || ''),
        state: String(raw?.spec?.state || 'draft').toLowerCase(),
        featureFlagKey: raw?.spec?.featureFlagKey ? String(raw.spec.featureFlagKey) : undefined,
        tags: Array.isArray(raw?.spec?.tags) ? raw.spec.tags.map((t: unknown) => String(t).toLowerCase()) : [],
        bestLiftPct: raw?.status?.bestLiftPct ? String(raw.status.bestLiftPct) : undefined,
        pValue: raw?.status?.pValue ? String(raw.status.pValue) : undefined,
        significant: raw?.status?.significant === true,
        hypothesis: raw?.spec?.hypothesis ? String(raw.spec.hypothesis) : undefined,
      })).filter(e => !!e.name)
    : []

  return {
    crm: {
      available: acctRes.ok,
      accounts,
      contacts,
      reason: acctRes.ok ? undefined : acctRes.reason,
    },
    experiments: {
      available: expRes.ok,
      items: experiments,
      reason: expRes.ok ? undefined : expRes.reason,
    },
  }
}

export function extractEmailDomain(email?: string): string {
  if (!email) return ''
  const at = email.lastIndexOf('@')
  if (at < 0 || at === email.length - 1) return ''
  return email.slice(at + 1).trim().toLowerCase()
}

function normalizeCompany(name?: string): string {
  return (name || '')
    .toLowerCase()
    .replace(/\b(inc|corp|corporation|llc|ltd|co|systems|labs|hq)\b/g, '')
    .replace(/[^a-z0-9]/g, '')
}

export function matchVoterToCRM(
  voter: Pick<Vote, 'voterEmail' | 'voterId' | 'accountName'>,
  accounts: CRMAccount[],
  contacts: CRMContact[] = [],
): MatchedCRMAccount | null {
  if (!accounts.length) return null
  const byName = new Map(accounts.map(a => [a.name, a]))
  const email = (voter.voterEmail || (voter.voterId.includes('@') ? voter.voterId : '')).trim().toLowerCase()

  if (email) {
    const contact = contacts.find(c => c.email === email)
    if (contact) {
      const acct = byName.get(contact.accountRef)
      if (acct) return { account: acct, matchedBy: 'contact-email' }
    }
    const domain = extractEmailDomain(email)
    if (domain) {
      const acct = accounts.find(a => a.domain && (a.domain === domain || domain.endsWith(`.${a.domain}`)))
      if (acct) return { account: acct, matchedBy: 'domain' }
    }
  }

  const normVoterAcct = normalizeCompany(voter.accountName)
  if (normVoterAcct) {
    const acct = accounts.find(a => {
      const norm = normalizeCompany(a.displayName)
      return norm && (norm === normVoterAcct || norm.includes(normVoterAcct) || normVoterAcct.includes(norm))
    })
    if (acct) return { account: acct, matchedBy: 'account-name' }
  }

  return null
}

export function computePriorityScore(votes: number, impactARRCents: number): number {
  const v = Math.max(0, votes)
  const arr = Math.max(0, impactARRCents)
  return Math.round((v * 10 + Math.sqrt(arr / 100000) * 5) * 10) / 10
}

export function formatPriority(votes: number, impactARRCents: number): string {
  return computePriorityScore(votes, impactARRCents).toFixed(1)
}

export function computeEnrichedVoteARR(
  votes: Vote[],
  accounts: CRMAccount[],
  contacts: CRMContact[],
): {
  totalArrCents: number
  crmEnriched: boolean
  enterpriseAccounts: CRMAccount[]
  matchesByVoter: Record<string, MatchedCRMAccount>
} {
  let totalArrCents = 0
  let crmEnriched = false
  const entSeen = new Map<string, CRMAccount>()
  const matchesByVoter: Record<string, MatchedCRMAccount> = {}

  for (const v of votes) {
    const match = matchVoterToCRM(v, accounts, contacts)
    if (match) {
      matchesByVoter[v.voterId] = match
      crmEnriched = true
      const effectiveArr = Math.max(v.arrCents || 0, match.account.arrCents || 0)
      totalArrCents += effectiveArr
      if (match.account.tier === 'enterprise') {
        entSeen.set(match.account.name, match.account)
      }
    } else {
      totalArrCents += v.arrCents || 0
    }
  }

  return {
    totalArrCents,
    crmEnriched,
    enterpriseAccounts: [...entSeen.values()],
    matchesByVoter,
  }
}

function slugTokens(name: string, tags: string[] = []): string[] {
  const raw = [name, ...tags]
    .join(' ')
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter(t => t.length >= 3 && !['the', 'and', 'for', 'with', 'api', 'new', 'req'].includes(t))
  return [...new Set(raw)]
}

export function matchExperimentsToRequest(
  request: { name: string; tags?: string[] },
  experiments: ExperimentSummary[],
): ExperimentSummary[] {
  if (!experiments.length) return []
  const slug = request.name.toLowerCase()
  const tokens = slugTokens(request.name, request.tags)
  return experiments.filter(exp => {
    const haystack = [exp.name, exp.displayName, exp.featureFlagKey || '', exp.tags.join(' '), exp.hypothesis || '']
      .join(' ')
      .toLowerCase()
    if (haystack.includes(slug)) return true
    if (tokens.some(tok => exp.name.toLowerCase().includes(tok) || exp.tags.includes(tok))) return true
    return false
  })
}

export function matchCodePRsToRequest(
  request: { name: string; tags?: string[] },
  integrations: IntegrationsResponse | null,
): IntegrationResource[] {
  const prs = integrations?.integrations?.code?.secondary ?? []
  if (!prs.length) return []
  const slug = request.name.toLowerCase()
  const tokens = slugTokens(request.name, request.tags)
  return prs.filter(pr => {
    const hay = [pr.name, pr.displayName || '', pr.subtitle || '', pr.meta?.branch || ''].join(' ').toLowerCase()
    return hay.includes(slug) || tokens.some(tok => tok.length >= 4 && hay.includes(tok))
  })
}

export function matchPlannerIssuesToRequest(
  request: { name: string; tags?: string[] },
  integrations: IntegrationsResponse | null,
): IntegrationResource[] {
  const issues = integrations?.integrations?.planner?.secondary ?? []
  if (!issues.length) return []
  const slug = request.name.toLowerCase()
  const tokens = slugTokens(request.name, request.tags)
  return issues.filter(iss => {
    const hay = [iss.name, iss.displayName || '', iss.subtitle || '', iss.meta?.labels || ''].join(' ').toLowerCase()
    return hay.includes(slug) || tokens.some(tok => tok.length >= 4 && hay.includes(tok))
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
 * Uses the virtual `documentlibraries/default/create-document` verb directly.
 */
export async function publishWorksuiteDocDirect(
  ctx: Pick<FeedbackContext, 'fetch' | 'cluster'>,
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
      // non-JSON body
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

export function publishFeedbackViewState(
  ctx: FeedbackContext,
  mode: string,
  extra?: Record<string, string>,
): void {
  if (typeof ctx.publishViewState !== 'function') return
  const payload: Record<string, unknown> = {
    mode,
    ...(extra ?? {}),
  }
  if (ctx.viewStateSkillTags === true) {
    payload.skillTags = ['feedback', 'product']
  }
  ctx.publishViewState(payload as any)
}
