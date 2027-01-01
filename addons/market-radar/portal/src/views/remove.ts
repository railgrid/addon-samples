import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { MarketRadarAPI } from '../api'

export function askToDelete(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete watch source "${name}"?`,
    message: 'The WatchSource and all discovered radar items owned by it will be removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function remove(api: MarketRadarAPI, name: string, uid?: string): Promise<void> {
  await api.removeSource(name, uid)
  toast('info', `Watch source ${name} deleted.`)
}
