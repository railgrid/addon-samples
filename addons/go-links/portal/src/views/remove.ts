import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { GoLinksAPI } from '../api'

export function askToDeleteLink(slug: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete go/${slug}?`,
    message: 'This short link and all of its recorded click analytics will be permanently removed from this workspace.',
    confirmLabel: 'Delete link',
    danger: true,
  })
}

export async function removeLink(api: GoLinksAPI, name: string, slug: string, uid?: string): Promise<void> {
  await api.removeLink(name, uid)
  toast('info', `Deleted go/${slug}.`)
}

export function askToDeleteCollection(displayName: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete collection "${displayName}"?`,
    message: 'Links in this collection will remain active and become uncategorized.',
    confirmLabel: 'Delete collection',
    danger: true,
  })
}

export async function removeCollection(api: GoLinksAPI, name: string, displayName: string, uid?: string): Promise<void> {
  await api.removeCollection(name, uid)
  toast('info', `Collection "${displayName}" deleted.`)
}
