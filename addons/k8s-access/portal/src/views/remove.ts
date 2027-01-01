import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { K8sAccessAPI } from '../api'

export function askToDeleteGrant(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete access grant "${name}"?`,
    message: 'If this grant is Active, its edge Kubernetes RBAC binding will be removed before deletion finishes.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeGrant(api: K8sAccessAPI, name: string, uid?: string): Promise<void> {
  await api.removeGrant(name, uid)
  toast('info', `Access grant ${name} deleted.`)
}

export function askToDeletePolicy(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete access policy "${name}"?`,
    message: 'Existing grants referencing this policy will report PolicyNotFound until updated or removed.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removePolicy(api: K8sAccessAPI, name: string, uid?: string): Promise<void> {
  await api.removePolicy(name, uid)
  toast('info', `Access policy ${name} deleted.`)
}
