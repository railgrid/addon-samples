// All network calls go strictly through ctx.fetch.
// Every verb POST body MUST wrap arguments in JSON.stringify({ input }).
import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  agingEndpoint,
  customerAccounts,
  exportEndpoint,
  integrationsEndpoint,
  invoiceDetailEndpoint,
  invoices,
  overviewEndpoint,
  type AgingResponse,
  type CustomerAccount,
  type IntegrationsResponse,
  type Invoice,
  type InvoiceDetail,
  type InvoiceTotals,
  type LineItem,
  type OverviewResponse,
  type Payment,
  type PaymentMethod,
  type PublishStatementDocInput,
  type PublishStatementDocResult,
} from './addon'
import type { InvoicingContext } from './context'

export interface AddLineInput {
  description: string
  quantity: number
  unitPriceCents: number
  sortOrder?: number
}

export interface IssueInput {
  issuedAt?: string
  dueAt?: string
}

export interface RecordPaymentInput {
  amountCents: number
  method: PaymentMethod
  reference?: string
  note?: string
  paidAt?: string
}

export interface VoidInput {
  reason: string
}

export interface LineMutationResult {
  lineItem?: LineItem
  deletedId?: string
  lineItems: LineItem[]
  payments: Payment[]
  totals: InvoiceTotals
  invoice: Invoice
}

export interface InvoiceMutationResult {
  invoice: Invoice
  totals: InvoiceTotals
  payment?: Payment
  lineItems?: LineItem[]
  payments?: Payment[]
}

export interface InvoicingAPI {
  kube: KubeClient
  listInvoices(): Promise<Invoice[]>
  getInvoice(name: string): Promise<Invoice>
  createInvoice(inv: Invoice): Promise<Invoice>
  updateInvoice(inv: Invoice): Promise<Invoice>
  deleteInvoice(name: string, uid?: string): Promise<void>

  listCustomers(): Promise<CustomerAccount[]>
  getCustomer(name: string): Promise<CustomerAccount>
  createCustomer(acct: CustomerAccount): Promise<CustomerAccount>
  updateCustomer(acct: CustomerAccount): Promise<CustomerAccount>
  deleteCustomer(name: string, uid?: string): Promise<void>

  overview(): Promise<OverviewResponse>
  aging(): Promise<AgingResponse>
  integrations(): Promise<IntegrationsResponse>
  invoiceDetail(name: string): Promise<InvoiceDetail>
  exportCsv(invoiceName?: string): Promise<string>

  addLine(name: string, input: AddLineInput): Promise<LineMutationResult>
  deleteLine(name: string, id: string): Promise<LineMutationResult>
  issue(name: string, input?: IssueInput): Promise<InvoiceMutationResult>
  recordPayment(name: string, input: RecordPaymentInput): Promise<InvoiceMutationResult>
  voidInvoice(name: string, input: VoidInput): Promise<InvoiceMutationResult>
  publishStatementDoc(name: string, input?: PublishStatementDocInput): Promise<PublishStatementDocResult>

  watchInvoices(name?: string): WatchTarget
  watchCustomers(): WatchTarget
}

export function invoicingAPI(ctx: Pick<InvoicingContext, 'fetch' | 'cluster'>): InvoicingAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'invoicing-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, name?: string, query?: Record<string, string | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    if (query) {
      for (const [key, value] of Object.entries(query)) {
        if (value) params.set(key, value)
      }
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref, { name }) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(name: string, verb: string, input: unknown): Promise<T> => {
    const path = `${kubeResourcePath(ctx.cluster, invoices, { name })}/${verb}`
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(response)
  }

  return {
    kube,
    listInvoices: () => kube.listAll<Invoice>(invoices),
    getInvoice: name => kube.get<Invoice>(invoices, name),
    createInvoice: inv => kube.create<Invoice>(invoices, inv),
    updateInvoice: inv => kube.update<Invoice>(invoices, inv),
    async deleteInvoice(name, uid) {
      await kube.delete(invoices, name, uid ? { preconditions: { uid } } : {})
    },

    listCustomers: () => kube.listAll<CustomerAccount>(customerAccounts),
    getCustomer: name => kube.get<CustomerAccount>(customerAccounts, name),
    createCustomer: acct => kube.create<CustomerAccount>(customerAccounts, acct),
    updateCustomer: acct => kube.update<CustomerAccount>(customerAccounts, acct),
    async deleteCustomer(name, uid) {
      await kube.delete(customerAccounts, name, uid ? { preconditions: { uid } } : {})
    },

    overview: () => getEndpoint<OverviewResponse>(overviewEndpoint),
    aging: () => getEndpoint<AgingResponse>(agingEndpoint),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint),
    invoiceDetail: name => getEndpoint<InvoiceDetail>(invoiceDetailEndpoint, name),
    async exportCsv(invoiceName) {
      const ref = invoiceName ? invoiceDetailEndpoint : exportEndpoint
      const path = `${kubeResourcePath(ctx.cluster, ref, invoiceName ? { name: invoiceName } : {})}?format=csv`
      const response = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'text/csv' } })
      if (!response.ok) {
        const text = await response.text()
        throw new Error(text || `${response.status} ${response.statusText}`.trim())
      }
      return response.text()
    },

    addLine: (name, input) => postVerb<LineMutationResult>(name, 'add-line', input),
    deleteLine: (name, id) => postVerb<LineMutationResult>(name, 'delete-line', { id }),
    issue: (name, input = {}) => postVerb<InvoiceMutationResult>(name, 'issue', input),
    recordPayment: (name, input) => postVerb<InvoiceMutationResult>(name, 'record-payment', input),
    voidInvoice: (name, input) => postVerb<InvoiceMutationResult>(name, 'void', input),
    publishStatementDoc: (name, input = {}) => postVerb<PublishStatementDocResult>(name, 'publish-statement-doc', input),

    watchInvoices: name => ({
      cluster: ctx.cluster,
      ref: invoices,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
    watchCustomers: () => ({ cluster: ctx.cluster, ref: customerAccounts }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON error body: fall back to status text.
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

export function triggerCsvDownload(filename: string, csvText: string): void {
  const blob = new Blob([csvText], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
