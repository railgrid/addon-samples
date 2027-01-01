// What this add-on is, for its pages: API group/version, resource refs,
// TypeScript types matching apis/v1alpha1, and custom element naming.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'errors.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const errorSources: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'errorsources' }
export const errorIssues: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'errorissues' }

export const BUILD_NAME = 'error-triage'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type SourceProvider = 'mock' | 'sentry' | 'rollbar'
export type ErrorLevel = 'fatal' | 'error' | 'warning'
export type ErrorPhase = 'Unresolved' | 'Triaged' | 'Ignored' | 'Resolved'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface ErrorSource extends KubeObject {
  spec?: {
    displayName?: string
    provider?: SourceProvider
    organization?: string
    project?: string
    baseURL?: string
    secretRef?: string
    pollIntervalMinutes?: number
  }
  status?: {
    openIssueCount?: number
    lastSyncedAt?: string
    lastError?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface ErrorIssue extends KubeObject {
  spec?: {
    sourceRef?: string
    externalID?: string
    title?: string
    culprit?: string
    service?: string
    level?: ErrorLevel
    eventCount?: number
    userCount?: number
    firstSeen?: string
    lastSeen?: string
    stackSummary?: string
    repositoryRef?: string
  }
  status?: {
    phase?: ErrorPhase
    assignee?: string
    triageNote?: string
    linkedPR?: string
    resolvedBy?: string
    resolvedAt?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface TriageLogEntry {
  id: string
  issueUID: string
  action: string
  actor: string
  detail: string
  createdAt: string
}

export interface TriageLogResponse {
  entries: TriageLogEntry[]
}

export interface TriageVerbResponse {
  status: ErrorIssue['status']
  entry: TriageLogEntry
}

export function effectivePhase(issue: ErrorIssue): ErrorPhase {
  const p = issue.status?.phase
  if (p === 'Unresolved' || p === 'Triaged' || p === 'Ignored' || p === 'Resolved') return p
  return 'Unresolved'
}

export function effectiveLevel(issue: ErrorIssue): ErrorLevel {
  const l = issue.spec?.level
  if (l === 'fatal' || l === 'warning') return l
  return 'error'
}

export function sourceStatus(source: ErrorSource): 'Ready' | 'Error' | 'Pending' | 'Deleting' {
  if (source.metadata.deletionTimestamp) return 'Deleting'
  const ready = source.status?.conditions?.find(c => c.type === 'Ready')
  const current = (source.status?.observedGeneration ?? 0) >= (source.metadata.generation ?? 0)
  if (!ready || !current) return 'Pending'
  return ready.status === 'True' ? 'Ready' : 'Error'
}

export function levelTone(level: string): 'danger' | 'warning' | 'muted' {
  switch (level) {
    case 'fatal':
      return 'danger'
    case 'error':
      return 'warning'
    default:
      return 'muted'
  }
}

export function phaseTone(phase: string): 'danger' | 'warning' | 'success' | 'muted' {
  switch (phase) {
    case 'Unresolved':
      return 'danger'
    case 'Triaged':
      return 'warning'
    case 'Resolved':
      return 'success'
    default:
      return 'muted'
  }
}

export function sourceStatusTone(status: string): 'success' | 'danger' | 'warning' | 'muted' {
  switch (status) {
    case 'Ready':
      return 'success'
    case 'Error':
    case 'Deleting':
      return 'danger'
    default:
      return 'warning'
  }
}

export function actionTone(action: string): 'success' | 'warning' | 'danger' | 'muted' {
  switch (action) {
    case 'resolve':
      return 'success'
    case 'assign':
      return 'warning'
    case 'reopen':
      return 'danger'
    default:
      return 'muted'
  }
}

export function newErrorSource(input: {
  name: string
  displayName: string
  provider: SourceProvider
  organization?: string
  project?: string
  baseURL?: string
  secretRef?: string
  pollIntervalMinutes?: number
}): ErrorSource {
  const spec: NonNullable<ErrorSource['spec']> = {
    displayName: input.displayName,
    provider: input.provider,
    pollIntervalMinutes: input.pollIntervalMinutes ?? 5,
  }
  if (input.organization?.trim()) spec.organization = input.organization.trim()
  if (input.project?.trim()) spec.project = input.project.trim()
  if (input.baseURL?.trim()) spec.baseURL = input.baseURL.trim()
  if (input.secretRef?.trim()) spec.secretRef = input.secretRef.trim()
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ErrorSource',
    metadata: { name: input.name },
    spec,
  }
}

export function demoMockIssues(sourceName: string): ErrorIssue[] {
  const samples: Array<{
    name: string
    externalID: string
    title: string
    culprit: string
    service: string
    level: ErrorLevel
    eventCount: number
    userCount: number
    firstSeen: string
    lastSeen: string
    stackSummary: string
  }> = [
    {
      name: `${sourceName}-mock-1001`,
      externalID: 'mock-1001',
      title: 'pq: deadlock detected on invoice_items row update',
      culprit: 'billing/invoice.go:UpdateLineItems',
      service: 'billing-api',
      level: 'fatal',
      eventCount: 4821,
      userCount: 612,
      firstSeen: '2026-12-26T08:14:22Z',
      lastSeen: '2026-12-28T23:41:05Z',
      stackSummary: `pq: deadlock detected (SQLSTATE 40P01)
  at billing/invoice.go:184 UpdateLineItems()
  at billing/invoice.go:92  FinalizeInvoice()
  at api/handlers/billing.go:217 POST /v1/invoices/:id/finalize
  at net/http/server.go:2220 HandlerFunc.ServeHTTP()`,
    },
    {
      name: `${sourceName}-mock-1002`,
      externalID: 'mock-1002',
      title: 'JWKS cache miss caused 502 spike during key rotation',
      culprit: 'auth/jwks.go:VerifyBearerToken',
      service: 'auth-gateway',
      level: 'fatal',
      eventCount: 1943,
      userCount: 1104,
      firstSeen: '2026-12-28T14:02:11Z',
      lastSeen: '2026-12-28T23:39:48Z',
      stackSummary: `errors.New("jwks: unknown kid=rot-2026-12b after stale refresh")
  at auth/jwks.go:129 VerifyBearerToken()
  at middleware/auth.go:64 RequireSession()
  at gateway/proxy.go:142 ForwardRequest()
  at net/http/server.go:2220 HandlerFunc.ServeHTTP()`,
    },
    {
      name: `${sourceName}-mock-1003`,
      externalID: 'mock-1003',
      title: "TypeError: Cannot read properties of undefined (reading 'currency')",
      culprit: 'src/checkout/pricing.ts:computeCartTotal',
      service: 'checkout-worker',
      level: 'error',
      eventCount: 937,
      userCount: 284,
      firstSeen: '2026-12-27T11:20:03Z',
      lastSeen: '2026-12-28T23:18:19Z',
      stackSummary: `TypeError: Cannot read properties of undefined (reading 'currency')
  at computeCartTotal (src/checkout/pricing.ts:47:28)
  at processOrderJob (src/workers/checkout.ts:112:19)
  at Queue.runJob (node_modules/bullmq/src/classes/worker.ts:388:12)`,
    },
    {
      name: `${sourceName}-mock-1004`,
      externalID: 'mock-1004',
      title: 'TLS handshake timeout delivering webhook event evt_3Qx8P2',
      culprit: 'webhooks/dispatch.go:deliverAttempt',
      service: 'webhook-dispatcher',
      level: 'error',
      eventCount: 512,
      userCount: 91,
      firstSeen: '2026-12-25T19:45:00Z',
      lastSeen: '2026-12-28T22:55:42Z',
      stackSummary: `net/http: TLS handshake timeout (client timeout 10s exceeded)
  at webhooks/dispatch.go:203 deliverAttempt()
  at webhooks/retry.go:88 ExecuteWithBackoff()
  at webhooks/worker.go:54 Run()`,
    },
    {
      name: `${sourceName}-mock-1005`,
      externalID: 'mock-1005',
      title: 'Slow bulk index flush exceeded 2.5s latency budget',
      culprit: 'search/indexer.go:flushBatch',
      service: 'search-indexer',
      level: 'warning',
      eventCount: 328,
      userCount: 47,
      firstSeen: '2026-12-24T06:30:15Z',
      lastSeen: '2026-12-28T21:12:07Z',
      stackSummary: `warn: bulk flush took 3.84s (budget 2.50s, docs=500, retries=2)
  at search/indexer.go:154 flushBatch()
  at search/indexer.go:97 ConsumeChanges()
  at cmd/indexer/main.go:71 main()`,
    },
  ]
  return samples.map(s => ({
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ErrorIssue',
    metadata: {
      name: s.name,
      labels: { 'errors.samples.railgrid.ai/source': sourceName },
    },
    spec: {
      sourceRef: sourceName,
      externalID: s.externalID,
      title: s.title,
      culprit: s.culprit,
      service: s.service,
      level: s.level,
      eventCount: s.eventCount,
      userCount: s.userCount,
      firstSeen: s.firstSeen,
      lastSeen: s.lastSeen,
      stackSummary: s.stackSummary,
    },
  }))
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
export const SECRET_OWNER_LABEL = 'railgrid.ai/owner=error-triage'
