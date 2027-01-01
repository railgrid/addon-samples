import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { FlagsAPI } from '../api'

export function askToDelete(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete flag "${name}"?`,
    message: 'This removes the feature flag and all of its environment rules from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function remove(api: FlagsAPI, name: string, uid?: string): Promise<void> {
  await api.remove(name, uid)
  toast('info', `Flag ${name} deleted.`)
}
