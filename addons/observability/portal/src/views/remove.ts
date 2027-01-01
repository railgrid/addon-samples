import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { ObservabilityAPI } from '../api'

export function askToDeleteSource(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete telemetry source "${name}"?`,
    message: 'The TelemetrySource and its synced monitor rows are removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeSource(api: ObservabilityAPI, name: string, uid?: string): Promise<void> {
  await api.deleteSource(name, uid)
  toast('info', `Telemetry source ${name} deleted.`)
}

export function askToDeleteSilence(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete silence request "${name}"?`,
    message: 'The SilenceRequest is permanently removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeSilence(api: ObservabilityAPI, name: string, uid?: string): Promise<void> {
  await api.deleteSilence(name, uid)
  toast('info', `Silence request ${name} deleted.`)
}
