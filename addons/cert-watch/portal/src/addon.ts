// What this add-on is, for its pages: the API they read and write, and the
// name its custom element is defined under.

import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'certs.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const watchedEndpoints: KubeResourceRef = {
  group: GROUP,
  version: VERSION,
  resource: 'watchedendpoints',
}

export const BUILD_NAME = 'cert-watch'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type ProbeMode = 'live' | 'mock'
export type EndpointHealth = 'Healthy' | 'Warning' | 'Critical' | 'Unreachable'
export type EndpointDisplayHealth = EndpointHealth | 'Pending' | 'Deleting'
export type StatusTone = 'success' | 'warning' | 'danger' | 'muted'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface WatchedEndpointSpec {
  displayName?: string
  host: string
  port?: number
  path?: string
  probeMode?: ProbeMode
  warnDaysBeforeExpiry?: number
  criticalDaysBeforeExpiry?: number
  checkIntervalMinutes?: number
  tags?: string[]
}

export interface WatchedEndpointStatus {
  health?: EndpointHealth
  subject?: string
  issuer?: string
  notBefore?: string
  notAfter?: string
  daysRemaining?: number
  sans?: string[]
  httpStatus?: number
  resolvedIPs?: string[]
  lastCheckedAt?: string
  lastError?: string
  observedGeneration?: number
  conditions?: Condition[]
}

export interface WatchedEndpoint extends KubeObject {
  spec?: WatchedEndpointSpec
  status?: WatchedEndpointStatus
}

export interface CertificateInfo {
  subject: string
  issuer: string
  serialNumber: string
  notBefore: string
  notAfter: string
  dnsNames?: string[]
  ipAddresses?: string[]
  isCA: boolean
  signatureAlgorithm?: string
  publicKeyAlgorithm?: string
  version: number
}

export interface ProbeResult {
  host: string
  port: number
  probeMode: ProbeMode
  health: EndpointHealth
  subject?: string
  issuer?: string
  notBefore?: string
  notAfter?: string
  daysRemaining: number
  sans?: string[]
  httpStatus?: number
  resolvedIPs?: string[]
  checkedAt: string
  error?: string
  tlsVersion?: string
  cipherSuite?: string
  verified: boolean
  chain?: CertificateInfo[]
}

export interface CheckNowResult {
  name: string
  result: ProbeResult
}

export function endpointHealth(ep: WatchedEndpoint): EndpointDisplayHealth {
  if (ep.metadata.deletionTimestamp) return 'Deleting'
  if (ep.status?.health) return ep.status.health
  return 'Pending'
}

export function healthTone(health: EndpointDisplayHealth): StatusTone {
  switch (health) {
    case 'Healthy':
      return 'success'
    case 'Warning':
    case 'Pending':
      return 'warning'
    case 'Critical':
    case 'Unreachable':
      return 'danger'
    default:
      return 'muted'
  }
}

export function daysRemainingLabel(ep: WatchedEndpoint): string {
  if (!ep.status?.lastCheckedAt) return '—'
  if (ep.status.health === 'Unreachable') return 'Unreachable'
  const days = ep.status.daysRemaining ?? 0
  if (days < 0) return `Expired (${days}d)`
  if (days === 0) return 'Expires today'
  return `${days}d`
}

export function daysBadgeClass(ep: WatchedEndpoint): string {
  const health = endpointHealth(ep)
  switch (health) {
    case 'Healthy':
      return 'k-badge k-badge--success'
    case 'Warning':
      return 'k-badge k-badge--warning'
    case 'Critical':
    case 'Unreachable':
      return 'k-badge k-badge--danger'
    default:
      return 'k-badge k-badge--muted'
  }
}

export function effectivePort(ep: WatchedEndpoint): number {
  return ep.spec?.port && ep.spec.port > 0 ? ep.spec.port : 443
}

export function effectiveProbeMode(ep: WatchedEndpoint): ProbeMode {
  return ep.spec?.probeMode === 'mock' ? 'mock' : 'live'
}

export function formatEndpointAddress(ep: WatchedEndpoint): string {
  const host = ep.spec?.host ?? ''
  const port = effectivePort(ep)
  const path = ep.spec?.path ? (ep.spec.path.startsWith('/') ? ep.spec.path : `/${ep.spec.path}`) : ''
  return `${host}:${port}${path}`
}

export function formatShortDate(iso?: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toISOString().replace('T', ' ').slice(0, 16) + ' UTC'
}

export function newWatchedEndpoint(name: string, spec: WatchedEndpointSpec): WatchedEndpoint {
  const clean: WatchedEndpointSpec = {
    host: spec.host.trim(),
    port: spec.port ?? 443,
    probeMode: spec.probeMode ?? 'live',
    warnDaysBeforeExpiry: spec.warnDaysBeforeExpiry ?? 30,
    criticalDaysBeforeExpiry: spec.criticalDaysBeforeExpiry ?? 7,
    checkIntervalMinutes: spec.checkIntervalMinutes ?? 60,
  }
  if (spec.displayName?.trim()) clean.displayName = spec.displayName.trim()
  if (spec.path?.trim()) clean.path = spec.path.trim()
  if (spec.tags && spec.tags.length > 0) clean.tags = spec.tags
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'WatchedEndpoint',
    metadata: { name },
    spec: clean,
  }
}

export const DEMO_ENDPOINTS: ReadonlyArray<{ name: string; spec: WatchedEndpointSpec }> = [
  {
    name: 'demo-api',
    spec: {
      displayName: 'Production API Gateway',
      host: 'api.example.com',
      port: 443,
      path: '/healthz',
      probeMode: 'mock',
      warnDaysBeforeExpiry: 30,
      criticalDaysBeforeExpiry: 7,
      checkIntervalMinutes: 60,
      tags: ['demo', 'prod'],
    },
  },
  {
    name: 'demo-staging',
    spec: {
      displayName: 'Staging Ingress',
      host: 'staging.example.com',
      port: 443,
      path: '/readyz',
      probeMode: 'mock',
      warnDaysBeforeExpiry: 30,
      criticalDaysBeforeExpiry: 7,
      checkIntervalMinutes: 60,
      tags: ['demo', 'staging'],
    },
  },
  {
    name: 'demo-legacy',
    spec: {
      displayName: 'Legacy Payments Edge',
      host: 'legacy.example.com',
      port: 443,
      probeMode: 'mock',
      warnDaysBeforeExpiry: 30,
      criticalDaysBeforeExpiry: 7,
      checkIntervalMinutes: 60,
      tags: ['demo', 'urgent'],
    },
  },
]

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
