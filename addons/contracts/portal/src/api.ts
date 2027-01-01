import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  agreements,
  auditEndpoint,
  contractTemplates,
  integrationsEndpoint,
  overviewEndpoint,
  renewalsEndpoint,
  type Agreement,
  type AuditResponse,
  type ChainVerificationResult,
  type ContractTemplate,
  type IntegrationsResponse,
  type OverviewResponse,
  type PublishRedlineDocInput,
  type PublishRedlineDocResult,
  type RenewalsResponse,
  type SignatureRecord,
} from './addon'
import type { ContractsContext } from './context'

export interface SendInput {
  note?: string
}

export interface SignInput {
  signerName?: string
  signerEmail: string
  signerRole?: string
  signatureText: string
  ipHint?: string
}

export interface VoidInput {
  reason: string
}

export interface RenewInput {
  termMonths: number
  renewalNoticeDays?: number
}

export interface ContractsAPI {
  kube: KubeClient
  listAgreements(): Promise<Agreement[]>
  getAgreement(name: string): Promise<Agreement>
  createAgreement(ag: Agreement): Promise<Agreement>
  updateAgreement(ag: Agreement): Promise<Agreement>
  deleteAgreement(name: string, uid?: string): Promise<void>
  listTemplates(): Promise<ContractTemplate[]>
  createTemplate(tpl: ContractTemplate): Promise<ContractTemplate>
  updateTemplate(tpl: ContractTemplate): Promise<ContractTemplate>
  deleteTemplate(name: string, uid?: string): Promise<void>
  overview(): Promise<OverviewResponse>
  audit(agreementName?: string, query?: string): Promise<AuditResponse>
  renewals(withinDays?: number): Promise<RenewalsResponse>
  integrations(): Promise<IntegrationsResponse>
  send(name: string, input?: SendInput): Promise<{ name: string; state: string; documentSHA256: string }>
  sign(name: string, input: SignInput): Promise<{ signature: SignatureRecord; state: string; signedCount: number; signerCount: number; chain: ChainVerificationResult }>
  voidAgreement(name: string, input: VoidInput): Promise<{ name: string; state: string; reason: string }>
  renew(name: string, input: RenewInput): Promise<{ name: string; state: string; expiresAt: string; renewalNoticeDays: number; daysUntilExpiry: number; renewalRisk: string }>
  verifyChain(name: string): Promise<ChainVerificationResult>
  publishRedlineDoc(name: string, input?: PublishRedlineDocInput): Promise<PublishRedlineDocResult>
  watchAgreements(name?: string): WatchTarget
  watchTemplates(): WatchTarget
}

export function contractsAPI(ctx: Pick<ContractsContext, 'fetch' | 'cluster'>): ContractsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'contracts-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v) params.set(k, v)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return parseResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(name: string, verb: string, input: object = {}): Promise<T> => {
    const path = `${kubeResourcePath(ctx.cluster, agreements, { name })}/${verb}`
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ input }),
    })
    return parseResult<T>(response)
  }

  return {
    kube,
    listAgreements: () => kube.listAll<Agreement>(agreements),
    getAgreement: name => kube.get<Agreement>(agreements, name),
    createAgreement: ag => kube.create<Agreement>(agreements, ag),
    updateAgreement: ag => kube.update<Agreement>(agreements, ag),
    async deleteAgreement(name, uid) {
      await kube.delete(agreements, name, uid ? { preconditions: { uid } } : {})
    },
    listTemplates: () => kube.listAll<ContractTemplate>(contractTemplates),
    createTemplate: tpl => kube.create<ContractTemplate>(contractTemplates, tpl),
    updateTemplate: tpl => kube.update<ContractTemplate>(contractTemplates, tpl),
    async deleteTemplate(name, uid) {
      await kube.delete(contractTemplates, name, uid ? { preconditions: { uid } } : {})
    },
    overview: () => getEndpoint<OverviewResponse>(overviewEndpoint),
    audit: (agreementName, query) => getEndpoint<AuditResponse>(auditEndpoint, { agreement: agreementName, q: query }),
    renewals: withinDays =>
      getEndpoint<RenewalsResponse>(renewalsEndpoint, { withinDays: withinDays ? String(withinDays) : undefined }),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint),
    send: (name, input = {}) => postVerb(name, 'send', input),
    sign: (name, input) => postVerb(name, 'sign', input),
    voidAgreement: (name, input) => postVerb(name, 'void', input),
    renew: (name, input) => postVerb(name, 'renew', input),
    verifyChain: name => postVerb(name, 'verify-chain', {}),
    publishRedlineDoc: (name, input = {}) => postVerb(name, 'publish-redline-doc', input),
    watchAgreements: name => ({ cluster: ctx.cluster, ref: agreements, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    watchTemplates: () => ({ cluster: ctx.cluster, ref: contractTemplates }),
  }
}

export async function parseResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response: fall back to status line.
  }
  if (!response.ok || body.error) {
    const message = body.error?.message || body.message || `${response.status} ${response.statusText}`.trim()
    throw new Error(message)
  }
  return body.result as T
}

export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  return String(error)
}
