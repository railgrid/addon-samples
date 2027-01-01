import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { ErrorTriageAPI } from '../api'

export function askToDeleteIssue(name: string, title?: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete error issue "${title || name}"?`,
    message: 'The ErrorIssue and its Postgres triage audit log rows are permanently removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeIssue(api: ErrorTriageAPI, name: string, uid?: string): Promise<void> {
  await api.removeIssue(name, uid)
  toast('info', `ErrorIssue ${name} deleted.`)
}

export function askToDeleteSource(name: string, displayName?: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete source "${displayName || name}"?`,
    message: 'The ErrorSource stops syncing new errors. Existing ErrorIssue objects and their triage logs remain until deleted.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeSource(api: ErrorTriageAPI, name: string, uid?: string): Promise<void> {
  await api.removeSource(name, uid)
  toast('info', `ErrorSource ${name} deleted.`)
}
