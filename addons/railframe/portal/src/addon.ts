// What this add-on is, for its pages: the API they read and write, and the
// name its custom element is defined under.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'railframe.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

// CRD resources (apis/v1alpha1/types_*.go)
export const videoProjects: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'videoprojects' }
export const renderJobs: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'renderjobs' }

// Backend workspace endpoints (backend.go)
export const rendersEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'renders' }
export const thumbnailsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'thumbnails' }

// Backing apps.ai.railgrid.ai Projects reference
export const appsProjectsRef: KubeResourceRef = {
  group: 'apps.ai.railgrid.ai',
  version: 'v1alpha1',
  resource: 'projects',
}

export const BUILD_NAME = 'railframe'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type SeedTemplate = 'marketing-demo' | 'blank'
export type PreviewAccess = 'public' | 'private'

export interface AudioTrackSummary {
  id?: string
  src: string
  name?: string
  startFrame?: number
  startFrom?: number
  endAt?: number
  durationInFrames?: number
  volumePercent?: number
  playbackRatePct?: number
  loop?: boolean
}

export interface CompositionSummary {
  id: string
  title?: string
  kind?: 'composition' | 'still'
  folder?: string
  fps: number
  width: number
  height: number
  durationInFrames: number
  defaultPropsJson?: string
  sequences?: SequenceMarker[]
  audioTracks?: Array<AudioTrackManifest | AudioTrackSummary>
}

export interface AudioTrackManifest {
  id: string
  src: string
  startFrame: number
  startFrom: number
  endAt?: number
  durationInFrames?: number
  volume: number
  volumeSamples?: number[]
  playbackRate?: number
  loop?: boolean
  name?: string
}

export interface SequenceMarker {
  name?: string
  from: number
  durationInFrames?: number
}

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface VideoProject extends KubeObject {
  spec?: {
    displayName: string
    description?: string
    projectRef?: string
    defaultComposition?: string
    browserInstanceRef?: string
    seedTemplate?: SeedTemplate
    previewAccess?: PreviewAccess
  }
  status?: {
    observedGeneration?: number
    phase?: string
    projectName?: string
    previewURL?: string
    previewPrivate?: boolean
    browserInstance?: string
    scaffoldSeeded?: boolean
    compositions?: CompositionSummary[]
    conditions?: Condition[]
  }
}

export interface AppsProjectSummary {
  name: string
  displayName?: string
  template?: string
  phase?: string
}

export interface ProjectFileEntry {
  path: string
  name?: string
  size?: number
}

export type RenderMode = 'storyboard' | 'mp4-client'

export interface RenderJob extends KubeObject {
  spec?: {
    videoProjectRef: string
    compositionId: string
    mode?: RenderMode
    fps?: number
    width?: number
    height?: number
    startFrame?: number
    endFrame?: number
    propsJson?: string
    keyframeCount?: number
  }
  status?: {
    observedGeneration?: number
    phase?: 'Pending' | 'Capturing' | 'Completed' | 'Failed' | string
    framesCaptured?: number
    totalFrames?: number
    renderId?: string
    error?: string
    conditions?: Condition[]
  }
}

export interface KeyframeSummary {
  id: string
  frame: number
  mediaType: string
  createdAt: string
}

export interface Render {
  id: string
  videoProjectUid: string
  videoProject: string
  compositionId: string
  mode: string
  fps: number
  width: number
  height: number
  durationFrames: number
  codec?: string
  fileSizeBytes?: number
  propsJson?: string
  createdBy?: string
  createdAt: string
  keyframes: KeyframeSummary[]
}

export interface SeedScaffoldResult {
  videoProject: string
  projectName: string
  seedTemplate: string
  filesCount: number
  synced: boolean
}

export interface SyncCompositionsResult {
  videoProject: string
  projectName: string
  browserInstance: string
  activeCompositionId: string
  compositions: CompositionSummary[]
  audioTracks?: AudioTrackManifest[]
  sequences?: SequenceMarker[]
  source?: 'live' | 'static'
}

export interface CaptureFrameResult {
  compositionId: string
  frame: number
  width: number
  height: number
  mediaType: string
  imageBase64: string
}

export type CaptureStreamEvent =
  | {
      type: 'start'
      compositionId: string
      totalFrames: number
      width: number
      height: number
      format: string
      audioTracks?: AudioTrackManifest[]
      sequences?: SequenceMarker[]
    }
  | {
      type: 'frame'
      index: number
      frame: number
      width: number
      height: number
      mediaType: string
      imageBase64: string
    }
  | {
      type: 'audioManifest'
      audioTracks?: AudioTrackManifest[]
      sequences?: SequenceMarker[]
    }
  | {
      type: 'error'
      error: string
      captured: number
    }
  | {
      type: 'done'
      captured: number
    }

const PENDING_VIDEO_PROJECT_REASONS = new Set([
  'Pending',
  'CreatingProject',
  'SeedingScaffold',
  'SyncingScaffold',
  'ProvisioningBrowser',
  'StartingPreview',
  'AuthorizingPreview',
  'Inspecting',
])

export function videoProjectStatus(vp: VideoProject): 'Ready' | 'Pending' | 'Failed' | 'Deleting' {
  if (vp.metadata.deletionTimestamp) return 'Deleting'
  const ready = vp.status?.conditions?.find(c => c.type === 'Ready')
  const current = (vp.status?.observedGeneration ?? 0) >= (vp.metadata.generation ?? 0)
  if (ready?.status === 'True' && current) return 'Ready'
  if (ready?.status === 'False' && ready.reason && PENDING_VIDEO_PROJECT_REASONS.has(ready.reason)) return 'Pending'
  return ready?.status === 'False' ? 'Failed' : 'Pending'
}

export function renderJobStatus(job: RenderJob): 'Ready' | 'Pending' | 'Failed' | 'Deleting' {
  if (job.metadata.deletionTimestamp) return 'Deleting'
  const phase = job.status?.phase
  if (phase === 'Completed') return 'Ready'
  if (phase === 'Failed') return 'Failed'
  const ready = job.status?.conditions?.find(c => c.type === 'Ready')
  if (ready?.status === 'True') return 'Ready'
  if (ready?.status === 'False' && ready.reason !== 'Capturing' && ready.reason !== 'Pending') return 'Failed'
  return 'Pending'
}

export interface NewVideoProjectInput {
  displayName: string
  description?: string
  projectRef?: string
  defaultComposition?: string
  browserInstanceRef?: string
  seedTemplate?: SeedTemplate
  previewAccess?: PreviewAccess
}

export function newVideoProject(name: string, input: NewVideoProjectInput): VideoProject {
  const spec: VideoProject['spec'] = {
    displayName: input.displayName.trim(),
    seedTemplate: input.seedTemplate || 'marketing-demo',
  }
  if (input.description?.trim()) spec.description = input.description.trim()
  if (input.projectRef?.trim()) spec.projectRef = input.projectRef.trim()
  if (input.defaultComposition?.trim()) spec.defaultComposition = input.defaultComposition.trim()
  if (input.browserInstanceRef?.trim()) spec.browserInstanceRef = input.browserInstanceRef.trim()
  if (input.previewAccess) spec.previewAccess = input.previewAccess
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'VideoProject',
    metadata: { name },
    spec,
  }
}

export function normalizeAudioTracks(
  tracks?: Array<Partial<AudioTrackManifest & AudioTrackSummary>>,
): AudioTrackManifest[] {
  if (!tracks?.length) return []
  const out: AudioTrackManifest[] = []
  const seen = new Set<string>()
  for (const t of tracks) {
    if (!t?.src) continue
    const startFrame = t.startFrame ?? 0
    const startFrom = t.startFrom ?? 0
    const key = `${t.src}|${startFrame}|${startFrom}|${t.endAt ?? ''}`
    if (seen.has(key)) continue
    seen.add(key)
    const volume =
      typeof t.volume === 'number'
        ? t.volume
        : typeof t.volumePercent === 'number'
          ? t.volumePercent / 100
          : 1
    const playbackRate =
      typeof t.playbackRate === 'number'
        ? t.playbackRate
        : typeof t.playbackRatePct === 'number' && t.playbackRatePct > 0
          ? t.playbackRatePct / 100
          : 1
    out.push({
      id: t.id || key,
      src: t.src,
      name: t.name,
      startFrame,
      startFrom,
      endAt: t.endAt,
      durationInFrames: t.durationInFrames,
      volume,
      volumeSamples: t.volumeSamples,
      playbackRate,
      loop: t.loop,
    })
  }
  return out
}

export interface NewRenderJobInput {
  videoProjectRef: string
  compositionId: string
  mode?: RenderMode
  fps?: number
  width?: number
  height?: number
  startFrame?: number
  endFrame?: number
  propsJson?: string
  keyframeCount?: number
}

export function newRenderJob(name: string, input: NewRenderJobInput): RenderJob {
  const spec: RenderJob['spec'] = {
    videoProjectRef: input.videoProjectRef,
    compositionId: input.compositionId,
    mode: input.mode ?? 'storyboard',
  }
  if (input.fps && input.fps > 0) spec.fps = input.fps
  if (input.width && input.width > 0) spec.width = input.width
  if (input.height && input.height > 0) spec.height = input.height
  if (input.startFrame !== undefined && input.startFrame >= 0) spec.startFrame = input.startFrame
  if (input.endFrame !== undefined && input.endFrame >= 0) spec.endFrame = input.endFrame
  if (input.propsJson?.trim()) spec.propsJson = input.propsJson.trim()
  if (input.keyframeCount && input.keyframeCount > 0) spec.keyframeCount = input.keyframeCount
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'RenderJob',
    metadata: { name },
    spec,
  }
}

export function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

export function formatDuration(frames: number, fps: number): string {
  if (!fps || fps <= 0 || !frames || frames <= 0) return '0.0s'
  return `${(frames / fps).toFixed(1)}s`
}

export function formatTimecode(frame: number, fps: number): string {
  const safeFps = Math.max(1, Math.round(fps || 30))
  const safeFrame = Math.max(0, Math.round(frame || 0))
  const totalSeconds = Math.floor(safeFrame / safeFps)
  const mins = Math.floor(totalSeconds / 60)
  const secs = totalSeconds % 60
  const remFrames = safeFrame % safeFps
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(mins)}:${pad(secs)}:${pad(remFrames)}`
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
