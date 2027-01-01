import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import type { RailframeAPI } from '../api'

export function askToDelete(label: string, kind: 'video project' | 'render' = 'video project'): Promise<boolean> {
  if (kind === 'render') {
    return confirmDialog({
      title: `Delete render "${label}"?`,
      message: 'The render record and its stored storyboard thumbnails are removed from the workspace database.',
      confirmLabel: 'Delete',
      danger: true,
    })
  }
  return confirmDialog({
    title: `Delete video project "${label}"?`,
    message: 'The VideoProject, its RenderJobs, and its recorded renders/thumbnails are removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
}

export async function removeVideoProject(api: RailframeAPI, name: string, uid?: string): Promise<void> {
  await api.remove(name, uid)
  toast('info', `VideoProject ${name} deleted.`)
}

export async function removeRender(api: RailframeAPI, id: string): Promise<void> {
  await api.deleteRender(id)
  toast('info', 'Render deleted.')
}
