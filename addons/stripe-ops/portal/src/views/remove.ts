import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { StripeOpsAPI } from '../api'

export function askToDeleteConnection(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete StripeConnection "${name}"?`,
    message: 'Existing RefundRequests referencing this connection will remain, but new lookups and approvals will fail until it is recreated.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeConnection(api: StripeOpsAPI, name: string, uid?: string): Promise<void> {
  await api.connections.remove(name, uid)
  toast('info', `StripeConnection ${name} deleted.`)
}

export function askToDeleteRefund(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete RefundRequest "${name}"?`,
    message: 'This RefundRequest and its Postgres audit timeline rows will be removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeRefund(api: StripeOpsAPI, name: string, uid?: string): Promise<void> {
  await api.refunds.remove(name, uid)
  toast('info', `RefundRequest ${name} deleted.`)
}
