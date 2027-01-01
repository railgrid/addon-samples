// API metadata, resource references, and wire types for the webhook-router
// add-on's console pages.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'webhooks.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const webhookEndpoints: KubeResourceRef = {
  group: GROUP,
  version: VERSION,
  resource: 'webhookendpoints',
}

export const deliveriesEndpoint: KubeResourceRef = {
  group: GROUP,
  version: VERSION,
  resource: 'deliveries',
}

export const statsEndpoint: KubeResourceRef = {
  group: GROUP,
  version: VERSION,
  resource: 'stats',
}

export const BUILD_NAME = 'webhook-router'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type SignatureAlgorithm = 'hmac-sha256' | 'none'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface WebhookEndpoint extends KubeObject {
  spec?: {
    displayName?: string
    source?: string
    signatureHeader?: string
    signatureAlgorithm?: SignatureAlgorithm
    secretRef?: string
    eventFilter?: string[]
    targetNote?: string
    enabled?: boolean
  }
  status?: {
    totalDeliveries?: number
    verifiedDeliveries?: number
    rejectedDeliveries?: number
    lastDeliveryAt?: string
    lastError?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface WebhookDelivery {
  id: string
  endpointUid: string
  endpointName: string
  source: string
  eventType: string
  verified: boolean
  status: 'delivered' | 'filtered' | 'rejected' | string
  headersJson: string
  payloadJson: string
  errorMessage: string
  receivedAt: string
  replayedCount: number
}

export interface DeliveryStats {
  total: number
  verified: number
  rejected: number
  filtered: number
  replayed: number
  verificationRate: number
  bySource: Record<string, number>
  byEventType: Record<string, number>
}

export interface ReplayReceipt {
  replayed: boolean
  delivery: WebhookDelivery
  status: string
  matchedFilter: boolean
  replayedCount: number
  note: string
}

export interface DeliverResult {
  delivery: WebhookDelivery
  verified: boolean
  status: string
  errorMessage?: string
}

export interface SimulateResult {
  delivery: WebhookDelivery
  simulated: boolean
  verified: boolean
  status: string
}

export function endpointStatus(ep: WebhookEndpoint): 'Ready' | 'Pending' | 'Failed' | 'Disabled' | 'Deleting' {
  if (ep.metadata.deletionTimestamp) return 'Deleting'
  if (ep.spec?.enabled === false) return 'Disabled'
  const ready = ep.status?.conditions?.find(c => c.type === 'Ready')
  const current = (ep.status?.observedGeneration ?? 0) >= (ep.metadata.generation ?? 0)
  if (ready?.status === 'True' && current) return 'Ready'
  return ready?.status === 'False' ? 'Failed' : 'Pending'
}

export interface NewEndpointInput {
  name: string
  displayName?: string
  source: string
  signatureHeader?: string
  signatureAlgorithm: SignatureAlgorithm
  secretRef?: string
  eventFilter?: string[]
  targetNote?: string
  enabled?: boolean
}

export function newWebhookEndpoint(input: NewEndpointInput): WebhookEndpoint {
  const spec: NonNullable<WebhookEndpoint['spec']> = {
    source: input.source.trim(),
    signatureHeader: (input.signatureHeader ?? '').trim() || 'X-Signature-256',
    signatureAlgorithm: input.signatureAlgorithm,
    enabled: input.enabled ?? true,
  }
  if (input.displayName?.trim()) spec.displayName = input.displayName.trim()
  if (input.secretRef?.trim()) spec.secretRef = input.secretRef.trim()
  if (input.eventFilter && input.eventFilter.length > 0) spec.eventFilter = input.eventFilter
  if (input.targetNote?.trim()) spec.targetNote = input.targetNote.trim()
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'WebhookEndpoint',
    metadata: { name: input.name.trim() },
    spec,
  }
}

export function parseEventFilter(text: string): string[] {
  return [...new Set(text.split(/[\n,]/).map(item => item.trim()).filter(Boolean))]
}

export function formatJSON(raw: string | undefined): string {
  if (!raw || !raw.trim()) return '{}'
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
