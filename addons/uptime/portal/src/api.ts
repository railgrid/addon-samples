import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  checksEndpoint,
  integrationsEndpoint,
  monitorsRef,
  overviewEndpoint,
  policiesRef,
  slaEndpoint,
  windowsRef,
  type AlertPolicy,
  type CheckRecord,
  type CheckStatus,
  type CreateRemediationWorkItemRequest,
  type CreateRemediationWorkItemResult,
  type IntegrationsResponse,
  type MaintenanceStatus,
  type MaintenanceWindow,
  type OverviewResponse,
  type PublishSLAReportRequest,
  type PublishSLAReportResult,
  type SLAReport,
  type UptimeMonitor,
} from './addon'
import type { UptimeContext } from './context'

export interface RecordCheckPayload {
  status: CheckStatus
  statusCode?: number
  latencyMs?: number
  region?: string
  sslDaysRemaining?: number
  errorMessage?: string
  checkedAt?: string
}

export interface UptimeAPI {
  kube: KubeClient
  overview(): Promise<OverviewResponse>
  checks(query?: { monitorUID?: string; monitor?: string; search?: string; limit?: number }): Promise<CheckRecord[]>
  sla(days?: number): Promise<SLAReport>
  integrations(): Promise<IntegrationsResponse>

  listMonitors(): Promise<UptimeMonitor[]>
  getMonitor(name: string): Promise<UptimeMonitor>
  createMonitor(monitor: UptimeMonitor): Promise<UptimeMonitor>
  deleteMonitor(name: string, uid?: string): Promise<void>

  listPolicies(): Promise<AlertPolicy[]>
  createPolicy(policy: AlertPolicy): Promise<AlertPolicy>
  deletePolicy(name: string, uid?: string): Promise<void>

  listWindows(): Promise<MaintenanceWindow[]>
  createWindow(windowObj: MaintenanceWindow): Promise<MaintenanceWindow>
  deleteWindow(name: string, uid?: string): Promise<void>

  recordCheck(name: string, input: RecordCheckPayload): Promise<{ check: CheckRecord; monitor: UptimeMonitor }>
  pauseMonitor(name: string): Promise<{ monitor: UptimeMonitor }>
  resumeMonitor(name: string): Promise<{ monitor: UptimeMonitor }>
  acknowledgeMonitor(name: string, acknowledged?: boolean): Promise<{ monitor: UptimeMonitor }>
  publishSLAReport(name: string, input?: PublishSLAReportRequest): Promise<PublishSLAReportResult>
  createRemediationWorkItem(name: string, input?: CreateRemediationWorkItemRequest): Promise<CreateRemediationWorkItemResult>
  transitionWindow(name: string, status: MaintenanceStatus): Promise<{ maintenanceWindow: MaintenanceWindow }>

  watchMonitors(name?: string): WatchTarget
  watchPolicies(): WatchTarget
  watchWindows(): WatchTarget
}

export function uptimeAPI(ctx: Pick<UptimeContext, 'fetch' | 'cluster'>): UptimeAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'uptime-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v) params.set(k, v)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return envelopeResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  // ALL verb POST calls MUST wrap the payload in {"input": ...} per sdk/addon.Input.
  const postVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, body: unknown = {}): Promise<T> => {
    const path = `${kubeResourcePath(ctx.cluster, ref, { name })}/${encodeURIComponent(verb)}`
    return envelopeResult<T>(
      await ctx.fetch(path, {
        method: 'POST',
        headers: {
          Accept: 'application/json',
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ input: body }),
      }),
    )
  }

  return {
    kube,
    overview: () => getEndpoint<OverviewResponse>(overviewEndpoint),
    checks: async (query = {}) => {
      const res = await getEndpoint<{ checks: CheckRecord[] }>(checksEndpoint, {
        monitorUID: query.monitorUID,
        monitor: query.monitor,
        search: query.search?.trim() || undefined,
        limit: query.limit ? String(query.limit) : undefined,
      })
      return res.checks ?? []
    },
    sla: (days = 30) => getEndpoint<SLAReport>(slaEndpoint, { days: String(days) }),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint),

    listMonitors: () => kube.listAll<UptimeMonitor>(monitorsRef),
    getMonitor: name => kube.get<UptimeMonitor>(monitorsRef, name),
    createMonitor: monitor => kube.create<UptimeMonitor>(monitorsRef, monitor),
    async deleteMonitor(name, uid) {
      await kube.delete(monitorsRef, name, uid ? { preconditions: { uid } } : {})
    },

    listPolicies: () => kube.listAll<AlertPolicy>(policiesRef),
    createPolicy: policy => kube.create<AlertPolicy>(policiesRef, policy),
    async deletePolicy(name, uid) {
      await kube.delete(policiesRef, name, uid ? { preconditions: { uid } } : {})
    },

    listWindows: () => kube.listAll<MaintenanceWindow>(windowsRef),
    createWindow: windowObj => kube.create<MaintenanceWindow>(windowsRef, windowObj),
    async deleteWindow(name, uid) {
      await kube.delete(windowsRef, name, uid ? { preconditions: { uid } } : {})
    },

    recordCheck: (name, input) => postVerb(monitorsRef, name, 'record-check', input),
    pauseMonitor: name => postVerb(monitorsRef, name, 'pause', {}),
    resumeMonitor: name => postVerb(monitorsRef, name, 'resume', {}),
    acknowledgeMonitor: (name, acknowledged = true) => postVerb(monitorsRef, name, 'acknowledge', { acknowledged }),
    publishSLAReport: (name, input = {}) => postVerb(monitorsRef, name, 'publish-sla-report', input),
    createRemediationWorkItem: (name, input = {}) => postVerb(monitorsRef, name, 'create-remediation-workitem', input),
    transitionWindow: (name, status) => postVerb(windowsRef, name, 'transition', { status }),

    watchMonitors: name => ({ cluster: ctx.cluster, ref: monitorsRef, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),
    watchPolicies: () => ({ cluster: ctx.cluster, ref: policiesRef }),
    watchWindows: () => ({ cluster: ctx.cluster, ref: windowsRef }),
  }
}

export async function envelopeResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response falls through to status message.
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
