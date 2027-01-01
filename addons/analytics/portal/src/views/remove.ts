import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { AnalyticsAPI } from '../api'

export function askToDeleteSource(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete source "${name}"?`,
    message: 'Insights referencing this source will stop syncing until pointed to another source.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeSource(api: AnalyticsAPI, name: string, uid?: string): Promise<void> {
  await api.removeSource(name, uid)
  toast('info', `Source ${name} deleted.`)
}

export function askToDeleteInsight(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete insight "${name}"?`,
    message: 'The SavedInsight and all of its historical snapshots will be removed from Postgres.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeInsight(api: AnalyticsAPI, name: string, uid?: string): Promise<void> {
  await api.removeInsight(name, uid)
  toast('info', `Insight ${name} deleted.`)
}
