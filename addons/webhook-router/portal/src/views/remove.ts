import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { WebhookRouterAPI } from '../api'

export function askToDelete(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete endpoint "${name}"?`,
    message: 'The WebhookEndpoint and its recorded delivery history in Postgres are removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function remove(api: WebhookRouterAPI, name: string, uid?: string): Promise<void> {
  await api.remove(name, uid)
  toast('info', `WebhookEndpoint ${name} deleted.`)
}
