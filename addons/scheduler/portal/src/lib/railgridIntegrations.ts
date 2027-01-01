import { createKubeClient, kubeResourcePath, type KubeObject, type KubeResourceRef } from '@portal/portalkit/kube'
import type { SchedulerContext } from '../context'

export const CRM_GROUP = 'crm.samples.railgrid.ai'
export const CRM_VERSION = 'v1alpha1'

export const crmAccountsRef: KubeResourceRef = { group: CRM_GROUP, version: CRM_VERSION, resource: 'accounts' }
export const crmContactsRef: KubeResourceRef = { group: CRM_GROUP, version: CRM_VERSION, resource: 'contacts' }

const FREE_EMAIL_DOMAINS = new Set([
  'gmail.com',
  'googlemail.com',
  'outlook.com',
  'hotmail.com',
  'yahoo.com',
  'icloud.com',
  'proton.me',
  'protonmail.com',
  'example.com',
  'example.org',
])

export interface CrmAccount extends KubeObject {
  spec?: {
    displayName?: string
    domain?: string
    industry?: string
    tier?: string
    arrCents?: number
    owner?: string
    healthScore?: number
    tags?: string[]
  }
  status?: {
    dealCount?: number
    openPipelineCents?: number
    wonRevenueCents?: number
    contactCount?: number
    activityCount?: number
  }
}

export interface CrmContact extends KubeObject {
  spec?: {
    displayName?: string
    firstName?: string
    lastName?: string
    email?: string
    title?: string
    role?: string
    accountRef?: string
  }
}

export interface CrmGuestMatch {
  accountName: string
  accountDisplayName: string
  tier?: string
  industry?: string
  arrCents?: number
  openPipelineCents?: number
  dealCount?: number
  healthScore?: number
  contactName?: string
  contactTitle?: string
  contactRole?: string
  matchedBy: 'email' | 'domain'
}

export interface CrmDirectory {
  available: boolean
  reason?: string
  accounts: CrmAccount[]
  contacts: CrmContact[]
  byEmail: Map<string, CrmGuestMatch>
  byDomain: Map<string, CrmGuestMatch>
}

export interface LogMeetingToCrmInput {
  accountName: string
  subject: string
  body: string
  occurredAt?: string
}

const unavailableCache = new Map<string, number>()
const CACHE_TTL_MS = 60_000

function isUnavailableError(err: unknown): boolean {
  const msg = (err instanceof Error ? err.message : String(err)).toLowerCase()
  return (
    msg.includes('404') ||
    msg.includes('403') ||
    msg.includes('not found') ||
    msg.includes('forbidden') ||
    msg.includes('no matches')
  )
}

function emptyDirectory(reason?: string): CrmDirectory {
  return {
    available: false,
    reason,
    accounts: [],
    contacts: [],
    byEmail: new Map(),
    byDomain: new Map(),
  }
}

export function normalizeDomain(raw: string | undefined): string {
  if (!raw) return ''
  return raw
    .trim()
    .toLowerCase()
    .replace(/^https?:\/\//, '')
    .replace(/^www\./, '')
    .split('/')[0]
}

export function emailDomain(email: string | undefined): string {
  if (!email) return ''
  const idx = email.lastIndexOf('@')
  if (idx < 0 || idx === email.length - 1) return ''
  const d = email.slice(idx + 1).trim().toLowerCase()
  return FREE_EMAIL_DOMAINS.has(d) ? '' : d
}

export function formatArrCompact(arrCents: number | undefined): string {
  if (!arrCents || arrCents <= 0) return ''
  const dollars = arrCents / 100
  if (dollars >= 1_000_000) return `$${(dollars / 1_000_000).toFixed(1)}M ARR`
  if (dollars >= 1_000) return `$${Math.round(dollars / 1_000)}k ARR`
  return `$${Math.round(dollars)} ARR`
}

export function formatCrmContextSummary(match: CrmGuestMatch): string {
  const parts = [`**Account:** ${match.accountDisplayName} (\`${match.accountName}\`)`]
  if (match.tier) parts.push(`**Tier:** ${match.tier}`)
  const arr = formatArrCompact(match.arrCents)
  if (arr) parts.push(`**ARR:** ${arr}`)
  if (match.openPipelineCents && match.openPipelineCents > 0) {
    parts.push(`**Open Pipeline:** ${formatArrCompact(match.openPipelineCents).replace(' ARR', '')}`)
  }
  if (match.dealCount !== undefined) parts.push(`**Deals:** ${match.dealCount}`)
  if (match.healthScore !== undefined) parts.push(`**Health Score:** ${match.healthScore}/100`)
  if (match.contactName) {
    const role = match.contactRole ? ` (${match.contactRole})` : ''
    parts.push(`**Contact:** ${match.contactName}${role}`)
  }
  return parts.join('\n- ')
}

export async function probeCrmDirectory(
  ctx: Pick<SchedulerContext, 'fetch' | 'cluster'>,
  options: { force?: boolean } = {},
): Promise<CrmDirectory> {
  const key = ctx.cluster
  const cachedAt = unavailableCache.get(key)
  if (!options.force && cachedAt && Date.now() - cachedAt < CACHE_TTL_MS) {
    return emptyDirectory('addon-crm not bound in this workspace')
  }

  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'scheduler-portal' })
  try {
    const [accounts, contacts] = await Promise.all([
      kube.listAll<CrmAccount>(crmAccountsRef),
      kube.listAll<CrmContact>(crmContactsRef).catch(() => [] as CrmContact[]),
    ])
    unavailableCache.delete(key)

    const accountMap = new Map<string, CrmAccount>()
    const byDomain = new Map<string, CrmGuestMatch>()
    for (const acc of accounts) {
      const name = acc.metadata.name
      accountMap.set(name, acc)
      const domain = normalizeDomain(acc.spec?.domain)
      if (domain && !FREE_EMAIL_DOMAINS.has(domain)) {
        byDomain.set(domain, {
          accountName: name,
          accountDisplayName: acc.spec?.displayName || name,
          tier: acc.spec?.tier,
          industry: acc.spec?.industry,
          arrCents: acc.spec?.arrCents,
          openPipelineCents: acc.status?.openPipelineCents,
          dealCount: acc.status?.dealCount,
          healthScore: acc.spec?.healthScore,
          matchedBy: 'domain',
        })
      }
    }

    const byEmail = new Map<string, CrmGuestMatch>()
    for (const c of contacts) {
      const email = c.spec?.email?.trim().toLowerCase()
      if (!email) continue
      const accName = c.spec?.accountRef || ''
      const acc = accountMap.get(accName)
      if (!acc) continue
      byEmail.set(email, {
        accountName: acc.metadata.name,
        accountDisplayName: acc.spec?.displayName || acc.metadata.name,
        tier: acc.spec?.tier,
        industry: acc.spec?.industry,
        arrCents: acc.spec?.arrCents,
        openPipelineCents: acc.status?.openPipelineCents,
        dealCount: acc.status?.dealCount,
        healthScore: acc.spec?.healthScore,
        contactName: c.spec?.displayName || [c.spec?.firstName, c.spec?.lastName].filter(Boolean).join(' ') || email,
        contactTitle: c.spec?.title,
        contactRole: c.spec?.role,
        matchedBy: 'email',
      })
    }

    return {
      available: true,
      accounts,
      contacts,
      byEmail,
      byDomain,
    }
  } catch (err) {
    if (isUnavailableError(err)) {
      unavailableCache.set(key, Date.now())
      return emptyDirectory('addon-crm not bound in this workspace')
    }
    return emptyDirectory(err instanceof Error ? err.message : String(err))
  }
}

export function matchCrmGuest(dir: CrmDirectory | null | undefined, email: string | undefined): CrmGuestMatch | null {
  if (!dir?.available || !email) return null
  const norm = email.trim().toLowerCase()
  const exact = dir.byEmail.get(norm)
  if (exact) return exact
  const dom = emailDomain(norm)
  if (dom) return dir.byDomain.get(dom) ?? null
  return null
}

export async function logMeetingToCrm(
  ctx: Pick<SchedulerContext, 'fetch' | 'cluster'>,
  input: LogMeetingToCrmInput,
): Promise<{ activity?: unknown }> {
  const path = kubeResourcePath(ctx.cluster, crmAccountsRef, {
    name: input.accountName,
    subresource: 'log-activity',
  })
  const res = await ctx.fetch(path, {
    method: 'POST',
    headers: {
      Accept: 'application/json',
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({
      input: {
        activityType: 'meeting',
        subject: input.subject,
        body: input.body,
        occurredAt: input.occurredAt || new Date().toISOString(),
      },
    }),
  })
  const text = await res.text()
  let parsed: { result?: { activity?: unknown }; error?: { message?: string }; message?: string } = {}
  try {
    parsed = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response fallback.
  }
  if (!res.ok || parsed.error) {
    throw new Error(parsed.error?.message || parsed.message || `CRM request failed (${res.status})`)
  }
  return parsed.result ?? {}
}

export function clearCrmProbeCache(): void {
  unavailableCache.clear()
}

export interface SessionWorksuiteDocInput {
  library?: string
  name?: string
  title: string
  markdown: string
}

export interface SessionWorksuiteDocResult {
  ok: boolean
  library: string
  documentName?: string
  title: string
  status: number
  error?: string
}

function safeDocSlug(title: string): string {
  const slug = title
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 40)
  const suffix = Math.random().toString(16).slice(2, 8)
  return `notes-${slug || 'meeting'}-${suffix}`
}

/**
 * Fallback helper calling Worksuite's virtual `documentlibraries/<lib>/create-document`
 * endpoint directly with the signed-in user's session via `ctx.fetch`.
 */
export async function publishWorksuiteDocWithSession(
  ctx: Pick<SchedulerContext, 'fetch' | 'cluster'>,
  input: SessionWorksuiteDocInput,
): Promise<SessionWorksuiteDocResult> {
  const library = (input.library || 'default').trim() || 'default'
  const docName = (input.name || safeDocSlug(input.title)).trim()
  const ref: KubeResourceRef = {
    group: 'worksuite.railgrid.ai',
    version: 'v1alpha1',
    resource: 'documentlibraries',
  }
  const path = kubeResourcePath(ctx.cluster, ref, {
    name: library,
    subresource: 'create-document',
  })
  try {
    const res = await ctx.fetch(path, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        input: {
          name: docName,
          title: input.title,
          markdown: input.markdown,
        },
      }),
    })
    const text = await res.text()
    let parsed: {
      result?: { document?: { name?: string } }
      error?: { message?: string; code?: string }
      message?: string
    } = {}
    try {
      parsed = text ? JSON.parse(text) : {}
    } catch {
      // Non-JSON response fallback.
    }
    if (!res.ok || parsed.error) {
      const msg =
        parsed.error?.message ||
        parsed.message ||
        (res.status === 403 || res.status === 404
          ? `Worksuite returned HTTP ${res.status} for your session. Copy the Markdown below instead.`
          : `Worksuite request failed (HTTP ${res.status}).`)
      return {
        ok: false,
        library,
        title: input.title,
        status: res.status,
        error: msg,
      }
    }
    return {
      ok: true,
      library,
      documentName: parsed.result?.document?.name || docName,
      title: input.title,
      status: res.status,
    }
  } catch (err) {
    return {
      ok: false,
      library,
      title: input.title,
      status: 0,
      error: err instanceof Error ? err.message : String(err),
    }
  }
}
