import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { OnCallAPI } from '../api'

export function askToDeleteIncident(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete incident "${name}"?`,
    message: 'The incident and its Postgres timeline history will be removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeIncident(api: OnCallAPI, name: string, uid?: string): Promise<void> {
  await api.removeIncident(name, uid)
  toast('info', `Incident ${name} deleted.`)
}

export function askToDeleteConnection(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete connection "${name}"?`,
    message: 'This stops validation and syncing for this provider connection. Existing incidents remain until deleted.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeConnection(api: OnCallAPI, name: string, uid?: string): Promise<void> {
  await api.removeConnection(name, uid)
  toast('info', `Connection ${name} deleted.`)
}
