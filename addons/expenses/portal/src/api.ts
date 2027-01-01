import { createKubeClient, kubeResourcePath, kubeVerbPath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  expensePolicies,
  expenseReports,
  exportEndpoint,
  integrationsEndpoint,
  itemsEndpoint,
  newExpensePolicy,
  newExpenseReport,
  overviewEndpoint,
  summaryEndpoint,
  type AuditPacketInput,
  type AuditPacketResult,
  type ExpenseItem,
  type ExpensePolicy,
  type ExpenseReport,
  type IntegrationsResponse,
  type Overview,
  type ReportTotals,
  type SpendSummary,
} from './addon'
import type { ExpensesContext } from './context'

export interface AddItemPayload {
  merchant: string
  category: string
  amountCents: number
  currency?: string
  incurredOn?: string
  receiptRef?: string
  memo?: string
  reimbursable?: boolean
}

export interface ItemsQuery {
  reportUID?: string
  category?: string
  violationsOnly?: boolean
  limit?: number
}

export interface ExpensesAPI {
  kube: KubeClient
  listReports(): Promise<ExpenseReport[]>
  getReport(name: string): Promise<ExpenseReport>
  createReport(report: ExpenseReport): Promise<ExpenseReport>
  deleteReport(name: string, uid?: string): Promise<void>
  listPolicies(): Promise<ExpensePolicy[]>
  getPolicy(name: string): Promise<ExpensePolicy>
  createPolicy(policy: ExpensePolicy): Promise<ExpensePolicy>
  updatePolicy(name: string, spec: NonNullable<ExpensePolicy['spec']>): Promise<ExpensePolicy>
  deletePolicy(name: string, uid?: string): Promise<void>
  overview(): Promise<Overview>
  items(query?: ItemsQuery): Promise<{ items: ExpenseItem[] }>
  summary(reportUID?: string): Promise<SpendSummary>
  exportCSV(reportUID?: string): Promise<string>
  integrations(): Promise<IntegrationsResponse>
  // Verbs (ALL POST-only, ALL wrapped in {"input": ...})
  addItem(reportName: string, input: AddItemPayload): Promise<{ item: ExpenseItem; totals: ReportTotals }>
  deleteItem(reportName: string, itemId: string): Promise<{ deleted: ExpenseItem; totals: ReportTotals }>
  submitReport(reportName: string, note?: string): Promise<{ report: ExpenseReport; autoApproved: boolean }>
  approveReport(reportName: string, note?: string): Promise<{ report: ExpenseReport }>
  rejectReport(reportName: string, reason: string): Promise<{ report: ExpenseReport }>
  reimburseReport(reportName: string, note?: string): Promise<{ report: ExpenseReport }>
  publishAuditPacket(reportName: string, input?: AuditPacketInput): Promise<AuditPacketResult>
  seedDemo(): Promise<{ policiesCreated: number; reportsCreated: number }>
  watchReports(name?: string): WatchTarget
  watchPolicies(): WatchTarget
}

export function expensesAPI(ctx: Pick<ExpensesContext, 'fetch' | 'cluster'>): ExpensesAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'expenses-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v) params.set(k, v)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return envelopeResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const callVerb = async <T>(reportName: string, verb: string, input: Record<string, unknown>): Promise<T> => {
    const path = kubeVerbPath(ctx.cluster, expenseReports, reportName, verb)
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/json',
      },
      body: JSON.stringify({ input }),
    })
    return envelopeResult<T>(response)
  }

  const api: ExpensesAPI = {
    kube,
    listReports: () => kube.listAll<ExpenseReport>(expenseReports),
    getReport: name => kube.get<ExpenseReport>(expenseReports, name),
    createReport: report => kube.create<ExpenseReport>(expenseReports, report),
    async deleteReport(name, uid) {
      await kube.delete(expenseReports, name, uid ? { preconditions: { uid } } : {})
    },
    listPolicies: () => kube.listAll<ExpensePolicy>(expensePolicies),
    getPolicy: name => kube.get<ExpensePolicy>(expensePolicies, name),
    createPolicy: policy => kube.create<ExpensePolicy>(expensePolicies, policy),
    updatePolicy: (name, spec) =>
      kube.patch<ExpensePolicy>(expensePolicies, name, { spec }, { type: 'merge' }),
    async deletePolicy(name, uid) {
      await kube.delete(expensePolicies, name, uid ? { preconditions: { uid } } : {})
    },
    overview: () => getEndpoint<Overview>(overviewEndpoint, {}),
    items: (query = {}) =>
      getEndpoint<{ items: ExpenseItem[] }>(itemsEndpoint, {
        reportUID: query.reportUID,
        category: query.category,
        violationsOnly: query.violationsOnly ? 'true' : undefined,
        limit: query.limit ? String(query.limit) : undefined,
      }),
    summary: reportUID => getEndpoint<SpendSummary>(summaryEndpoint, { reportUID }),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint, {}),
    async exportCSV(reportUID) {
      const params = new URLSearchParams()
      if (reportUID) params.set('reportUID', reportUID)
      const qs = params.toString()
      const path = kubeResourcePath(ctx.cluster, exportEndpoint) + (qs ? `?${qs}` : '')
      const response = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'text/csv' } })
      if (!response.ok) {
        const text = await response.text()
        throw new Error(text || `${response.status} ${response.statusText}`.trim())
      }
      return response.text()
    },
    addItem: (reportName, input) => callVerb(reportName, 'add-item', { ...input }),
    deleteItem: (reportName, itemId) => callVerb(reportName, 'delete-item', { itemId }),
    submitReport: (reportName, note = '') => callVerb(reportName, 'submit', { note }),
    approveReport: (reportName, note = '') => callVerb(reportName, 'approve', { note }),
    rejectReport: (reportName, reason) => callVerb(reportName, 'reject', { reason }),
    reimburseReport: (reportName, note = '') => callVerb(reportName, 'reimburse', { note }),
    publishAuditPacket: (reportName, input = {}) => callVerb(reportName, 'publish-audit-packet', { ...input }),
    async seedDemo() {
      const existingPolicies = new Set((await api.listPolicies()).map(p => p.metadata.name))
      const existingReports = new Set((await api.listReports()).map(r => r.metadata.name))

      const demoPolicies = [
        newExpensePolicy('standard-travel', {
          displayName: 'Standard Travel & Meals',
          description: 'Applies to field engineering, sales, and team offsites.',
          categories: ['Travel', 'Meals', 'Lodging', 'Transport', 'Conference'],
          maxItemAmountCents: 65000,
          autoApproveUnderCents: 15000,
          receiptRequiredOverCents: 2500,
          monthlyBudgetCents: 500000,
          currency: 'USD',
          approvers: ['finance-lead@acme.dev', 'vp-eng@acme.dev'],
        }),
        newExpensePolicy('software-tooling', {
          displayName: 'Software & Office Tooling',
          description: 'Monthly SaaS subscriptions, developer tools, and home office supplies.',
          categories: ['Software', 'Office Supplies', 'Equipment'],
          maxItemAmountCents: 40000,
          autoApproveUnderCents: 10000,
          receiptRequiredOverCents: 2000,
          monthlyBudgetCents: 250000,
          currency: 'USD',
          approvers: ['it-ops@acme.dev'],
        }),
      ]

      let policiesCreated = 0
      for (const policy of demoPolicies) {
        if (existingPolicies.has(policy.metadata.name)) continue
        await api.createPolicy(policy)
        policiesCreated++
      }

      const d = (daysAgo: number) => {
        const dt = new Date(Date.now() - daysAgo * 86400000)
        return dt.toISOString().slice(0, 10)
      }

      const demoReports: Array<{
        report: ExpenseReport
        items: AddItemPayload[]
        workflow: 'draft' | 'submit' | 'approve' | 'reimburse'
      }> = [
        {
          report: newExpenseReport('q4-nyc-onsite', {
            title: 'Q4 NYC Engineering Onsite',
            employeeEmail: 'maya.lin@acme.dev',
            department: 'Engineering',
            policyRef: 'standard-travel',
            currency: 'USD',
            notes: 'Quarterly architecture review and customer workshops in New York.',
          }),
          items: [
            { merchant: 'Delta Air Lines', category: 'Travel', amountCents: 48200, incurredOn: d(6), receiptRef: 'RCPT-DL-4821', memo: 'SFO to JFK round-trip', reimbursable: true },
            { merchant: 'Ace Hotel Brooklyn', category: 'Lodging', amountCents: 71500, incurredOn: d(5), receiptRef: 'RCPT-ACE-9910', memo: '2 nights lodging (above per-item cap)', reimbursable: true },
            { merchant: 'Lilia Restaurant', category: 'Meals', amountCents: 16400, incurredOn: d(5), receiptRef: '', memo: 'Team dinner — missing receipt', reimbursable: true },
          ],
          workflow: 'submit',
        },
        {
          report: newExpenseReport('dev-saas-nov', {
            title: 'Developer Cloud & CLI Tools',
            employeeEmail: 'liam.chen@acme.dev',
            department: 'Platform',
            policyRef: 'software-tooling',
            currency: 'USD',
            notes: 'Monthly tooling subscriptions for platform team.',
          }),
          items: [
            { merchant: 'Linear', category: 'Software', amountCents: 4800, incurredOn: d(9), receiptRef: 'INV-LIN-2201', memo: 'Workspace add-on seats', reimbursable: true },
            { merchant: 'Figma', category: 'Software', amountCents: 4500, incurredOn: d(8), receiptRef: 'INV-FIG-8841', memo: 'Design review license', reimbursable: true },
          ],
          workflow: 'submit', // $93 <= $100 auto-approve limit -> auto-approved!
        },
        {
          report: newExpenseReport('kubecon-booth-trip', {
            title: 'KubeCon Summit Travel',
            employeeEmail: 'priya.patel@acme.dev',
            department: 'Developer Relations',
            policyRef: 'standard-travel',
            currency: 'USD',
            notes: 'Booth talks and partner meetings.',
          }),
          items: [
            { merchant: 'United Airlines', category: 'Travel', amountCents: 54000, incurredOn: d(14), receiptRef: 'RCPT-UA-7731', memo: 'Round-trip airfare', reimbursable: true },
            { merchant: 'Marriott Marquis', category: 'Lodging', amountCents: 61200, incurredOn: d(13), receiptRef: 'RCPT-MAR-3029', memo: 'Conference hotel block', reimbursable: true },
            { merchant: 'Uber Business', category: 'Transport', amountCents: 6850, incurredOn: d(12), receiptRef: 'RCPT-UBR-5512', memo: 'Airport transfers', reimbursable: true },
          ],
          workflow: 'reimburse',
        },
        {
          report: newExpenseReport('sales-client-dinner', {
            title: 'Enterprise Renewal Client Dinner',
            employeeEmail: 'alex.rivera@acme.dev',
            department: 'Sales',
            policyRef: 'standard-travel',
            currency: 'USD',
            notes: 'Draft report awaiting taxi receipt upload.',
          }),
          items: [
            { merchant: 'Balthazar Bistro', category: 'Meals', amountCents: 28900, incurredOn: d(2), receiptRef: 'RCPT-BLT-4190', memo: 'Renewal kickoff dinner', reimbursable: true },
            { merchant: 'Lyft', category: 'Transport', amountCents: 3940, incurredOn: d(2), receiptRef: 'RCPT-LYF-1120', memo: 'Return ride to hotel', reimbursable: true },
          ],
          workflow: 'draft',
        },
      ]

      let reportsCreated = 0
      for (const entry of demoReports) {
        const name = entry.report.metadata.name
        if (existingReports.has(name)) continue
        await api.createReport(entry.report)
        reportsCreated++
        for (const item of entry.items) {
          await api.addItem(name, item)
        }
        if (entry.workflow === 'submit') {
          await api.submitReport(name, 'Submitted for review')
        } else if (entry.workflow === 'approve') {
          await api.submitReport(name, 'Submitted for review')
          await api.approveReport(name, 'Approved by finance')
        } else if (entry.workflow === 'reimburse') {
          await api.submitReport(name, 'Submitted for review')
          await api.approveReport(name, 'Approved for payout')
          await api.reimburseReport(name, 'ACH payout settled')
        }
      }

      return { policiesCreated, reportsCreated }
    },
    watchReports: name => ({
      cluster: ctx.cluster,
      ref: expenseReports,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
    watchPolicies: () => ({ cluster: ctx.cluster, ref: expensePolicies }),
  }

  return api
}

export async function envelopeResult<T>(response: Response): Promise<T> {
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
