import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { ReleaseGatesAPI } from '../api'

export function askDeleteFreeze(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete freeze window "${name}"?`,
    message: 'This freeze window will stop blocking deployments in this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function deleteFreeze(api: ReleaseGatesAPI, name: string, uid?: string): Promise<void> {
  await api.removeFreeze(name, uid)
  toast('info', `Freeze window ${name} deleted.`)
}

export function askDeleteOverride(name: string): Promise<boolean> {
  return confirmDialog({
    title: `Delete override "${name}"?`,
    message: 'This deploy override record will be removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function deleteOverride(api: ReleaseGatesAPI, name: string, uid?: string): Promise<void> {
  await api.removeOverride(name, uid)
  toast('info', `Override ${name} deleted.`)
}
