import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'stripeops.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const stripeConnections: KubeResourceRef = {
  group: GROUP,
  version: VERSION,
  resource: 'stripeconnections',
}

export const refundRequests: KubeResourceRef = {
  group: GROUP,
  version: VERSION,
  resource: 'refundrequests',
}

export const BUILD_NAME = 'stripe-ops'
export const DEFAULT_MAX_REFUND_CENTS = 50000
export const SECRET_OWNER_LABEL = 'railgrid.ai/owner=stripe-ops'

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export type ConnectionMode = 'mock' | 'live'
export type RefundPhase = 'PendingApproval' | 'Issued' | 'Rejected' | 'Failed'
export type RefundReason = 'duplicate' | 'fraudulent' | 'requested_by_customer'

export interface StripeConnection extends KubeObject {
  spec?: {
    displayName?: string
    mode?: ConnectionMode
    secretRef?: string
    maxRefundCents?: number
  }
  status?: {
    accountName?: string
    currency?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface RefundRequest extends KubeObject {
  spec?: {
    connectionRef?: string
    chargeID?: string
    customerEmail?: string
    amountCents?: number
    reason?: RefundReason
    notes?: string
  }
  status?: {
    phase?: RefundPhase
    stripeRefundID?: string
    reviewedBy?: string
    reviewedAt?: string
    lastError?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface RefundAuditEvent {
  id: string
  objectUID: string
  eventType: string
  actor: string
  detail: string
  createdAt: string
}

export interface StripeCustomer {
  id: string
  name: string
  email: string
  currency: string
  created: number
}

export interface StripeSubscription {
  id: string
  customerID: string
  planName: string
  status: string
  amountCents: number
  currency: string
  currentPeriodEndAt: string
}

export interface StripeCharge {
  id: string
  customerID: string
  customerEmail: string
  amountCents: number
  amountRefunded: number
  currency: string
  status: string
  description: string
  createdAt: string
}

export interface CustomerLookupResult {
  mode: string
  accountName: string
  query: string
  customers: StripeCustomer[]
  subscriptions: StripeSubscription[]
  charges: StripeCharge[]
}

export interface ApproveResult {
  stripeRefundID: string
  phase: RefundPhase
  reviewedBy: string
  reviewedAt: string
}

export interface RejectResult {
  phase: RefundPhase
  reviewedBy: string
  reviewedAt: string
  lastError: string
}

export function effectiveMode(conn: StripeConnection): ConnectionMode {
  return conn.spec?.mode === 'live' ? 'live' : 'mock'
}

export function effectiveMaxRefundCents(conn: StripeConnection | undefined): number {
  const cap = conn?.spec?.maxRefundCents ?? 0
  return cap > 0 ? cap : DEFAULT_MAX_REFUND_CENTS
}

export function effectivePhase(req: RefundRequest): RefundPhase {
  return req.status?.phase || 'PendingApproval'
}

export function isWithinPolicyCap(req: RefundRequest, conn: StripeConnection | undefined): boolean {
  const amount = req.spec?.amountCents ?? 0
  return amount > 0 && amount <= effectiveMaxRefundCents(conn)
}

export function connectionStatus(conn: StripeConnection): 'Ready' | 'Not Ready' | 'Pending' | 'Deleting' {
  if (conn.metadata.deletionTimestamp) return 'Deleting'
  const ready = conn.status?.conditions?.find(c => c.type === 'Ready')
  const current = (conn.status?.observedGeneration ?? 0) >= (conn.metadata.generation ?? 0)
  if (!ready || !current) return 'Pending'
  return ready.status === 'True' ? 'Ready' : 'Not Ready'
}

export function statusTone(status: string): 'success' | 'warning' | 'danger' | 'muted' {
  switch (status) {
    case 'Issued':
    case 'Ready':
    case 'active':
    case 'succeeded':
    case 'Within cap':
      return 'success'
    case 'PendingApproval':
    case 'Pending':
    case 'past_due':
      return 'warning'
    case 'Failed':
    case 'Not Ready':
    case 'Deleting':
    case 'Over cap':
      return 'danger'
    case 'Rejected':
    default:
      return 'muted'
  }
}

export function formatCents(cents: number | undefined, currency = 'usd'): string {
  const value = (cents ?? 0) / 100
  const upper = (currency || 'usd').toUpperCase()
  try {
    return new Intl.NumberFormat('en-US', { style: 'currency', currency: upper }).format(value)
  } catch {
    return `$${value.toFixed(2)}`
  }
}

export function reasonLabel(reason: string | undefined): string {
  switch (reason) {
    case 'duplicate':
      return 'Duplicate charge'
    case 'fraudulent':
      return 'Fraudulent'
    case 'requested_by_customer':
      return 'Requested by customer'
    default:
      return reason || 'Unknown'
  }
}

export function auditEventLabel(eventType: string): string {
  switch (eventType) {
    case 'requested':
      return 'Requested'
    case 'approved_and_issued':
      return 'Approved & Issued'
    case 'rejected':
      return 'Rejected'
    case 'failed':
      return 'Failed'
    case 'policy_blocked':
      return 'Blocked by policy'
    default:
      return eventType
  }
}

export function auditEventTone(eventType: string): 'success' | 'warning' | 'danger' | 'muted' {
  switch (eventType) {
    case 'approved_and_issued':
      return 'success'
    case 'requested':
      return 'warning'
    case 'failed':
    case 'policy_blocked':
      return 'danger'
    default:
      return 'muted'
  }
}

export function newStripeConnection(input: {
  name: string
  displayName: string
  mode: ConnectionMode
  secretRef?: string
  maxRefundCents: number
}): StripeConnection {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'StripeConnection',
    metadata: { name: input.name },
    spec: {
      displayName: input.displayName,
      mode: input.mode,
      ...(input.mode === 'live' && input.secretRef ? { secretRef: input.secretRef } : {}),
      maxRefundCents: input.maxRefundCents,
    },
  }
}

export function newMockConnection(name = 'demo-stripe'): StripeConnection {
  return newStripeConnection({
    name,
    displayName: 'Demo Stripe (Mock)',
    mode: 'mock',
    maxRefundCents: DEFAULT_MAX_REFUND_CENTS,
  })
}

export function newRefundRequest(input: {
  name: string
  connectionRef: string
  chargeID: string
  customerEmail: string
  amountCents: number
  reason: RefundReason
  notes?: string
}): RefundRequest {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'RefundRequest',
    metadata: { name: input.name },
    spec: {
      connectionRef: input.connectionRef,
      chargeID: input.chargeID,
      customerEmail: input.customerEmail,
      amountCents: input.amountCents,
      reason: input.reason,
      ...(input.notes ? { notes: input.notes } : {}),
    },
  }
}
