// All statuspage API requests go through ctx.fetch and the Console kube client.
import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  integrationsEndpoint,
  maintenanceWindows,
  newMaintenanceWindow,
  newServiceComponent,
  newStatusIncident,
  serviceComponents,
  statusIncidents,
  summaryEndpoint,
  updatesEndpoint,
  uptimeEndpoint,
  type ComponentStatus,
  type CreateFollowupWorkItemResult,
  type DailyUptime,
  type IncidentImpact,
  type IncidentStatus,
  type IncidentUpdate,
  type IntegrationsResponse,
  type MaintenanceStatus,
  type MaintenanceWindow,
  type PublishPostmortemResult,
  type ServiceComponent,
  type StatusIncident,
  type StatusSummary,
} from './addon'
import type { StatuspageContext } from './context'

export interface UptimeResponse {
  days: number
  samples: DailyUptime[]
  uptime30d: string
  uptime90d: string
  averageUptime: string
}

export interface SeedResult {
  componentsCreated: number
  uptimeSamplesWritten: number
  incidentsCreated: number
  maintenancesCreated: number
}

export interface StatuspageAPI {
  kube: KubeClient
  summary(): Promise<StatusSummary>
  integrations(): Promise<IntegrationsResponse>
  updates(filter: { incidentUID?: string; incident?: string }): Promise<{ updates: IncidentUpdate[] }>
  uptime(filter: { componentUID?: string; component?: string; days?: number }): Promise<UptimeResponse>

  listComponents(): Promise<ServiceComponent[]>
  getComponent(name: string): Promise<ServiceComponent>
  createComponent(comp: ServiceComponent): Promise<ServiceComponent>
  updateComponent(comp: ServiceComponent): Promise<ServiceComponent>
  removeComponent(name: string, uid?: string): Promise<void>
  setComponentStatus(name: string, status: ComponentStatus): Promise<{ name: string; status: ComponentStatus }>
  recordUptime(
    name: string,
    payload: { day: string; uptimePct: number; downtimeMinutes: number; incidentsCount: number },
  ): Promise<{ component: string; sample: DailyUptime; uptime30d: string; uptime90d: string }>

  listIncidents(): Promise<StatusIncident[]>
  getIncident(name: string): Promise<StatusIncident>
  createIncident(inc: StatusIncident): Promise<StatusIncident>
  removeIncident(name: string, uid?: string): Promise<void>
  postIncidentUpdate(
    name: string,
    payload: { status?: IncidentStatus; message: string; author?: string },
  ): Promise<{ incident: string; status: IncidentStatus; update: IncidentUpdate; updateCount: number }>
  resolveIncident(
    name: string,
    payload: { message?: string; postmortemSummary?: string; author?: string; resolvedAt?: string },
  ): Promise<{ incident: string; status: IncidentStatus; durationMinutes: number; update: IncidentUpdate }>
  publishPostmortem(
    name: string,
    payload: { library?: string; title?: string; rootCause?: string; mitigation?: string; actionItems?: string },
  ): Promise<PublishPostmortemResult>
  createFollowupWorkItem(
    name: string,
    payload: { pipelineRef?: string; title?: string; description?: string; acceptanceCriteria?: string[]; priority?: number },
  ): Promise<CreateFollowupWorkItemResult>

  listMaintenances(): Promise<MaintenanceWindow[]>
  createMaintenance(mw: MaintenanceWindow): Promise<MaintenanceWindow>
  removeMaintenance(name: string, uid?: string): Promise<void>
  transitionMaintenance(name: string, status: MaintenanceStatus): Promise<{ name: string; status: MaintenanceStatus }>

  seedDemoWorkspace(onProgress?: (label: string) => void): Promise<SeedResult>
  watchTargets(): WatchTarget[]
}

export function statuspageAPI(ctx: Pick<StatuspageContext, 'fetch' | 'cluster'>): StatuspageAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'statuspage-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v) params.set(k, v)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return envelopeResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(ref: KubeResourceRef, name: string, verb: string, body: unknown): Promise<T> => {
    const path = `${kubeResourcePath(ctx.cluster, ref, { name })}/${encodeURIComponent(verb)}`
    return envelopeResult<T>(
      await ctx.fetch(path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify({ input: body }),
      }),
    )
  }

  const api: StatuspageAPI = {
    kube,
    summary: () => getEndpoint<StatusSummary>(summaryEndpoint),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint),
    updates: filter => getEndpoint<{ updates: IncidentUpdate[] }>(updatesEndpoint, {
      incidentUID: filter.incidentUID,
      incident: filter.incident,
    }),
    uptime: filter => getEndpoint<UptimeResponse>(uptimeEndpoint, {
      componentUID: filter.componentUID,
      component: filter.component,
      days: filter.days ? String(filter.days) : undefined,
    }),

    listComponents: () => kube.listAll<ServiceComponent>(serviceComponents),
    getComponent: name => kube.get<ServiceComponent>(serviceComponents, name),
    createComponent: comp => kube.create<ServiceComponent>(serviceComponents, comp),
    updateComponent: comp => kube.update<ServiceComponent>(serviceComponents, comp),
    async removeComponent(name, uid) {
      await kube.delete(serviceComponents, name, uid ? { preconditions: { uid } } : {})
    },
    setComponentStatus: (name, status) => postVerb(serviceComponents, name, 'set-status', { status }),
    recordUptime: (name, payload) => postVerb(serviceComponents, name, 'record-uptime', payload),

    listIncidents: () => kube.listAll<StatusIncident>(statusIncidents),
    getIncident: name => kube.get<StatusIncident>(statusIncidents, name),
    createIncident: inc => kube.create<StatusIncident>(statusIncidents, inc),
    async removeIncident(name, uid) {
      await kube.delete(statusIncidents, name, uid ? { preconditions: { uid } } : {})
    },
    postIncidentUpdate: (name, payload) => postVerb(statusIncidents, name, 'post-update', payload),
    resolveIncident: (name, payload) => postVerb(statusIncidents, name, 'resolve', payload),
    publishPostmortem: (name, payload) => postVerb(statusIncidents, name, 'publish-postmortem', payload),
    createFollowupWorkItem: (name, payload) => postVerb(statusIncidents, name, 'create-followup-workitem', payload),

    listMaintenances: () => kube.listAll<MaintenanceWindow>(maintenanceWindows),
    createMaintenance: mw => kube.create<MaintenanceWindow>(maintenanceWindows, mw),
    async removeMaintenance(name, uid) {
      await kube.delete(maintenanceWindows, name, uid ? { preconditions: { uid } } : {})
    },
    transitionMaintenance: (name, status) => postVerb(maintenanceWindows, name, 'transition', { status }),

    async seedDemoWorkspace(onProgress) {
      const result: SeedResult = {
        componentsCreated: 0,
        uptimeSamplesWritten: 0,
        incidentsCreated: 0,
        maintenancesCreated: 0,
      }

      onProgress?.('Checking existing resources…')
      const [existingComps, existingIncs, existingMws] = await Promise.all([
        api.listComponents(),
        api.listIncidents(),
        api.listMaintenances(),
      ])
      const compSet = new Set(existingComps.map(c => c.metadata.name))
      const incSet = new Set(existingIncs.map(i => i.metadata.name))
      const mwSet = new Set(existingMws.map(m => m.metadata.name))

      const demoComponents: Array<{
        name: string
        displayName: string
        group: string
        description: string
        status: ComponentStatus
        displayOrder: number
        dips: Array<{ daysAgo: number; pct: number; down: number; incs: number }>
      }> = [
        {
          name: 'api-gateway',
          displayName: 'API Gateway',
          group: 'Core Platform',
          description: 'Public REST & GraphQL ingress handling customer traffic.',
          status: 'operational',
          displayOrder: 1,
          dips: [{ daysAgo: 18, pct: 99.65, down: 5, incs: 1 }],
        },
        {
          name: 'auth-sso',
          displayName: 'Authentication & SSO',
          group: 'Core Platform',
          description: 'OIDC, SAML, session tokens, and RBAC evaluation.',
          status: 'operational',
          displayOrder: 2,
          dips: [],
        },
        {
          name: 'postgres-primary',
          displayName: 'Primary Database',
          group: 'Data Plane',
          description: 'Transactional multi-AZ Postgres cluster.',
          status: 'operational',
          displayOrder: 1,
          dips: [{ daysAgo: 42, pct: 99.31, down: 10, incs: 1 }],
        },
        {
          name: 'webhooks-worker',
          displayName: 'Webhook Delivery',
          group: 'Data Plane',
          description: 'Asynchronous outbound webhook dispatcher and retries.',
          status: 'degraded',
          displayOrder: 2,
          dips: [
            { daysAgo: 0, pct: 97.92, down: 30, incs: 1 },
            { daysAgo: 12, pct: 99.17, down: 12, incs: 1 },
          ],
        },
        {
          name: 'global-cdn',
          displayName: 'Edge CDN',
          group: 'Edge & Delivery',
          description: 'Static assets and cached edge responses worldwide.',
          status: 'operational',
          displayOrder: 1,
          dips: [],
        },
        {
          name: 'notification-bus',
          displayName: 'Email & Alerts',
          group: 'Edge & Delivery',
          description: 'Transactional email and alert fan-out pipeline.',
          status: 'operational',
          displayOrder: 2,
          dips: [{ daysAgo: 63, pct: 98.89, down: 16, incs: 1 }],
        },
      ]

      onProgress?.('Creating service components…')
      for (const item of demoComponents) {
        if (!compSet.has(item.name)) {
          await api.createComponent(newServiceComponent(item))
          result.componentsCreated++
        }
      }

      // Seed 90 days of uptime samples per component, idempotently skipping existing days.
      const today = new Date()
      const todayUTC = new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate()))
      const uptimeTasks: Array<{ name: string; day: string; pct: number; down: number; incs: number }> = []

      for (const item of demoComponents) {
        const existingUptime = await api.uptime({ component: item.name, days: 90 }).catch(() => ({ samples: [] as DailyUptime[] }))
        const existingDays = new Set(existingUptime.samples.map(s => s.day))
        const dipMap = new Map(item.dips.map(d => [d.daysAgo, d]))
        for (let ago = 89; ago >= 0; ago--) {
          const day = new Date(todayUTC.getTime() - ago * 86_400_000).toISOString().slice(0, 10)
          if (existingDays.has(day)) continue
          const dip = dipMap.get(ago)
          uptimeTasks.push({
            name: item.name,
            day,
            pct: dip ? dip.pct : 100,
            down: dip ? dip.down : 0,
            incs: dip ? dip.incs : 0,
          })
        }
      }

      const concurrency = 12
      for (let i = 0; i < uptimeTasks.length; i += concurrency) {
        const batch = uptimeTasks.slice(i, i + concurrency)
        onProgress?.(`Seeding 90d uptime (${Math.min(i + batch.length, uptimeTasks.length)}/${uptimeTasks.length})…`)
        await Promise.all(
          batch.map(t =>
            api.recordUptime(t.name, {
              day: t.day,
              uptimePct: t.pct,
              downtimeMinutes: t.down,
              incidentsCount: t.incs,
            }),
          ),
        )
        result.uptimeSamplesWritten += batch.length
      }

      // Demo incidents + chronological timelines.
      const demoIncidents: Array<{
        name: string
        title: string
        impact: IncidentImpact
        status: IncidentStatus
        affectedComponents: string[]
        startedAgoMinutes: number
        resolvedAgoMinutes?: number
        postmortemSummary?: string
        updates: Array<{ status: IncidentStatus; message: string; author: string }>
      }> = [
        {
          name: 'webhook-delivery-delays',
          title: 'Elevated webhook delivery latency in us-east',
          impact: 'minor',
          status: 'monitoring',
          affectedComponents: ['webhooks-worker'],
          startedAgoMinutes: 55,
          updates: [
            {
              status: 'investigating',
              message: 'We are investigating increased queue depth on outbound webhook workers in us-east.',
              author: 'platform-sre',
            },
            {
              status: 'identified',
              message: 'Identified a retry storm against a slow downstream batch endpoint consuming worker slots.',
              author: 'platform-sre',
            },
            {
              status: 'monitoring',
              message: 'Deployed per-tenant rate isolation and scaled worker replicas. Queue depth is draining normally.',
              author: 'platform-sre',
            },
          ],
        },
        {
          name: 'api-gateway-tls-reload',
          title: 'Brief API Gateway 502 spike during edge certificate rotation',
          impact: 'major',
          status: 'resolved',
          affectedComponents: ['api-gateway'],
          startedAgoMinutes: 60 * 24 * 18 + 32,
          resolvedAgoMinutes: 60 * 24 * 18 + 12,
          postmortemSummary: 'Root cause: an ingress reload dropped keep-alive connections under peak traffic. Mitigation: enabled graceful connection draining and automated canary checks on certificate rotation.',
          updates: [
            {
              status: 'investigating',
              message: 'Seeing intermittent 502 responses from API Gateway following scheduled certificate rotation.',
              author: 'platform-ops',
            },
            {
              status: 'identified',
              message: 'Keep-alive sockets closed prematurely during hot reload across two edge nodes.',
              author: 'platform-ops',
            },
            {
              status: 'resolved',
              message: 'Drained affected nodes and rolled out graceful reload settings. Error rate returned to 0%.',
              author: 'platform-ops',
            },
          ],
        },
      ]

      onProgress?.('Seeding incidents and timelines…')
      for (const inc of demoIncidents) {
        if (!incSet.has(inc.name)) {
          const startedAt = new Date(Date.now() - inc.startedAgoMinutes * 60_000).toISOString().replace(/\.\d{3}Z$/, 'Z')
          await api.createIncident(
            newStatusIncident({
              name: inc.name,
              title: inc.title,
              impact: inc.impact,
              status: 'investigating',
              affectedComponents: inc.affectedComponents,
              startedAt,
            }),
          )
          for (const u of inc.updates) {
            if (u.status === 'resolved' && inc.resolvedAgoMinutes !== undefined) {
              const resolvedAt = new Date(Date.now() - inc.resolvedAgoMinutes * 60_000).toISOString().replace(/\.\d{3}Z$/, 'Z')
              await api.resolveIncident(inc.name, {
                message: u.message,
                author: u.author,
                postmortemSummary: inc.postmortemSummary,
                resolvedAt,
              })
            } else {
              await api.postIncidentUpdate(inc.name, u)
            }
          }
          result.incidentsCreated++
        }
      }

      // Demo maintenance windows.
      const demoMaintenances = [
        {
          name: 'pg-minor-upgrade',
          title: 'PostgreSQL 17 minor security patch & vacuum tuning',
          description: 'Rolling standby failover expected to complete within 2 minutes; read replicas remain available.',
          affectedComponents: ['postgres-primary'],
          startOffsetHours: 36,
          durationHours: 2,
          status: 'scheduled' as MaintenanceStatus,
        },
        {
          name: 'cdn-pop-expansion',
          title: 'Edge CDN Frankfurt & Tokyo PoP capacity expansion',
          description: 'Traffic shifting across regional PoPs with no anticipated customer downtime.',
          affectedComponents: ['global-cdn', 'api-gateway'],
          startOffsetHours: 96,
          durationHours: 3,
          status: 'scheduled' as MaintenanceStatus,
        },
      ]

      onProgress?.('Scheduling maintenance windows…')
      for (const mw of demoMaintenances) {
        if (!mwSet.has(mw.name)) {
          const start = new Date(Date.now() + mw.startOffsetHours * 3_600_000)
          const end = new Date(start.getTime() + mw.durationHours * 3_600_000)
          await api.createMaintenance(
            newMaintenanceWindow({
              name: mw.name,
              title: mw.title,
              description: mw.description,
              affectedComponents: mw.affectedComponents,
              scheduledStart: start.toISOString().replace(/\.\d{3}Z$/, 'Z'),
              scheduledEnd: end.toISOString().replace(/\.\d{3}Z$/, 'Z'),
              status: mw.status,
            }),
          )
          result.maintenancesCreated++
        }
      }

      return result
    },

    watchTargets: () => [
      { cluster: ctx.cluster, ref: serviceComponents },
      { cluster: ctx.cluster, ref: statusIncidents },
      { cluster: ctx.cluster, ref: maintenanceWindows },
    ],
  }

  return api
}

export async function envelopeResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response: fall back to HTTP status text.
  }
  if (!response.ok || body.error) {
    throw new Error(body.error?.message || body.message || `${response.status} ${response.statusText}`.trim())
  }
  return body.result as T
}

export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  return String(error)
}
