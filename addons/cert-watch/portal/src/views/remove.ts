import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { CertWatchAPI } from '../api'

export function askToDelete(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete watched endpoint "${name}"?`,
    message: 'The endpoint and its recorded certificate status are removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function remove(api: CertWatchAPI, name: string, uid?: string): Promise<void> {
  await api.remove(name, uid)
  toast('info', `Watched endpoint ${name} deleted.`)
}
