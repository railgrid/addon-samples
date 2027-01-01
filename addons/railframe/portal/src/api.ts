// Every request of the add-on's pages, through kcp with the console's fetch
// (ctx.fetch), which authenticates calls as the current workspace user:
//
//   - VideoProjects & RenderJobs: KRM objects in kcp;
//   - Verbs on VideoProjects: seed-scaffold, sync-compositions, capture-frame, capture-frames (NDJSON stream);
//   - Backend endpoints: GET/POST/DELETE .../renders and GET .../thumbnails/<id>;
//   - Backing apps.ai.railgrid.ai Projects: list projects, list/upload public/ assets, fetch files-raw audio.
//
// Nothing here calls global fetch: ctx.fetch handles workspace routing and auth.
import { createKubeClient, kubeResourcePath, type KubeClient, type KubeObject, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  appsProjectsRef,
  renderJobs,
  rendersEndpoint,
  thumbnailsEndpoint,
  videoProjects,
  type AppsProjectSummary,
  type CaptureFrameResult,
  type CaptureStreamEvent,
  type ProjectFileEntry,
  type Render,
  type RenderJob,
  type SeedScaffoldResult,
  type SeedTemplate,
  type SyncCompositionsResult,
  type VideoProject,
} from './addon'
import type { RailframeContext } from './context'

export interface CaptureFrameInput {
  compositionId?: string
  frame: number
  propsJson?: string
  width?: number
  height?: number
  format?: 'png' | 'jpeg'
}

export interface CaptureFramesInput {
  compositionId?: string
  startFrame?: number
  endFrame?: number
  step?: number
  frames?: number[]
  propsJson?: string
  width?: number
  height?: number
  format?: 'png' | 'jpeg'
}

export interface CreateRenderInput {
  videoProject: string
  videoProjectUid?: string
  compositionId: string
  mode: string
  fps: number
  width: number
  height: number
  durationFrames: number
  codec?: string
  fileSizeBytes?: number
  propsJson?: string
  keyframes?: Array<{
    frame: number
    mediaType: string
    imageBase64: string
  }>
}

export interface SetPreviewAccessResult {
  videoProject: string
  projectName: string
  mode: 'public' | 'private'
  previewPrivate: boolean
}

export interface RailframeAPI {
  kube: KubeClient
  list(): Promise<VideoProject[]>
  get(name: string): Promise<VideoProject>
  create(project: VideoProject): Promise<VideoProject>
  remove(name: string, uid?: string): Promise<void>
  watchTarget(name?: string): WatchTarget

  listRenderJobs(): Promise<RenderJob[]>
  createRenderJob(job: RenderJob): Promise<RenderJob>
  removeRenderJob(name: string, uid?: string): Promise<void>
  watchRenderJobsTarget(): WatchTarget

  seedScaffold(name: string, seedTemplate?: SeedTemplate, overwrite?: boolean): Promise<SeedScaffoldResult>
  syncCompositions(name: string): Promise<SyncCompositionsResult>
  setPreviewAccess(name: string, mode: 'public' | 'private'): Promise<SetPreviewAccessResult>
  captureFrame(name: string, input: CaptureFrameInput): Promise<CaptureFrameResult>
  captureFramesStream(
    name: string,
    input: CaptureFramesInput,
    onEvent: (event: CaptureStreamEvent) => void | Promise<void>,
    signal?: AbortSignal,
  ): Promise<{ captured: number }>

  listRenders(videoProject?: string, limit?: number): Promise<{ renders: Render[] }>
  createRender(input: CreateRenderInput): Promise<{ render: Render }>
  deleteRender(id: string): Promise<{ deleted: boolean; id: string }>
  fetchThumbnailBlobUrl(id: string, signal?: AbortSignal): Promise<string>

  listAppsProjects(): Promise<AppsProjectSummary[]>
  listProjectFiles(projectName: string): Promise<ProjectFileEntry[]>
  uploadProjectAsset(projectName: string, fileName: string, base64Content: string, dir?: string): Promise<void>
  fetchProjectRawFile(projectName: string, path: string, signal?: AbortSignal): Promise<ArrayBuffer>
}

interface AppsProjectKubeObject extends KubeObject {
  spec?: { displayName?: string; templateName?: string; template?: string }
  status?: { phase?: string; template?: string }
}

export function railframeAPI(ctx: Pick<RailframeContext, 'fetch' | 'cluster'>): RailframeAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'railframe-portal' })

  const request = async <T>(
    ref: KubeResourceRef,
    method: 'GET' | 'POST' | 'DELETE',
    name?: string,
    query: Record<string, string | undefined> = {},
    body?: unknown,
  ): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value) params.set(key, value)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref, { name }) + (qs ? `?${qs}` : '')
    const init: RequestInit = {
      method,
      headers: {
        Accept: 'application/json',
        ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
      },
      ...(body !== undefined ? { body: JSON.stringify(body) } : {}),
    }
    return endpointResult<T>(await ctx.fetch(path, init))
  }

  const callVerb = async <T>(name: string, verb: string, input: unknown): Promise<T> => {
    const path = kube.verbPath(videoProjects, name, verb)
    const response = await ctx.fetch(path, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(response)
  }

  return {
    kube,
    list: () => kube.listAll<VideoProject>(videoProjects),
    get: name => kube.get<VideoProject>(videoProjects, name),
    create: project => kube.create<VideoProject>(videoProjects, project),
    async remove(name, uid) {
      await kube.delete(videoProjects, name, uid ? { preconditions: { uid } } : {})
    },
    watchTarget: name => ({ cluster: ctx.cluster, ref: videoProjects, ...(name ? { fieldSelector: `metadata.name=${name}` } : {}) }),

    listRenderJobs: () => kube.listAll<RenderJob>(renderJobs),
    createRenderJob: job => kube.create<RenderJob>(renderJobs, job),
    async removeRenderJob(name, uid) {
      await kube.delete(renderJobs, name, uid ? { preconditions: { uid } } : {})
    },
    watchRenderJobsTarget: () => ({ cluster: ctx.cluster, ref: renderJobs }),

    seedScaffold: (name, seedTemplate, overwrite) =>
      callVerb<SeedScaffoldResult>(name, 'seed-scaffold', {
        ...(seedTemplate ? { seedTemplate } : {}),
        ...(overwrite !== undefined ? { overwrite } : {}),
      }),
    syncCompositions: name => callVerb<SyncCompositionsResult>(name, 'sync-compositions', {}),
    setPreviewAccess: (name, mode) => callVerb<SetPreviewAccessResult>(name, 'set-preview-access', { mode }),
    captureFrame: (name, input) => callVerb<CaptureFrameResult>(name, 'capture-frame', input),

    async captureFramesStream(name, input, onEvent, signal) {
      const path = kube.verbPath(videoProjects, name, 'capture-frames')
      const response = await ctx.fetch(path, {
        method: 'POST',
        headers: {
          Accept: 'application/x-ndjson, application/json',
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ input }),
        signal,
      })

      if (!response.ok) {
        await endpointResult<never>(response)
      }

      let captured = 0
      const handleLine = async (line: string) => {
        const trimmed = line.trim()
        if (!trimmed) return
        const event = JSON.parse(trimmed) as CaptureStreamEvent
        if (event.type === 'error') {
          throw new Error(event.error || 'Frame capture failed')
        }
        if (event.type === 'done') {
          captured = event.captured
        } else if (event.type === 'frame') {
          captured = Math.max(captured, event.index + 1)
        }
        await onEvent(event)
      }

      const reader = response.body?.getReader()
      if (!reader) {
        const fullText = await response.text()
        for (const line of fullText.split('\n')) {
          await handleLine(line)
        }
        return { captured }
      }

      const decoder = new TextDecoder()
      let buffer = ''
      try {
        while (true) {
          const { done, value } = await reader.read()
          if (done) break
          buffer += decoder.decode(value, { stream: true })
          let nl = buffer.indexOf('\n')
          while (nl !== -1) {
            const line = buffer.slice(0, nl)
            buffer = buffer.slice(nl + 1)
            await handleLine(line)
            nl = buffer.indexOf('\n')
          }
        }
        buffer += decoder.decode()
        if (buffer.trim()) {
          await handleLine(buffer)
        }
      } finally {
        reader.releaseLock()
      }

      return { captured }
    },

    listRenders: (videoProject, limit) =>
      request<{ renders: Render[] }>(rendersEndpoint, 'GET', undefined, {
        videoProject: videoProject || undefined,
        limit: limit ? String(limit) : undefined,
      }),
    createRender: input => request<{ render: Render }>(rendersEndpoint, 'POST', undefined, {}, { input }),
    deleteRender: id => request<{ deleted: boolean; id: string }>(rendersEndpoint, 'DELETE', id),

    async fetchThumbnailBlobUrl(id, signal) {
      const path = kubeResourcePath(ctx.cluster, thumbnailsEndpoint, { name: id })
      const response = await ctx.fetch(path, {
        method: 'GET',
        headers: { Accept: 'image/*' },
        signal,
      })
      if (!response.ok) {
        const text = await response.text()
        throw new Error(text || `${response.status} ${response.statusText}`.trim())
      }
      const blob = await response.blob()
      return URL.createObjectURL(blob)
    },

    async listAppsProjects() {
      const items = await kube.listAll<AppsProjectKubeObject>(appsProjectsRef)
      return items.map(item => ({
        name: item.metadata.name,
        displayName: item.spec?.displayName,
        template: item.spec?.templateName || item.spec?.template || item.status?.template,
        phase: item.status?.phase,
      }))
    },

    async listProjectFiles(projectName) {
      const path = kube.verbPath(appsProjectsRef, projectName, 'files')
      const response = await ctx.fetch(path, {
        method: 'GET',
        headers: { Accept: 'application/json' },
      })
      const payload = await endpointResult<{ files?: Array<string | ProjectFileEntry> } | Array<string | ProjectFileEntry>>(response)
      const list = Array.isArray(payload) ? payload : payload?.files ?? []
      return list
        .map((entry): ProjectFileEntry | null => {
          if (typeof entry === 'string') return entry ? { path: entry } : null
          const p = entry.path || entry.name || ''
          return p ? { path: p, name: entry.name, size: entry.size } : null
        })
        .filter((entry): entry is ProjectFileEntry => entry !== null)
    },

    async uploadProjectAsset(projectName, fileName, base64Content, dir = 'public') {
      const path = kube.verbPath(appsProjectsRef, projectName, 'files-upload')
      const response = await ctx.fetch(path, {
        method: 'POST',
        headers: {
          Accept: 'application/json',
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          input: {
            dir,
            overwrite: true,
            files: [
              {
                name: fileName,
                content: base64Content,
                encoding: 'base64',
              },
            ],
          },
        }),
      })
      await endpointResult<unknown>(response)
    },

    async fetchProjectRawFile(projectName, filePath, signal) {
      const base = kube.verbPath(appsProjectsRef, projectName, 'files-raw')
      const url = `${base}?path=${encodeURIComponent(filePath)}`
      const response = await ctx.fetch(url, {
        method: 'GET',
        signal,
      })
      if (!response.ok) {
        const text = await response.text()
        throw new Error(text || `${response.status} ${response.statusText}`.trim())
      }
      return response.arrayBuffer()
    },
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Not JSON: status line describes the failure.
  }
  if (!response.ok || body.error) {
    const message = body.error?.message || body.message || `${response.status} ${response.statusText}`.trim()
    throw new Error(message)
  }
  return body.result as T
}

export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  return String(error)
}
