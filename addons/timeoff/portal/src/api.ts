// Every request of the timeoff add-on's pages goes through ctx.fetch.
// Verbs send POST {"input": ...} envelopes to kubeVerbPath(...).
import { createKubeClient, kubeResourcePath, kubeVerbPath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  calendarEndpoint,
  employeeBalances,
  employeeDetailEndpoint,
  exportEndpoint,
  leavePolicies,
  overviewEndpoint,
  type BalanceSummary,
  type CalendarResponse,
  type EmployeeBalance,
  type EmployeeDetailResponse,
  type LeavePolicy,
  type LeaveRequest,
  type LedgerEntry,
  type OverviewResponse,
} from './addon'
import type { TimeoffContext } from './context'

export interface RequestLeaveInput {
  startDate: string
  endDate: string
  hours?: number
  reason?: string
}

export interface DecideLeaveInput {
  requestId: string
  decision: 'approve' | 'deny'
  decisionNote?: string
}

export interface CancelLeaveInput {
  requestId: string
  note?: string
}

export interface AdjustBalanceInput {
  kind: 'adjustment' | 'accrual' | 'carryover'
  deltaHours: number
  note?: string
}

export interface CalendarQuery {
  from?: string
  to?: string
  department?: string
}

export interface TimeoffAPI {
  kube: KubeClient
  listPolicies(): Promise<LeavePolicy[]>
  createPolicy(policy: LeavePolicy): Promise<LeavePolicy>
  deletePolicy(name: string, uid?: string): Promise<void>
  listEmployees(): Promise<EmployeeBalance[]>
  getEmployee(name: string): Promise<EmployeeBalance>
  createEmployee(employee: EmployeeBalance): Promise<EmployeeBalance>
  deleteEmployee(name: string, uid?: string): Promise<void>
  // Verbs (POST {"input": ...})
  requestLeave(employeeName: string, input: RequestLeaveInput): Promise<{ request: LeaveRequest; balance: BalanceSummary }>
  decideLeave(employeeName: string, input: DecideLeaveInput): Promise<{ request: LeaveRequest; balance: BalanceSummary }>
  cancelLeave(employeeName: string, input: CancelLeaveInput): Promise<{ request: LeaveRequest; balance: BalanceSummary }>
  adjustBalance(employeeName: string, input: AdjustBalanceInput): Promise<{ entry: LedgerEntry; balance: BalanceSummary }>
  // Backend endpoints
  overview(): Promise<OverviewResponse>
  employeeDetail(name: string): Promise<EmployeeDetailResponse>
  calendar(query?: CalendarQuery): Promise<CalendarResponse>
  exportCSV(kind?: 'all' | 'balances' | 'requests'): Promise<string>
  // Watch targets for live refresh
  watchTargets(): WatchTarget[]
  watchEmployee(name: string): WatchTarget[]
}

export function timeoffAPI(ctx: Pick<TimeoffContext, 'fetch' | 'cluster'>): TimeoffAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'timeoff-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, name?: string, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value) params.set(key, value)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref, { name }) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(name: string, verb: string, input: unknown): Promise<T> => {
    const path = kubeVerbPath(ctx.cluster, employeeBalances, name, verb)
    return endpointResult<T>(
      await ctx.fetch(path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify({ input }),
      }),
    )
  }

  return {
    kube,
    listPolicies: () => kube.listAll<LeavePolicy>(leavePolicies),
    createPolicy: policy => kube.create<LeavePolicy>(leavePolicies, policy),
    async deletePolicy(name, uid) {
      await kube.delete(leavePolicies, name, uid ? { preconditions: { uid } } : {})
    },
    listEmployees: () => kube.listAll<EmployeeBalance>(employeeBalances),
    getEmployee: name => kube.get<EmployeeBalance>(employeeBalances, name),
    createEmployee: employee => kube.create<EmployeeBalance>(employeeBalances, employee),
    async deleteEmployee(name, uid) {
      await kube.delete(employeeBalances, name, uid ? { preconditions: { uid } } : {})
    },
    requestLeave: (employeeName, input) => postVerb(employeeName, 'request-leave', input),
    decideLeave: (employeeName, input) => postVerb(employeeName, 'decide-leave', input),
    cancelLeave: (employeeName, input) => postVerb(employeeName, 'cancel-leave', input),
    adjustBalance: (employeeName, input) => postVerb(employeeName, 'adjust-balance', input),
    overview: () => getEndpoint<OverviewResponse>(overviewEndpoint),
    employeeDetail: name => getEndpoint<EmployeeDetailResponse>(employeeDetailEndpoint, name),
    calendar: (query = {}) => getEndpoint<CalendarResponse>(calendarEndpoint, undefined, {
      from: query.from,
      to: query.to,
      department: query.department,
    }),
    async exportCSV(kind = 'all') {
      const path = kubeResourcePath(ctx.cluster, exportEndpoint) + `?kind=${encodeURIComponent(kind)}`
      const response = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'text/csv' } })
      if (!response.ok) {
        const text = await response.text()
        let msg = `${response.status} ${response.statusText}`.trim()
        try {
          const parsed = text ? JSON.parse(text) : {}
          msg = parsed?.error?.message || parsed?.message || msg
        } catch {
          // keep status text
        }
        throw new Error(msg)
      }
      return response.text()
    },
    watchTargets: () => [
      { cluster: ctx.cluster, ref: employeeBalances },
      { cluster: ctx.cluster, ref: leavePolicies },
    ],
    watchEmployee: name => [
      { cluster: ctx.cluster, ref: employeeBalances, fieldSelector: `metadata.name=${name}` },
      { cluster: ctx.cluster, ref: leavePolicies },
    ],
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Not JSON: fall back to status line.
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
