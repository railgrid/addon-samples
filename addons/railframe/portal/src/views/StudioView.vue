<script setup lang="ts">
// Full-bleed deterministic Video Studio scoped to a single VideoProject:
// - 48px Worksuite-matching WorkbenchHeader (← Video projects, divider, icon,
//   project title, compact Composition/Project switcher, calm 32px controls,
//   primary Export CTA, and ⋯ overflow with Project details)
// - Chrome-free edge-to-edge Stage with subtle top-left status & top-right canvas HUD pills
// - Calm transport & direct-manipulation timeline (draggable In/Out handles, clickable Sequences & Audio waveforms)
// - Underline-tab Inspector (Props, Renders, Assets) with single Form/JSON toggle
import { addonTargetHref, followAddonTarget } from '@portal/addons/addonLinks'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import {
  Camera,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Clapperboard,
  Code2,
  Copy,
  Download,
  ExternalLink,
  Film,
  FolderOpen,
  Globe,
  Grid3x3,
  Image as ImageIcon,
  Info,
  Keyboard,
  Layers,
  Lock,
  Maximize2,
  Minimize2,
  MoreHorizontal,
  PanelRightClose,
  PanelRightOpen,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Repeat,
  Scissors,
  Sliders,
  Sparkles,
  Square,
  Trash2,
  Upload,
  Volume2,
  VolumeX,
  X,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  formatBytes,
  formatTimecode,
  newRenderJob,
  normalizeAudioTracks,
  videoProjectStatus,
  type AudioTrackManifest,
  type CompositionSummary,
  type ProjectFileEntry,
  type Render,
  type SequenceMarker,
  type VideoProject,
} from '../addon'
import { errorMessage, type RailframeAPI } from '../api'
import { loadTrackWaveform } from '../audioWaveform'
import WorkbenchHeader from '@portal/portalkit/WorkbenchHeader.vue'
import type { RailframeContext } from '../context'
import {
  exportCompositionToMp4,
  exportStillPng,
  isWebCodecsSupported,
  mergeAudioTracks,
  triggerBlobDownload,
  type ExportMp4Progress,
  type ExportQuality,
} from '../exportMp4'
import { routePath } from '../routes'
import AuthImage from './AuthImage.vue'
import { askToDelete, removeRender } from './remove'

const props = defineProps<{
  api: RailframeAPI
  ctx: RailframeContext
  projectName: string
  focusMode?: boolean
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{
  'update:focusMode': [value: boolean]
}>()

const isFocus = computed(() => Boolean(props.focusMode))

function setFocus(next: boolean) {
  emit('update:focusMode', next)
}

const { items: projects, synced, error: watchError } = useWatchedCollection<VideoProject>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchTarget(),
}))

const selectedProjectName = ref(props.projectName)
const selectedCompositionId = ref('')
const stageMode = ref<'live' | 'capture'>('live')
const currentFrame = ref(0)
const isPlaying = ref(false)
const loopEnabled = ref(true)
const playbackRate = ref('1')
const inFrame = ref<number | null>(null)
const outFrame = ref<number | null>(null)

const viewportZoom = ref<'fit' | '50' | '100'>('fit')
const checkerboard = ref(false)
const showGuides = ref(false)
const audioMuted = ref(false)
const exportQuality = ref<ExportQuality>('standard')
const showShortcuts = ref(false)

const switcherOpen = ref(false)
const moreMenuOpen = ref(false)
const exportMenuOpen = ref(false)

const propsMode = ref<'form' | 'json'>('form')
const propsEditorText = ref('{}')
const appliedPropsJson = ref('')
const propsError = ref('')

const bridgeConnected = ref(false)
const liveBridgeTimedOut = ref(false)
const bridgeSequences = ref<SequenceMarker[]>([])
const bridgeAudioTracks = ref<AudioTrackManifest[]>([])
const bridgeError = ref('')
const iframeReloadNonce = ref(0)
let bridgeTimeoutTimer: number | null = null

const inspectorOpen = ref(true)
const inspectorTab = ref<'props' | 'renders' | 'assets'>('props')

const stageIframeRef = ref<HTMLIFrameElement | null>(null)

const capturedDataUrl = ref<string | null>(null)
const capturedFrameLabel = ref<number | null>(null)
const capturingFrame = ref(false)
const exportingPng = ref(false)
const seeding = ref(false)
const syncing = ref(false)
const togglingPreviewAccess = ref(false)
const savingStoryboard = ref(false)
const actionError = ref('')

const timelineZoom = ref<1 | 2 | 4 | 8>(1)
const timelineScrollRef = ref<HTMLElement | null>(null)
const timelineTrackRef = ref<HTMLElement | null>(null)
const timelineScrubRef = ref<HTMLElement | null>(null)
const scrubbingKind = ref<'playhead' | 'in' | 'out' | null>(null)
const audioWaveforms = ref<Record<string, number[]>>({})
let previewRetryTimers: number[] = []

function clearPreviewRetryTimers() {
  for (const id of previewRetryTimers) window.clearTimeout(id)
  previewRetryTimers = []
}

const exporting = ref(false)
const exportProgress = ref<ExportMp4Progress | null>(null)
const lastExportInfo = ref<{ filename: string; sizeBytes: number; codec: string; framesEncoded: number } | null>(null)
let exportAbort: AbortController | null = null

const renders = ref<Render[]>([])
const rendersLoading = ref(false)
const rendersError = ref('')
const deletingRender = ref<Record<string, boolean>>({})

const publicAssets = ref<ProjectFileEntry[]>([])
const assetsLoading = ref(false)
const assetsError = ref('')
const uploadingAsset = ref(false)

let playTimer: number | null = null
let pingTimer: number | null = null

function closePopovers() {
  switcherOpen.value = false
  moreMenuOpen.value = false
  exportMenuOpen.value = false
}

function togglePopover(which: 'switcher' | 'more' | 'export') {
  const nextSwitcher = which === 'switcher' ? !switcherOpen.value : false
  const nextMore = which === 'more' ? !moreMenuOpen.value : false
  const nextExport = which === 'export' ? !exportMenuOpen.value : false
  switcherOpen.value = nextSwitcher
  moreMenuOpen.value = nextMore
  exportMenuOpen.value = nextExport
}

function handleDocumentPointerDown(event: PointerEvent) {
  const target = event.target as HTMLElement | null
  if (target?.closest('.rf-popover-wrap')) return
  closePopovers()
}

const selectedProject = computed<VideoProject | null>(() => {
  if (!projects.value.length || !selectedProjectName.value) return null
  return projects.value.find(p => p.metadata.name === selectedProjectName.value) ?? null
})

watch(
  () => props.projectName,
  next => {
    if (next && next !== selectedProjectName.value) {
      selectedProjectName.value = next
    }
  },
  { immediate: true },
)

const backingProjectName = computed(
  () =>
    selectedProject.value?.status?.projectName ||
    selectedProject.value?.spec?.projectRef ||
    selectedProject.value?.metadata.name ||
    '',
)

const appStudioTarget = computed(() =>
  backingProjectName.value
    ? { addon: 'agents', path: `projects/${encodeURIComponent(backingProjectName.value)}` }
    : null,
)
const appStudioHref = computed(() =>
  appStudioTarget.value ? addonTargetHref(props.ctx, appStudioTarget.value) : undefined,
)

const readyCondition = computed(() =>
  selectedProject.value?.status?.conditions?.find(c => c.type === 'Ready'),
)

const projectDiagnostic = computed(() => {
  const vp = selectedProject.value
  if (!vp) return null
  const status = videoProjectStatus(vp)
  if (status === 'Ready') return null
  const cond = readyCondition.value
  const browser = vp.status?.browserInstance || vp.spec?.browserInstanceRef || 'pending'
  const msg = cond?.message || `Phase: ${vp.status?.phase || 'Pending'}`
  return {
    status,
    reason: cond?.reason || vp.status?.phase || 'NotReady',
    message: msg,
    browser,
  }
})

const compositions = computed<CompositionSummary[]>(() => selectedProject.value?.status?.compositions ?? [])

const sortedCompositions = computed<CompositionSummary[]>(() =>
  [...compositions.value].sort(
    (a, b) => (a.folder || '').localeCompare(b.folder || '') || (a.title || a.id).localeCompare(b.title || b.id),
  ),
)

const activeComposition = computed<CompositionSummary | null>(() => {
  if (!compositions.value.length) return null
  const found = compositions.value.find(c => c.id === selectedCompositionId.value)
  if (found) return found
  const def = selectedProject.value?.spec?.defaultComposition
  if (def) {
    const match = compositions.value.find(c => c.id === def)
    if (match) return match
  }
  return compositions.value[0] ?? null
})

const isStill = computed(() => activeComposition.value?.kind === 'still' || (activeComposition.value?.durationInFrames ?? 1) <= 1)
const isPreviewPrivate = computed(() => Boolean(selectedProject.value?.status?.previewPrivate))

function mergeSequences(primary?: SequenceMarker[], secondary?: SequenceMarker[]): SequenceMarker[] {
  const out: SequenceMarker[] = []
  const seen = new Set<string>()
  for (const list of [primary, secondary]) {
    if (!list) continue
    for (const seq of list) {
      const key = `${seq.name || ''}:${seq.from}:${seq.durationInFrames ?? ''}`
      if (seen.has(key)) continue
      seen.add(key)
      out.push(seq)
    }
  }
  return out.sort((a, b) => a.from - b.from)
}

watch(
  () => selectedProject.value?.metadata.name,
  () => {
    stopPlayback()
    bridgeConnected.value = false
    selectedCompositionId.value = ''
    currentFrame.value = 0
    inFrame.value = null
    outFrame.value = null
    timelineZoom.value = 1
    capturedDataUrl.value = null
    capturedFrameLabel.value = null
    bridgeSequences.value = []
    bridgeAudioTracks.value = []
    audioWaveforms.value = {}
    bridgeError.value = ''
    actionError.value = ''
    lastExportInfo.value = null
    void loadInspectorRenders()
    void loadPublicAssets()
  },
)

watch(
  () => activeComposition.value?.id,
  () => {
    stopPlayback()
    currentFrame.value = 0
    inFrame.value = null
    outFrame.value = null
    timelineZoom.value = 1
    capturedDataUrl.value = null
    capturedFrameLabel.value = null
    const comp = activeComposition.value
    if (!comp) {
      propsEditorText.value = '{}'
      appliedPropsJson.value = ''
      bridgeSequences.value = []
      bridgeAudioTracks.value = []
      return
    }
    selectedCompositionId.value = comp.id
    const formatted = formatPropsJson(comp.defaultPropsJson)
    propsEditorText.value = formatted
    appliedPropsJson.value = formatted === '{}' ? '' : formatted
    propsError.value = ''
    bridgeSequences.value = comp.sequences ? [...comp.sequences] : []
    bridgeAudioTracks.value = comp.audioTracks ? normalizeAudioTracks(comp.audioTracks) : []
    syncAllToBridge()
  },
  { immediate: true },
)

// Keep persisted VideoProject status sequences & audio tracks visible immediately
// when status updates (e.g. initial reconcile or Sync) even in Capture mode.
watch(
  () => [activeComposition.value?.sequences, activeComposition.value?.audioTracks] as const,
  ([statusSeqs, statusAudio]) => {
    if (statusSeqs?.length) {
      bridgeSequences.value = mergeSequences(bridgeSequences.value, statusSeqs)
    }
    if (statusAudio?.length) {
      bridgeAudioTracks.value = mergeAudioTracks(bridgeAudioTracks.value, normalizeAudioTracks(statusAudio))
    }
  },
  { deep: true },
)

const parsedPropsObj = computed<Record<string, unknown> | null>(() => {
  try {
    const parsed = JSON.parse(propsEditorText.value.trim() || '{}')
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>
    }
    return null
  } catch {
    return null
  }
})

interface SchemaField {
  key: string
  type: 'string' | 'color' | 'number' | 'boolean' | 'json'
  value: unknown
}

const schemaFields = computed<SchemaField[]>(() => {
  const obj = parsedPropsObj.value
  if (!obj) return []
  return Object.entries(obj).map(([key, value]) => {
    if (typeof value === 'boolean') return { key, type: 'boolean', value }
    if (typeof value === 'number') return { key, type: 'number', value }
    if (typeof value === 'string') {
      if (/^#[0-9a-fA-F]{3,8}$/.test(value.trim()) || /color/i.test(key)) {
        return { key, type: 'color', value }
      }
      return { key, type: 'string', value }
    }
    return { key, type: 'json', value }
  })
})

function updateSchemaField(key: string, nextValue: unknown) {
  const base = parsedPropsObj.value ?? {}
  const updated = { ...base, [key]: nextValue }
  const text = JSON.stringify(updated, null, 2)
  propsEditorText.value = text
  appliedPropsJson.value = text
  propsError.value = ''
  postBridge({ type: 'railframe:setProps', props: updated })
}

function formatPropsJson(raw?: string): string {
  if (!raw?.trim()) return '{}'
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

function compactPropsJson(raw?: string): string | undefined {
  const trimmed = raw?.trim()
  if (!trimmed) return undefined
  try {
    const parsed = JSON.parse(trimmed)
    return parsed && typeof parsed === 'object' ? JSON.stringify(parsed) : undefined
  } catch {
    return trimmed
  }
}

const maxFrame = computed(() => Math.max(0, (activeComposition.value?.durationInFrames ?? 1) - 1))
const effectiveInFrame = computed(() => (inFrame.value === null ? 0 : Math.max(0, Math.min(inFrame.value, maxFrame.value))))
const effectiveOutFrame = computed(() => (outFrame.value === null ? maxFrame.value : Math.max(effectiveInFrame.value, Math.min(outFrame.value, maxFrame.value))))
const hasCustomRange = computed(() => inFrame.value !== null || outFrame.value !== null)
const formattedTimecode = computed(() => formatTimecode(currentFrame.value, activeComposition.value?.fps || 30))

const iframeSrc = computed(() => {
  const baseUrl = selectedProject.value?.status?.previewURL?.trim()
  if (!baseUrl) return ''
  const sep = baseUrl.includes('?') ? '&' : '/?'
  const params = new URLSearchParams({ embed: '1' })
  if (iframeReloadNonce.value > 0) {
    params.set('_r', String(iframeReloadNonce.value))
  }
  return `${baseUrl.replace(/\/$/, '')}${sep}${params.toString()}`
})

function postBridge(message: Record<string, unknown>) {
  stageIframeRef.value?.contentWindow?.postMessage({ protocol: 'railframe/v1', ...message }, '*')
}

function syncAllToBridge() {
  if (!bridgeConnected.value) return
  const comp = activeComposition.value
  if (comp) {
    postBridge({
      type: 'railframe:setComposition',
      id: comp.id,
      props: parsedPropsObj.value ?? undefined,
    })
  }
  postBridge({ type: 'railframe:setLoop', loop: loopEnabled.value })
  postBridge({
    type: 'railframe:setRange',
    inFrame: inFrame.value,
    outFrame: outFrame.value,
  })
  postBridge({ type: 'railframe:setAudio', muted: audioMuted.value, volume: 1 })
  postBridge({
    type: 'railframe:setViewport',
    zoom: viewportZoom.value,
    checkerboard: checkerboard.value,
    guides: showGuides.value,
  })
  postBridge({ type: 'railframe:setPlaybackRate', rate: Number(playbackRate.value) || 1 })
  postBridge({ type: 'railframe:seek', frame: currentFrame.value })
}

function handleBridgeMessage(event: MessageEvent) {
  const iframeWin = stageIframeRef.value?.contentWindow
  if (!iframeWin || event.source !== iframeWin) return
  const previewUrl = selectedProject.value?.status?.previewURL?.trim()
  if (previewUrl) {
    try {
      const expectedOrigin = new URL(previewUrl).origin
      if (event.origin !== expectedOrigin) return
    } catch {
      return
    }
  }
  const data = event.data
  if (!data || typeof data !== 'object' || data.protocol !== 'railframe/v1') return

  if (data.type === 'railframe:ready') {
    const firstConnect = !bridgeConnected.value
    bridgeConnected.value = true
    liveBridgeTimedOut.value = false
    if (bridgeTimeoutTimer !== null) {
      window.clearTimeout(bridgeTimeoutTimer)
      bridgeTimeoutTimer = null
    }
    clearPreviewRetryTimers()
    bridgeError.value = ''
    if (Array.isArray(data.sequences)) {
      bridgeSequences.value = mergeSequences(activeComposition.value?.sequences, data.sequences)
    }
    if (Array.isArray(data.audioTracks)) {
      const statusTracks = normalizeAudioTracks(activeComposition.value?.audioTracks)
      bridgeAudioTracks.value = mergeAudioTracks(data.audioTracks, statusTracks)
    }
    if (firstConnect) {
      syncAllToBridge()
    }
  } else if (data.type === 'railframe:frame' && typeof data.frame === 'number') {
    currentFrame.value = Math.max(0, Math.min(Math.round(data.frame), maxFrame.value))
  } else if (data.type === 'railframe:error' && typeof data.message === 'string') {
    bridgeError.value = data.message
  }
}

function handleKeyDown(event: KeyboardEvent) {
  const target = event.target as HTMLElement | null
  if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT' || target.isContentEditable)) {
    return
  }
  if (event.key === 'Escape') {
    if (switcherOpen.value || moreMenuOpen.value || exportMenuOpen.value) {
      event.preventDefault()
      closePopovers()
      return
    }
    if (showShortcuts.value) {
      event.preventDefault()
      showShortcuts.value = false
      return
    }
    if (isFocus.value) {
      event.preventDefault()
      setFocus(false)
      return
    }
  }
  if (event.key === '?' && !event.metaKey && !event.ctrlKey && !event.altKey) {
    event.preventDefault()
    showShortcuts.value = !showShortcuts.value
    return
  }
  if (event.key.toLowerCase() === 'f' && !event.metaKey && !event.ctrlKey && !event.altKey) {
    event.preventDefault()
    closePopovers()
    setFocus(!isFocus.value)
    return
  }
  if (!activeComposition.value) return
  if (event.code === 'Space') {
    event.preventDefault()
    togglePlay()
  } else if (event.key === 'ArrowLeft') {
    event.preventDefault()
    stepFrame(event.shiftKey ? -10 : -1)
  } else if (event.key === 'ArrowRight') {
    event.preventDefault()
    stepFrame(event.shiftKey ? 10 : 1)
  } else if (event.key === 'Home') {
    event.preventDefault()
    seekTo(effectiveInFrame.value)
  } else if (event.key === 'End') {
    event.preventDefault()
    seekTo(effectiveOutFrame.value)
  } else if (event.key.toLowerCase() === 'i') {
    setInMarker()
  } else if (event.key.toLowerCase() === 'o') {
    setOutMarker()
  } else if (event.key.toLowerCase() === 'l') {
    toggleLoop()
  } else if (event.key.toLowerCase() === 'm') {
    toggleMute()
  }
}

onMounted(() => {
  window.addEventListener('message', handleBridgeMessage)
  window.addEventListener('keydown', handleKeyDown)
  document.addEventListener('pointerdown', handleDocumentPointerDown)
  pingTimer = window.setInterval(() => {
    if (!bridgeConnected.value && stageMode.value === 'live' && iframeSrc.value) {
      postBridge({ type: 'railframe:ping' })
    }
  }, 1500)
})

onBeforeUnmount(() => {
  window.removeEventListener('message', handleBridgeMessage)
  window.removeEventListener('keydown', handleKeyDown)
  document.removeEventListener('pointerdown', handleDocumentPointerDown)
  if (pingTimer !== null) window.clearInterval(pingTimer)
  if (bridgeTimeoutTimer !== null) window.clearTimeout(bridgeTimeoutTimer)
  clearPreviewRetryTimers()
  stopPlayback()
  exportAbort?.abort()
})

watch(
  [iframeSrc, stageMode, bridgeConnected],
  ([src, mode, connected]) => {
    if (bridgeTimeoutTimer !== null) {
      window.clearTimeout(bridgeTimeoutTimer)
      bridgeTimeoutTimer = null
    }
    liveBridgeTimedOut.value = false
    if (mode === 'live' && src && !connected) {
      bridgeTimeoutTimer = window.setTimeout(() => {
        if (!bridgeConnected.value && stageMode.value === 'live' && iframeSrc.value) {
          liveBridgeTimedOut.value = true
        }
      }, 6000)
    }
  },
  { immediate: true },
)

watch([viewportZoom, checkerboard, showGuides], () => {
  postBridge({
    type: 'railframe:setViewport',
    zoom: viewportZoom.value,
    checkerboard: checkerboard.value,
    guides: showGuides.value,
  })
})

watch(audioMuted, muted => {
  postBridge({ type: 'railframe:setAudio', muted, volume: 1 })
})

watch(loopEnabled, loop => {
  postBridge({ type: 'railframe:setLoop', loop })
})

watch([inFrame, outFrame], () => {
  postBridge({
    type: 'railframe:setRange',
    inFrame: inFrame.value,
    outFrame: outFrame.value,
  })
})

watch(playbackRate, () => {
  postBridge({ type: 'railframe:setPlaybackRate', rate: Number(playbackRate.value) || 1 })
  if (isPlaying.value && !bridgeConnected.value) startPlaybackTimer()
})

async function loadInspectorRenders() {
  const name = selectedProject.value?.metadata.name
  if (!name) {
    renders.value = []
    return
  }
  rendersLoading.value = true
  rendersError.value = ''
  try {
    const res = await props.api.listRenders(name)
    renders.value = res.renders ?? []
  } catch (e) {
    rendersError.value = errorMessage(e)
  } finally {
    rendersLoading.value = false
  }
}

async function loadPublicAssets() {
  const projName = backingProjectName.value
  if (!projName) {
    publicAssets.value = []
    return
  }
  assetsLoading.value = true
  assetsError.value = ''
  try {
    const res = await props.api.listProjectFiles(projName)
    publicAssets.value = res.filter(file => file.path.startsWith('public/'))
  } catch (e) {
    assetsError.value = errorMessage(e)
  } finally {
    assetsLoading.value = false
  }
}

function selectProject(name: string) {
  selectedProjectName.value = name
  props.go(routePath({ page: 'studio', name }), undefined, { replace: true })
}

function selectComposition(id: string) {
  selectedCompositionId.value = id
  switcherOpen.value = false
}

function cycleViewportZoom() {
  viewportZoom.value = viewportZoom.value === 'fit' ? '50' : viewportZoom.value === '50' ? '100' : 'fit'
}

function cyclePlaybackRate() {
  playbackRate.value = playbackRate.value === '1' ? '2' : playbackRate.value === '2' ? '0.5' : '1'
}

function toggleStageMode() {
  if (stageMode.value === 'live') {
    void runCaptureFrame()
  } else {
    stageMode.value = 'live'
  }
}

function seekTo(frame: number) {
  const clamped = Math.max(0, Math.min(Math.round(frame), maxFrame.value))
  currentFrame.value = clamped
  if (stageMode.value === 'live') {
    postBridge({ type: 'railframe:seek', frame: clamped })
  }
}

function setInMarker() {
  inFrame.value = currentFrame.value
  if (outFrame.value !== null && outFrame.value < currentFrame.value) {
    outFrame.value = currentFrame.value
  }
}

function setOutMarker() {
  outFrame.value = currentFrame.value
  if (inFrame.value !== null && inFrame.value > currentFrame.value) {
    inFrame.value = currentFrame.value
  }
}

function clearRange() {
  inFrame.value = null
  outFrame.value = null
}

function toggleLoop() {
  loopEnabled.value = !loopEnabled.value
}

function toggleMute() {
  audioMuted.value = !audioMuted.value
}

function startPlaybackTimer() {
  if (playTimer !== null) {
    window.clearInterval(playTimer)
    playTimer = null
  }
  if (!activeComposition.value || isStill.value) return
  const fps = Math.max(1, activeComposition.value.fps || 30)
  const rate = Math.max(0.25, Math.min(4, Number(playbackRate.value) || 1))
  playTimer = window.setInterval(() => {
    if (bridgeConnected.value) return
    const endB = effectiveOutFrame.value
    const startB = effectiveInFrame.value
    if (currentFrame.value + 1 > endB) {
      if (loopEnabled.value) currentFrame.value = startB
      else stopPlayback()
    } else if (currentFrame.value < startB) {
      currentFrame.value = startB
    } else {
      currentFrame.value += 1
    }
  }, Math.max(12, Math.round(1000 / (fps * rate))))
}

function stopPlayback() {
  isPlaying.value = false
  if (playTimer !== null) {
    window.clearInterval(playTimer)
    playTimer = null
  }
  postBridge({ type: 'railframe:pause' })
}

function togglePlay() {
  if (!activeComposition.value || isStill.value) return
  if (isPlaying.value) {
    stopPlayback()
    return
  }
  if (stageMode.value !== 'live') stageMode.value = 'live'
  if (currentFrame.value < effectiveInFrame.value || currentFrame.value >= effectiveOutFrame.value) {
    currentFrame.value = effectiveInFrame.value
  }
  isPlaying.value = true
  postBridge({ type: 'railframe:setPlaybackRate', rate: Number(playbackRate.value) || 1 })
  postBridge({ type: 'railframe:seek', frame: currentFrame.value })
  postBridge({ type: 'railframe:play' })
  if (!bridgeConnected.value) startPlaybackTimer()
}

function stepFrame(delta: number) {
  stopPlayback()
  seekTo(currentFrame.value + delta)
}

function onIframeLoad() {
  postBridge({ type: 'railframe:ping' })
}

function reloadPreviewIframe() {
  bridgeConnected.value = false
  bridgeError.value = ''
  iframeReloadNonce.value += 1
}

function applyProps() {
  propsError.value = ''
  const trimmed = propsEditorText.value.trim()
  if (!trimmed) {
    appliedPropsJson.value = ''
    postBridge({ type: 'railframe:setProps', props: null })
    toast('ok', 'Cleared props override.')
    return
  }
  try {
    const parsed = JSON.parse(trimmed)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      propsError.value = 'Props JSON must be an object (e.g. {"headline": "Hello"}).'
      return
    }
    const pretty = JSON.stringify(parsed, null, 2)
    propsEditorText.value = pretty
    appliedPropsJson.value = pretty
    postBridge({ type: 'railframe:setProps', props: parsed })
    if (stageMode.value === 'capture') void runCaptureFrame()
    toast('ok', 'Applied props to preview.')
  } catch (e) {
    propsError.value = errorMessage(e)
  }
}

async function runSeedScaffold() {
  if (!selectedProject.value) return
  closePopovers()
  actionError.value = ''
  seeding.value = true
  try {
    const res = await props.api.seedScaffold(selectedProject.value.metadata.name, selectedProject.value.spec?.seedTemplate)
    toast('ok', `Seeded ${res.filesCount} files into ${res.projectName}.`)
    reloadPreviewIframe()
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    seeding.value = false
  }
}

async function runSyncCompositions() {
  if (!selectedProject.value) return
  closePopovers()
  actionError.value = ''
  syncing.value = true
  try {
    const res = await props.api.syncCompositions(selectedProject.value.metadata.name)
    if (res.audioTracks) bridgeAudioTracks.value = mergeAudioTracks(bridgeAudioTracks.value, res.audioTracks)
    if (res.sequences) bridgeSequences.value = mergeSequences(bridgeSequences.value, res.sequences)
    toast('ok', `Synced ${res.compositions.length} item(s) (${res.source || 'live'}).`)
    if (bridgeConnected.value) syncAllToBridge()
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    syncing.value = false
  }
}

async function togglePreviewAccess(forcedMode?: 'public' | 'private') {
  if (!selectedProject.value || togglingPreviewAccess.value) return
  closePopovers()
  const nextMode: 'public' | 'private' = forcedMode ?? (isPreviewPrivate.value ? 'public' : 'private')
  clearPreviewRetryTimers()
  actionError.value = ''
  togglingPreviewAccess.value = true
  try {
    const res = await props.api.setPreviewAccess(selectedProject.value.metadata.name, nextMode)
    liveBridgeTimedOut.value = false
    if (res.mode === 'public') {
      toast('ok', 'Public dev preview enabled — waiting for preview access to update…')
      previewRetryTimers.push(
        window.setTimeout(() => {
          if (stageMode.value === 'live') reloadPreviewIframe()
        }, 2500),
        window.setTimeout(() => {
          if (!bridgeConnected.value && stageMode.value === 'live') reloadPreviewIframe()
        }, 7000),
      )
    } else {
      toast('ok', 'Dev preview restricted to private sessions.')
      previewRetryTimers.push(
        window.setTimeout(() => {
          if (stageMode.value === 'live') reloadPreviewIframe()
        }, 1500),
      )
    }
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    togglingPreviewAccess.value = false
  }
}

async function runCaptureFrame() {
  if (!selectedProject.value || !activeComposition.value) return
  closePopovers()
  stopPlayback()
  actionError.value = ''
  capturingFrame.value = true
  stageMode.value = 'capture'
  try {
    const res = await props.api.captureFrame(selectedProject.value.metadata.name, {
      compositionId: activeComposition.value.id,
      frame: currentFrame.value,
      propsJson: compactPropsJson(appliedPropsJson.value),
      format: 'png',
    })
    capturedDataUrl.value = `data:${res.mediaType};base64,${res.imageBase64}`
    capturedFrameLabel.value = res.frame
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    capturingFrame.value = false
  }
}

async function runExportPng() {
  if (!selectedProject.value || !activeComposition.value) return
  closePopovers()
  stopPlayback()
  actionError.value = ''
  exportingPng.value = true
  try {
    const res = await exportStillPng({
      api: props.api,
      videoProjectName: selectedProject.value.metadata.name,
      composition: activeComposition.value,
      frame: currentFrame.value,
      propsJson: compactPropsJson(appliedPropsJson.value),
    })
    toast('ok', `Exported ${res.filename} (${formatBytes(res.sizeBytes)}).`)
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    exportingPng.value = false
  }
}

async function runExportMp4() {
  if (!selectedProject.value || !activeComposition.value) return
  closePopovers()
  stopPlayback()
  actionError.value = ''
  exporting.value = true
  exportProgress.value = null
  lastExportInfo.value = null
  exportAbort = new AbortController()

  try {
    const result = await exportCompositionToMp4({
      api: props.api,
      videoProject: selectedProject.value,
      composition: activeComposition.value,
      audioTracks: bridgeAudioTracks.value,
      startFrame: hasCustomRange.value ? effectiveInFrame.value : 0,
      endFrame: hasCustomRange.value ? effectiveOutFrame.value : maxFrame.value,
      quality: exportQuality.value,
      propsJson: compactPropsJson(appliedPropsJson.value),
      onProgress: p => {
        exportProgress.value = p
      },
      signal: exportAbort.signal,
    })
    triggerBlobDownload(result.blob, result.filename)
    lastExportInfo.value = {
      filename: result.filename,
      sizeBytes: result.sizeBytes,
      codec: result.codec,
      framesEncoded: result.framesEncoded,
    }
    toast('ok', `Exported ${result.filename} (${formatBytes(result.sizeBytes)}).`)
    void loadInspectorRenders()
  } catch (e) {
    if ((e as Error)?.name === 'AbortError') {
      toast('info', 'MP4 export cancelled.')
    } else {
      actionError.value = errorMessage(e)
    }
  } finally {
    exporting.value = false
    exportAbort = null
  }
}

function cancelExportMp4() {
  exportAbort?.abort()
}

async function runSaveStoryboard() {
  if (!selectedProject.value || !activeComposition.value) return
  closePopovers()
  actionError.value = ''
  savingStoryboard.value = true
  try {
    const jobName = `${selectedProject.value.metadata.name}-${activeComposition.value.id}-${Date.now().toString(36)}`
      .toLowerCase()
      .replace(/[^a-z0-9-]+/g, '-')
      .slice(0, 63)
      .replace(/-+$/, '')
    await props.api.createRenderJob(
      newRenderJob(jobName, {
        videoProjectRef: selectedProject.value.metadata.name,
        compositionId: activeComposition.value.id,
        mode: 'storyboard',
        keyframeCount: isStill.value ? 1 : 6,
        startFrame: hasCustomRange.value ? effectiveInFrame.value : 0,
        endFrame: hasCustomRange.value ? effectiveOutFrame.value : maxFrame.value,
        propsJson: compactPropsJson(appliedPropsJson.value),
      }),
    )
    toast('ok', `Queued storyboard RenderJob "${jobName}".`)
    window.setTimeout(() => void loadInspectorRenders(), 2500)
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    savingStoryboard.value = false
  }
}

async function deleteSavedRender(r: Render) {
  if (!(await askToDelete(`${r.compositionId} (${r.mode})`, 'render'))) return
  deletingRender.value = { ...deletingRender.value, [r.id]: true }
  try {
    await removeRender(props.api, r.id)
    renders.value = renders.value.filter(item => item.id !== r.id)
  } catch (e) {
    rendersError.value = errorMessage(e)
  } finally {
    const next = { ...deletingRender.value }
    delete next[r.id]
    deletingRender.value = next
  }
}

function fileToBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const result = String(reader.result || '')
      const comma = result.indexOf(',')
      resolve(comma >= 0 ? result.slice(comma + 1) : result)
    }
    reader.onerror = () => reject(reader.error || new Error('Failed to read file'))
    reader.readAsDataURL(file)
  })
}

async function handleAssetFileSelected(event: Event) {
  const input = event.target as HTMLInputElement
  const files = input.files
  if (!files?.length || !backingProjectName.value) return
  uploadingAsset.value = true
  assetsError.value = ''
  try {
    for (const file of Array.from(files)) {
      const b64 = await fileToBase64(file)
      await props.api.uploadProjectAsset(backingProjectName.value, file.name, b64, 'public')
      toast('ok', `Uploaded public/${file.name} to ${backingProjectName.value}.`)
    }
    await loadPublicAssets()
  } catch (e) {
    assetsError.value = errorMessage(e)
  } finally {
    uploadingAsset.value = false
    input.value = ''
  }
}

function assetSnippet(path: string): string {
  const rel = path.replace(/^public\//, '')
  if (/\.(mp3|wav|ogg|aac|m4a)$/i.test(rel)) return `<Audio src={staticFile(${JSON.stringify(rel)})} />`
  if (/\.(mp4|webm|mov)$/i.test(rel)) return `<OffthreadVideo src={staticFile(${JSON.stringify(rel)})} muted />`
  if (/\.(png|jpe?g|webp|gif|svg)$/i.test(rel)) return `<Img src={staticFile(${JSON.stringify(rel)})} />`
  return `staticFile(${JSON.stringify(rel)})`
}

async function copyAssetSnippet(path: string) {
  const snippet = assetSnippet(path)
  try {
    await navigator.clipboard.writeText(snippet)
    toast('ok', `Copied ${snippet}`)
  } catch {
    toast('info', snippet)
  }
}

const rulerTicks = computed(() => {
  const total = Math.max(1, activeComposition.value?.durationInFrames || 1)
  const fps = Math.max(1, activeComposition.value?.fps || 30)
  const targetTicks = Math.max(6, 6 * timelineZoom.value)
  const rawStep = Math.max(1, Math.ceil(total / targetTicks))
  const step =
    rawStep > 30
      ? Math.ceil(rawStep / 15) * 15
      : rawStep > 10
        ? Math.ceil(rawStep / 10) * 10
        : rawStep > 5
          ? Math.ceil(rawStep / 5) * 5
          : rawStep
  const ticks: Array<{ frame: number; pct: number; label: string }> = []
  for (let f = 0; f < total; f += step) {
    ticks.push({ frame: f, pct: (f / Math.max(1, total - 1)) * 100, label: `${f}f (${(f / fps).toFixed(1)}s)` })
  }
  return ticks
})

const sequenceBars = computed(() => {
  const total = activeComposition.value?.durationInFrames ?? 0
  if (total <= 0) return []
  return bridgeSequences.value.map((seq, idx) => {
    const start = Math.max(0, Math.min(seq.from, total))
    const dur = Math.max(1, Math.min(seq.durationInFrames ?? total - start, total - start))
    return {
      key: `${seq.name || 'seq'}-${start}-${idx}`,
      label: seq.name || `Sequence ${idx + 1}`,
      from: start,
      durationInFrames: dur,
      leftPct: (start / total) * 100,
      widthPct: Math.max(2, (dur / total) * 100),
    }
  })
})

const audioBars = computed(() => {
  const total = activeComposition.value?.durationInFrames ?? 0
  if (total <= 0) return []
  return bridgeAudioTracks.value.map((track, idx) => {
    const start = Math.max(0, Math.min(track.startFrame ?? 0, total))
    const dur = Math.max(1, Math.min(track.durationInFrames ?? total - start, total - start))
    const label = track.name || track.src.split('/').pop() || `Audio ${idx + 1}`
    return {
      key: `${track.id || track.src}-${idx}`,
      track,
      label,
      from: start,
      durationInFrames: dur,
      leftPct: (start / total) * 100,
      widthPct: Math.max(2, (dur / total) * 100),
    }
  })
})

watch(
  [audioBars, backingProjectName, () => activeComposition.value?.fps, () => activeComposition.value?.durationInFrames],
  async ([bars, projName, fps, compDuration]) => {
    if (!projName || !bars.length) return
    for (const bar of bars) {
      if (audioWaveforms.value[bar.key]?.length) continue
      const peaks = await loadTrackWaveform({
        api: props.api,
        projectName: projName,
        track: bar.track,
        fps: fps || 30,
        compDurationFrames: compDuration || 1,
        buckets: 96,
      })
      if (peaks.length) {
        audioWaveforms.value = { ...audioWaveforms.value, [bar.key]: peaks }
      }
    }
  },
  { immediate: true },
)

const ZOOM_STEPS: Array<1 | 2 | 4 | 8> = [1, 2, 4, 8]

function cycleTimelineZoom() {
  const idx = ZOOM_STEPS.indexOf(timelineZoom.value)
  timelineZoom.value = ZOOM_STEPS[(idx + 1) % ZOOM_STEPS.length]
}

function zoomTimelineIn() {
  const idx = ZOOM_STEPS.indexOf(timelineZoom.value)
  if (idx >= 0 && idx < ZOOM_STEPS.length - 1) {
    timelineZoom.value = ZOOM_STEPS[idx + 1]
  }
}

function zoomTimelineOut() {
  const idx = ZOOM_STEPS.indexOf(timelineZoom.value)
  if (idx > 0) {
    timelineZoom.value = ZOOM_STEPS[idx - 1]
  }
}

function frameFromPointerEvent(event: PointerEvent): number {
  const el = timelineScrubRef.value ?? timelineTrackRef.value
  if (!el) return currentFrame.value
  const rect = el.getBoundingClientRect()
  const ratio = Math.max(0, Math.min(1, (event.clientX - rect.left) / Math.max(1, rect.width)))
  return Math.round(ratio * maxFrame.value)
}

function applyDragFrame(kind: 'playhead' | 'in' | 'out', frame: number) {
  if (kind === 'playhead') {
    seekTo(frame)
    return
  }
  if (kind === 'in') {
    const outBound = outFrame.value ?? maxFrame.value
    inFrame.value = Math.max(0, Math.min(frame, outBound))
    seekTo(inFrame.value)
    return
  }
  const inBound = inFrame.value ?? 0
  outFrame.value = Math.min(maxFrame.value, Math.max(frame, inBound))
  seekTo(outFrame.value)
}

function onTimelinePointerDown(event: PointerEvent) {
  if (event.button !== 0 || isStill.value) return
  stopPlayback()
  scrubbingKind.value = 'playhead'
  ;(event.currentTarget as HTMLElement | null)?.setPointerCapture?.(event.pointerId)
  applyDragFrame('playhead', frameFromPointerEvent(event))
}

function onRangeHandlePointerDown(which: 'in' | 'out', event: PointerEvent) {
  if (event.button !== 0 || isStill.value) return
  event.stopPropagation()
  stopPlayback()
  scrubbingKind.value = which
  ;(event.currentTarget as HTMLElement | null)?.setPointerCapture?.(event.pointerId)
  applyDragFrame(which, frameFromPointerEvent(event))
}

function onTimelinePointerMove(event: PointerEvent) {
  if (!scrubbingKind.value) return
  applyDragFrame(scrubbingKind.value, frameFromPointerEvent(event))
}

function onTimelinePointerUp(event: PointerEvent) {
  if (!scrubbingKind.value) return
  scrubbingKind.value = null
  ;(event.currentTarget as HTMLElement | null)?.releasePointerCapture?.(event.pointerId)
}

function onTimelineWheel(event: WheelEvent) {
  if (!event.ctrlKey && !event.metaKey) return
  event.preventDefault()
  if (event.deltaY < 0) zoomTimelineIn()
  else if (event.deltaY > 0) zoomTimelineOut()
}

watch(currentFrame, () => {
  if (timelineZoom.value <= 1) return
  const scroller = timelineScrollRef.value
  const track = timelineTrackRef.value
  if (!scroller || !track || maxFrame.value <= 0) return
  const innerWidth = Math.max(1, track.clientWidth - 52)
  const playheadX = 46 + (currentFrame.value / maxFrame.value) * innerWidth
  const left = scroller.scrollLeft
  const right = left + scroller.clientWidth
  const margin = 36
  if (playheadX < left + margin) {
    scroller.scrollLeft = Math.max(0, playheadX - margin)
  } else if (playheadX > right - margin) {
    scroller.scrollLeft = Math.max(0, playheadX - scroller.clientWidth + margin)
  }
})

const workAreaStyle = computed(() => {
  const total = Math.max(1, maxFrame.value || 1)
  const left = (effectiveInFrame.value / total) * 100
  const width = Math.max(1, ((effectiveOutFrame.value - effectiveInFrame.value) / total) * 100)
  return { left: `${left}%`, width: `${width}%` }
})

const playheadPct = computed(() => (maxFrame.value <= 0 ? 0 : (currentFrame.value / maxFrame.value) * 100))

const exportPercent = computed(() => {
  const p = exportProgress.value
  if (!p || !p.total) return 0
  return Math.min(100, Math.round((p.captured / p.total) * 100))
})

const webCodecsReady = computed(() => isWebCodecsSupported())
const projectStatus = computed(() => (selectedProject.value ? videoProjectStatus(selectedProject.value) : 'Pending'))
</script>

<template>
  <div class="rf-studio-shell">
    <WorkbenchHeader
      :title="selectedProject?.spec?.displayName || selectedProject?.metadata.name || projectName"
      back-label="Video projects"
      :back-href="href('videoprojects')"
      :focus-mode="isFocus"
      mobile-nav="auto"
      dock-subject="video project"
      aria-label="Railframe Studio navigation"
      @back="go('videoprojects')"
    >
      <template #kind-icon>
        <Clapperboard :size="16" :stroke-width="1.75" />
      </template>

      <template #status>
        <span
          v-if="selectedProject"
          class="rf-status-dot"
          :class="`is-${projectStatus.toLowerCase()}`"
          :title="projectStatus"
          aria-hidden="true"
        />
        <span
          v-if="selectedProject && projectStatus !== 'Ready'"
          class="k-badge"
        >
          {{ projectStatus }}
        </span>
      </template>

      <template v-if="selectedProject" #title-suffix>
        <span class="rf-wb-header__sep" aria-hidden="true">/</span>
        <div class="rf-popover-wrap">
          <button
            type="button"
            class="rf-switcher-pill"
            :aria-expanded="switcherOpen"
            aria-haspopup="menu"
            title="Switch composition or video project"
            @click="togglePopover('switcher')"
          >
            <span class="rf-switcher-pill__comp">
              {{ activeComposition ? activeComposition.title || activeComposition.id : 'No composition' }}
            </span>
            <ChevronDown :size="13" aria-hidden="true" />
          </button>

          <div v-if="switcherOpen" class="rf-popover rf-popover--switcher" role="menu">
            <div class="rf-popover-section">
              <div class="rf-popover-heading">
                <span>Compositions &amp; stills</span>
                <button
                  type="button"
                  class="k-btn k-btn--text rf-btn-compact"
                  :disabled="syncing"
                  @click="runSyncCompositions"
                >
                  <RefreshCw :size="11" :class="{ 'k-spin': syncing }" aria-hidden="true" />
                  {{ syncing ? 'Syncing…' : 'Sync' }}
                </button>
              </div>
              <p v-if="!sortedCompositions.length" class="rf-popover-empty">
                No compositions yet — click Sync to discover from <code>src/Root.tsx</code>.
              </p>
              <button
                v-for="comp in sortedCompositions"
                :key="comp.id"
                type="button"
                class="rf-menu-item"
                :class="{ 'is-active': comp.id === activeComposition?.id }"
                @click="selectComposition(comp.id)"
              >
                <span class="rf-menu-item__main">
                  <span>{{ comp.folder ? `${comp.folder} / ` : '' }}{{ comp.title || comp.id }}</span>
                  <span class="rf-menu-item__meta rf-mono">
                    {{ comp.width }}×{{ comp.height }} · {{ comp.kind === 'still' ? 'Still' : `${comp.fps}fps` }}
                  </span>
                </span>
                <Check v-if="comp.id === activeComposition?.id" :size="13" aria-hidden="true" />
              </button>
            </div>

            <div class="rf-popover-divider" />

            <div class="rf-popover-section">
              <div class="rf-popover-heading">
                <span>Video projects</span>
                <button
                  type="button"
                  class="k-btn k-btn--text rf-btn-compact"
                  @click="closePopovers(); go(routePath({ page: 'create' }), $event)"
                >
                  <Plus :size="12" aria-hidden="true" /> New
                </button>
              </div>
              <button
                v-for="p in projects"
                :key="p.metadata.name"
                type="button"
                class="rf-menu-item"
                :class="{ 'is-active': p.metadata.name === selectedProject.metadata.name }"
                @click="selectProject(p.metadata.name)"
              >
                <span class="rf-menu-item__main">
                  <span
                    class="rf-status-dot"
                    :class="`is-${videoProjectStatus(p).toLowerCase()}`"
                    aria-hidden="true"
                  />
                  <span>{{ p.spec?.displayName || p.metadata.name }}</span>
                </span>
                <Check v-if="p.metadata.name === selectedProject.metadata.name" :size="13" aria-hidden="true" />
              </button>
            </div>
          </div>
        </div>
      </template>

      <template v-if="selectedProject" #actions>
        <div class="rf-wb-header__group">
          <a
            v-if="appStudioTarget && appStudioHref"
            class="rf-tool-btn"
            :href="appStudioHref"
            aria-label="Open in App Studio"
            title="Open in App Studio"
            @click="followAddonTarget(ctx, appStudioTarget, $event)"
          >
            <Code2 :size="16" :stroke-width="1.75" aria-hidden="true" />
          </a>
          <button
            type="button"
            class="rf-tool-btn"
            :class="{ 'is-active': inspectorOpen }"
            :aria-label="inspectorOpen ? 'Collapse inspector' : 'Open inspector'"
            :aria-expanded="inspectorOpen ? 'true' : 'false'"
            :title="inspectorOpen ? 'Collapse inspector' : 'Open inspector'"
            @click="inspectorOpen = !inspectorOpen"
          >
            <PanelRightClose v-if="inspectorOpen" :size="16" :stroke-width="1.75" aria-hidden="true" />
            <PanelRightOpen v-else :size="16" :stroke-width="1.75" aria-hidden="true" />
          </button>
        </div>
      </template>

      <template v-if="selectedProject" #primary>
        <div class="rf-popover-wrap">
          <button
            v-if="exporting"
            type="button"
            class="k-btn k-btn--danger rf-btn-compact"
            @click="cancelExportMp4"
          >
            <Square :size="12" aria-hidden="true" />
            Cancel {{ exportPercent }}%
          </button>
          <button
            v-else
            type="button"
            class="k-btn k-btn--primary rf-btn-compact"
            :disabled="!activeComposition"
            :aria-expanded="exportMenuOpen"
            @click="togglePopover('export')"
          >
            <Download :size="13" aria-hidden="true" />
            Export
            <ChevronDown :size="12" aria-hidden="true" />
          </button>

          <div v-if="exportMenuOpen" class="rf-popover rf-popover--right rf-popover--export" role="dialog" aria-label="Export options">
            <template v-if="!isStill">
              <div class="rf-popover-section">
                <span class="rf-field-label">MP4 Quality</span>
                <div class="rf-seg">
                  <button
                    v-for="q in (['draft', 'standard', 'master'] as const)"
                    :key="q"
                    type="button"
                    class="rf-seg__btn"
                    :class="{ 'is-active': exportQuality === q }"
                    @click="exportQuality = q"
                  >
                    {{ q.charAt(0).toUpperCase() + q.slice(1) }}
                  </button>
                </div>
                <p class="rf-field-hint">
                  Range: {{ hasCustomRange ? `frames ${effectiveInFrame}–${effectiveOutFrame}` : `full 0–${maxFrame}` }}
                </p>
                <button
                  type="button"
                  class="k-btn k-btn--primary rf-export-cta"
                  :disabled="!activeComposition || !webCodecsReady"
                  @click="runExportMp4"
                >
                  <Download :size="13" aria-hidden="true" />
                  {{ hasCustomRange ? 'Export MP4 range' : 'Export MP4' }}
                </button>
              </div>
              <div class="rf-popover-divider" />
            </template>

            <div class="rf-popover-section">
              <button
                type="button"
                class="rf-menu-item"
                :disabled="!activeComposition || exportingPng"
                @click="runExportPng"
              >
                <span class="rf-menu-item__main">
                  <ImageIcon :size="13" aria-hidden="true" />
                  <span>{{ exportingPng ? 'Rendering PNG…' : `Export PNG still (f${currentFrame})` }}</span>
                </span>
              </button>
              <button
                type="button"
                class="rf-menu-item"
                :disabled="!activeComposition || savingStoryboard"
                @click="runSaveStoryboard"
              >
                <span class="rf-menu-item__main">
                  <Layers :size="13" aria-hidden="true" />
                  <span>{{ savingStoryboard ? 'Queuing storyboard…' : 'Save storyboard keyframes' }}</span>
                </span>
              </button>
            </div>
          </div>
        </div>
      </template>

      <template v-if="selectedProject" #overflow>
        <div class="rf-popover-wrap">
          <button
            type="button"
            class="rf-tool-btn"
            :class="{ 'is-active': moreMenuOpen }"
            aria-label="More actions"
            title="More actions"
            :aria-expanded="moreMenuOpen ? 'true' : 'false'"
            @click="togglePopover('more')"
          >
            <MoreHorizontal :size="16" :stroke-width="1.75" aria-hidden="true" />
          </button>

          <div v-if="moreMenuOpen" class="rf-popover rf-popover--right rf-popover--menu" role="menu">
            <button
              type="button"
              class="rf-menu-item"
              @click="closePopovers(); go(routePath({ page: 'detail', name: selectedProject.metadata.name }), $event)"
            >
              <span class="rf-menu-item__main">
                <Info :size="13" aria-hidden="true" />
                <span>Project details</span>
              </span>
            </button>

            <div class="rf-popover-divider" />

            <button
              type="button"
              class="rf-menu-item"
              :disabled="syncing"
              @click="runSyncCompositions"
            >
              <span class="rf-menu-item__main">
                <RefreshCw :size="13" :class="{ 'k-spin': syncing }" aria-hidden="true" />
                <span>{{ syncing ? 'Syncing compositions…' : 'Sync compositions' }}</span>
              </span>
            </button>
            <button
              type="button"
              class="rf-menu-item"
              :disabled="seeding"
              @click="runSeedScaffold"
            >
              <span class="rf-menu-item__main">
                <Sparkles :size="13" aria-hidden="true" />
                <span>{{ seeding ? 'Refreshing SDK…' : 'Refresh @railframe SDK' }}</span>
              </span>
            </button>
            <button
              type="button"
              class="rf-menu-item"
              :disabled="!activeComposition || capturingFrame"
              @click="toggleStageMode"
            >
              <span class="rf-menu-item__main">
                <Camera v-if="stageMode === 'live'" :size="13" aria-hidden="true" />
                <Film v-else :size="13" aria-hidden="true" />
                <span>{{ stageMode === 'live' ? 'Switch to Playwright capture' : 'Switch to live preview' }}</span>
              </span>
            </button>
            <button
              v-if="iframeSrc"
              type="button"
              class="rf-menu-item"
              :disabled="togglingPreviewAccess"
              @click="togglePreviewAccess()"
            >
              <span class="rf-menu-item__main">
                <Lock v-if="isPreviewPrivate" :size="13" aria-hidden="true" />
                <Globe v-else :size="13" aria-hidden="true" />
                <span>{{ isPreviewPrivate ? 'Enable public dev preview' : 'Restrict preview to private' }}</span>
              </span>
            </button>
            <button
              v-if="stageMode === 'live' && iframeSrc"
              type="button"
              class="rf-menu-item"
              @click="closePopovers(); reloadPreviewIframe()"
            >
              <span class="rf-menu-item__main">
                <RefreshCw :size="13" aria-hidden="true" />
                <span>Reload preview iframe</span>
              </span>
            </button>
            <a
              v-if="selectedProject.status?.previewURL"
              class="rf-menu-item"
              :href="selectedProject.status.previewURL"
              target="_blank"
              rel="noopener noreferrer"
              @click="closePopovers()"
            >
              <span class="rf-menu-item__main">
                <ExternalLink :size="13" aria-hidden="true" />
                <span>Open preview in new tab</span>
              </span>
            </a>

            <div class="rf-popover-divider" />

            <a
              v-if="appStudioTarget && appStudioHref"
              class="rf-menu-item"
              :href="appStudioHref"
              @click="closePopovers(); followAddonTarget(ctx, appStudioTarget, $event)"
            >
              <span class="rf-menu-item__main">
                <Code2 :size="13" aria-hidden="true" />
                <span>Open in App Studio</span>
              </span>
            </a>
            <button
              type="button"
              class="rf-menu-item"
              @click="closePopovers(); go(routePath({ page: 'create' }), $event)"
            >
              <span class="rf-menu-item__main">
                <Plus :size="13" aria-hidden="true" />
                <span>New video project</span>
              </span>
            </button>

            <div class="rf-popover-divider" />

            <button
              type="button"
              class="rf-menu-item"
              @click="closePopovers(); setFocus(true)"
            >
              <span class="rf-menu-item__main">
                <Maximize2 :size="13" aria-hidden="true" />
                <span>Focus mode</span>
              </span>
              <kbd class="rf-menu-kbd">F</kbd>
            </button>
            <button
              type="button"
              class="rf-menu-item"
              @click="closePopovers(); showShortcuts = !showShortcuts"
            >
              <span class="rf-menu-item__main">
                <Keyboard :size="13" aria-hidden="true" />
                <span>Keyboard shortcuts</span>
              </span>
              <kbd class="rf-menu-kbd">?</kbd>
            </button>
          </div>
        </div>
      </template>
    </WorkbenchHeader>

    <div v-if="watchError" class="rf-studio-notices">
      <InlineNotification tone="error" :message="watchError" />
    </div>

    <!-- Loading / not-found state -->
    <div v-if="!synced && !selectedProject" class="rf-studio-empty-wrap">
      <p class="rf-field-hint">Loading {{ projectName }}…</p>
    </div>

    <div v-else-if="synced && !selectedProject" class="rf-studio-empty-wrap">
      <div class="k-card rf-panel rf-studio-empty-card">
        <div class="rf-chip-row">
          <Film :size="18" aria-hidden="true" />
          <h2 class="rf-panel-title">Video project not found</h2>
        </div>
        <p class="rf-field-hint">
          No VideoProject named <code>{{ projectName }}</code> exists in this workspace.
        </p>
        <div>
          <a
            class="k-btn k-btn--primary"
            :href="href('videoprojects')"
            @click="go('videoprojects', $event)"
          >
            Back to Video projects
          </a>
        </div>
      </div>
    </div>

    <template v-else-if="selectedProject">
      <!-- Keyboard shortcuts bar -->
      <div v-if="showShortcuts && !isFocus" class="rf-shortcuts-bar">
        <span><kbd>Space</kbd> Play/Pause</span>
        <span><kbd>←</kbd>/<kbd>→</kbd> ±1f</span>
        <span><kbd>Shift</kbd>+<kbd>←</kbd>/<kbd>→</kbd> ±10f</span>
        <span><kbd>I</kbd>/<kbd>O</kbd> Set In/Out</span>
        <span><kbd>L</kbd> Loop</span>
        <span><kbd>M</kbd> Mute</span>
        <span><kbd>F</kbd> Focus</span>
        <span><kbd>Home</kbd>/<kbd>End</kbd> Jump range</span>
      </div>

      <!-- Inline diagnostics & export progress when active -->
      <div
        v-if="projectDiagnostic || actionError || bridgeError || !webCodecsReady || (exporting && exportProgress) || (lastExportInfo && !exporting)"
        class="rf-studio-notices"
      >
        <InlineNotification v-if="projectDiagnostic" variant="warning">
          <strong>{{ projectDiagnostic.reason }}</strong> (browser: <code>{{ projectDiagnostic.browser }}</code>) — {{ projectDiagnostic.message }}
        </InlineNotification>
        <InlineNotification v-if="actionError" variant="error">{{ actionError }}</InlineNotification>
        <InlineNotification v-if="bridgeError" variant="error">Preview error: {{ bridgeError }}</InlineNotification>
        <InlineNotification v-if="!webCodecsReady" variant="info">
          WebCodecs VideoEncoder is unavailable in this browser. MP4 export requires Chromium/Chrome/Edge or modern Safari; preview and PNG capture still work.
        </InlineNotification>

        <div v-if="exporting && exportProgress" class="rf-field">
          <div class="rf-meta-line">
            <span>
              {{
                exportProgress.phase === 'probing'
                  ? 'Probing WebCodecs encoders…'
                  : exportProgress.phase === 'capturing'
                    ? `Capturing & encoding frame ${exportProgress.captured}/${exportProgress.total} (f${exportProgress.currentFrame})`
                    : exportProgress.phase === 'audio'
                      ? 'Mixing audio tracks with OfflineAudioContext…'
                      : exportProgress.phase === 'flushing'
                        ? 'Finalizing MP4 container…'
                        : 'Saving render history…'
              }}
            </span>
            <span class="rf-mono">{{ exportPercent }}%</span>
          </div>
          <div class="rf-progress-track">
            <div class="rf-progress-fill" :style="{ width: `${exportPercent}%` }" />
          </div>
        </div>

        <InlineNotification v-if="lastExportInfo && !exporting" variant="info">
          Downloaded <strong>{{ lastExportInfo.filename }}</strong> ({{ formatBytes(lastExportInfo.sizeBytes) }}, {{ lastExportInfo.framesEncoded }} frames, <code>{{ lastExportInfo.codec }}</code>).
        </InlineNotification>
      </div>

      <div class="rf-studio-grid" :class="{ 'rf-studio-grid--collapsed': !inspectorOpen || isFocus }">
        <!-- Chrome-free Stage + Docked Minimal Timeline -->
        <div class="rf-stage-panel">
          <div
            v-if="stageMode === 'live' && isPreviewPrivate && !bridgeConnected && iframeSrc && !liveBridgeTimedOut"
            class="rf-preview-auth-banner"
          >
            <span>
              Dev preview is <strong>Private</strong>. If third-party cookies are blocked in embeds, switch to public preview or Playwright capture.
            </span>
            <button
              type="button"
              class="k-btn k-btn--primary rf-btn-compact"
              :disabled="togglingPreviewAccess"
              @click="togglePreviewAccess('public')"
            >
              <Globe :size="12" aria-hidden="true" />
              {{ togglingPreviewAccess ? 'Switching…' : 'Enable public preview' }}
            </button>
          </div>

          <div
            class="rf-stage-viewport"
            :class="{
              'is-checkerboard': checkerboard,
              'is-zoomed': stageMode === 'capture' && viewportZoom !== 'fit',
            }"
          >
            <!-- Quiet top-left mode / connection HUD -->
            <div class="rf-stage-hud rf-stage-hud--tl">
              <button
                v-if="isFocus"
                type="button"
                class="rf-hud-pill rf-hud-pill--accent"
                title="Exit Focus mode (F / Esc)"
                @click="setFocus(false)"
              >
                <Minimize2 :size="12" aria-hidden="true" />
                <span>Exit Focus</span>
              </button>
              <button
                type="button"
                class="rf-hud-pill"
                :disabled="!activeComposition || capturingFrame"
                title="Click to toggle between Live iframe and deterministic Playwright capture"
                @click="toggleStageMode"
              >
                <span
                  class="rf-status-dot"
                  :class="stageMode === 'capture' ? 'is-ready' : bridgeConnected ? 'is-ready' : 'is-pending'"
                  aria-hidden="true"
                />
                <span>
                  {{
                    stageMode === 'capture'
                      ? capturingFrame
                        ? 'Capturing…'
                        : `Playwright · f${capturedFrameLabel ?? currentFrame}`
                      : bridgeConnected
                        ? 'Live'
                        : 'Connecting…'
                  }}
                </span>
              </button>
            </div>

            <!-- Quiet top-right canvas view HUD (clear of bottom-right Agent FAB) -->
            <div class="rf-stage-hud rf-stage-hud--tr">
              <button
                type="button"
                class="rf-hud-pill rf-mono"
                title="Cycle stage zoom (Fit / 50% / 100%)"
                @click="cycleViewportZoom"
              >
                {{ viewportZoom === 'fit' ? 'Fit' : `${viewportZoom}%` }}
              </button>
              <button
                type="button"
                class="rf-hud-pill rf-hud-pill--icon"
                :class="{ 'is-active': showGuides }"
                title="Toggle safe-area guides (90% / 80%)"
                :aria-pressed="showGuides"
                @click="showGuides = !showGuides"
              >
                <Scissors :size="12" aria-hidden="true" />
              </button>
              <button
                type="button"
                class="rf-hud-pill rf-hud-pill--icon"
                :class="{ 'is-active': checkerboard }"
                title="Toggle checkerboard transparency"
                :aria-pressed="checkerboard"
                @click="checkerboard = !checkerboard"
              >
                <Grid3x3 :size="12" aria-hidden="true" />
              </button>
              <button
                v-if="!isFocus"
                type="button"
                class="rf-hud-pill rf-hud-pill--icon"
                title="Focus mode (F)"
                aria-label="Enter focus mode"
                @click="setFocus(true)"
              >
                <Maximize2 :size="12" aria-hidden="true" />
              </button>
            </div>

            <template v-if="stageMode === 'capture'">
              <img
                v-if="capturedDataUrl"
                :src="capturedDataUrl"
                :alt="`Captured frame ${capturedFrameLabel ?? currentFrame}`"
                class="rf-stage-capture-img"
                :class="`rf-capture-${viewportZoom}`"
              />
              <div v-else class="rf-stage-placeholder">
                {{ capturingFrame ? 'Seeking and capturing frame via Playwright…' : 'Rendering frame deterministically via Playwright…' }}
              </div>
              <div v-if="showGuides" class="rf-safe-guides" aria-hidden="true">
                <div class="rf-safe-guide rf-safe-guide--action" />
                <div class="rf-safe-guide rf-safe-guide--title" />
              </div>
            </template>
            <template v-else>
              <iframe
                v-if="iframeSrc"
                ref="stageIframeRef"
                class="rf-stage-iframe"
                :src="iframeSrc"
                title="Railframe Live Preview"
                @load="onIframeLoad"
              />
              <div v-else class="rf-stage-placeholder">
                Provisioning simple-webapp dev sandbox… Preview will appear automatically once ready.
              </div>
              <div v-if="liveBridgeTimedOut && !bridgeConnected && iframeSrc" class="rf-bridge-fallback">
                <div class="rf-bridge-fallback-card">
                  <strong>Live preview sign-in is taking longer than expected</strong>
                  <p>
                    Private preview iframes can be blocked when a browser restricts third-party cookies. Enable public dev preview or switch to Playwright capture.
                  </p>
                  <div class="rf-bridge-fallback-actions">
                    <button
                      v-if="isPreviewPrivate"
                      type="button"
                      class="k-btn k-btn--primary rf-btn-compact"
                      :disabled="togglingPreviewAccess"
                      @click="togglePreviewAccess('public')"
                    >
                      <Globe :size="12" aria-hidden="true" />
                      {{ togglingPreviewAccess ? 'Switching…' : 'Enable public preview' }}
                    </button>
                    <button
                      type="button"
                      class="k-btn rf-btn-compact"
                      :class="isPreviewPrivate ? 'k-btn--ghost' : 'k-btn--primary'"
                      :disabled="!activeComposition || capturingFrame"
                      @click="runCaptureFrame"
                    >
                      <Camera :size="12" aria-hidden="true" /> Capture preview
                    </button>
                    <button
                      type="button"
                      class="k-btn k-btn--ghost rf-btn-compact"
                      @click="reloadPreviewIframe"
                    >
                      <RefreshCw :size="12" aria-hidden="true" /> Retry
                    </button>
                  </div>
                </div>
              </div>
            </template>
          </div>

          <!-- Calm Transport & Direct-Manipulation Timeline -->
          <div class="rf-timeline">
            <div class="rf-transport">
              <button
                type="button"
                class="k-btn k-btn--primary rf-btn-compact rf-play-btn"
                :disabled="!activeComposition || isStill"
                :aria-label="isPlaying ? 'Pause' : 'Play'"
                title="Play / Pause (Space)"
                @click="togglePlay"
              >
                <Pause v-if="isPlaying" :size="13" aria-hidden="true" />
                <Play v-else :size="13" aria-hidden="true" />
              </button>

              <div class="rf-step-readout">
                <button
                  type="button"
                  class="k-btn k-btn--text rf-step-btn"
                  :disabled="currentFrame <= 0"
                  title="Previous frame (←)"
                  aria-label="Previous frame"
                  @click="stepFrame(-1)"
                >
                  <ChevronLeft :size="13" aria-hidden="true" />
                </button>
                <span class="rf-timecode">{{ formattedTimecode }} · {{ currentFrame }}/{{ maxFrame }}</span>
                <button
                  type="button"
                  class="k-btn k-btn--text rf-step-btn"
                  :disabled="currentFrame >= maxFrame"
                  title="Next frame (→)"
                  aria-label="Next frame"
                  @click="stepFrame(1)"
                >
                  <ChevronRight :size="13" aria-hidden="true" />
                </button>
              </div>

              <button
                type="button"
                class="k-btn rf-btn-compact rf-icon-only"
                :class="audioMuted ? 'k-btn--ghost' : 'k-btn--text'"
                :aria-pressed="audioMuted"
                title="Mute / Unmute preview audio (M)"
                aria-label="Toggle audio mute"
                @click="toggleMute"
              >
                <VolumeX v-if="audioMuted" :size="14" aria-hidden="true" />
                <Volume2 v-else :size="14" aria-hidden="true" />
              </button>

              <div class="rf-range-controls">
                <span v-if="hasCustomRange" class="rf-range-chip rf-mono">
                  {{ effectiveInFrame }}–{{ effectiveOutFrame }}
                  <button
                    type="button"
                    class="rf-range-chip__clear"
                    title="Clear In/Out range"
                    aria-label="Clear In/Out range"
                    @click="clearRange"
                  >
                    <X :size="11" aria-hidden="true" />
                  </button>
                </span>
                <button
                  type="button"
                  class="k-btn k-btn--text rf-btn-compact rf-mono"
                  :disabled="isStill"
                  title="Cycle playback speed"
                  @click="cyclePlaybackRate"
                >
                  {{ playbackRate }}x
                </button>
                <button
                  type="button"
                  class="k-btn rf-btn-compact rf-icon-only"
                  :class="loopEnabled ? 'k-btn--ghost is-toggled' : 'k-btn--text'"
                  :aria-pressed="loopEnabled"
                  title="Toggle loop playback (L)"
                  aria-label="Toggle loop"
                  @click="toggleLoop"
                >
                  <Repeat :size="13" aria-hidden="true" />
                </button>
                <button
                  v-if="!isStill"
                  type="button"
                  class="k-btn k-btn--text rf-btn-compact rf-mono"
                  title="Cycle timeline zoom (Ctrl/Cmd + Scroll)"
                  @click="cycleTimelineZoom"
                >
                  {{ timelineZoom }}x
                </button>
              </div>
            </div>

            <!-- Zoomable Draggable Timeline (Ruler + Playhead + Direct In/Out Handles + Sequence & Audio Waveforms) -->
            <div
              v-if="!isStill || sequenceBars.length || audioBars.length"
              ref="timelineScrollRef"
              class="rf-timeline-scroll"
              @wheel="onTimelineWheel"
            >
              <div
                ref="timelineTrackRef"
                class="rf-timeline-canvas"
                :style="{ width: `${timelineZoom * 100}%` }"
              >
                <div v-if="!isStill" class="rf-ruler-wrap">
                  <div
                    class="rf-ruler rf-ruler--interactive"
                    role="slider"
                    tabindex="0"
                    aria-label="Timeline frame scrubber"
                    :aria-valuemin="0"
                    :aria-valuemax="maxFrame"
                    :aria-valuenow="currentFrame"
                    @pointerdown="onTimelinePointerDown"
                    @pointermove="onTimelinePointerMove"
                    @pointerup="onTimelinePointerUp"
                    @pointercancel="onTimelinePointerUp"
                  >
                    <span
                      v-for="tick in rulerTicks"
                      :key="tick.frame"
                      class="rf-ruler-tick"
                      :style="{ left: `${tick.pct}%` }"
                    >
                      {{ tick.label }}
                    </span>
                  </div>
                  <div
                    ref="timelineScrubRef"
                    class="rf-scrub-track"
                    @pointerdown="onTimelinePointerDown"
                    @pointermove="onTimelinePointerMove"
                    @pointerup="onTimelinePointerUp"
                    @pointercancel="onTimelinePointerUp"
                  >
                    <div
                      class="rf-work-area"
                      :class="{ 'rf-work-area--inactive': !hasCustomRange }"
                      :style="workAreaStyle"
                    >
                      <button
                        type="button"
                        class="rf-work-handle rf-work-handle--in"
                        title="Drag In frame (or press I)"
                        aria-label="Drag In frame"
                        @pointerdown="onRangeHandlePointerDown('in', $event)"
                        @pointermove="onTimelinePointerMove"
                        @pointerup="onTimelinePointerUp"
                        @pointercancel="onTimelinePointerUp"
                      />
                      <button
                        type="button"
                        class="rf-work-handle rf-work-handle--out"
                        title="Drag Out frame (or press O)"
                        aria-label="Drag Out frame"
                        @pointerdown="onRangeHandlePointerDown('out', $event)"
                        @pointermove="onTimelinePointerMove"
                        @pointerup="onTimelinePointerUp"
                        @pointercancel="onTimelinePointerUp"
                      />
                    </div>
                  </div>
                </div>

                <!-- Multi-track Sequence & Audio Waveform Lanes -->
                <div v-if="sequenceBars.length || audioBars.length" class="rf-sequence-tracks">
                  <div v-for="bar in sequenceBars" :key="bar.key" class="rf-sequence-row">
                    <span class="rf-track-kind">SEQ</span>
                    <div class="rf-track-lane">
                      <button
                        type="button"
                        class="rf-sequence-bar"
                        :style="{ left: `${bar.leftPct}%`, width: `${bar.widthPct}%` }"
                        :title="`${bar.label}: frames ${bar.from}–${bar.from + bar.durationInFrames - 1}`"
                        @click="seekTo(bar.from)"
                      >
                        <span class="rf-sequence-label">{{ bar.label }}</span>
                        <span class="rf-mono">{{ bar.from }}–{{ bar.from + bar.durationInFrames - 1 }}</span>
                      </button>
                    </div>
                  </div>
                  <div v-for="bar in audioBars" :key="bar.key" class="rf-sequence-row">
                    <span class="rf-track-kind rf-track-kind--audio">AUD</span>
                    <div class="rf-track-lane">
                      <button
                        type="button"
                        class="rf-sequence-bar rf-sequence-bar--audio"
                        :style="{ left: `${bar.leftPct}%`, width: `${bar.widthPct}%` }"
                        :title="`${bar.label}: frames ${bar.from}–${bar.from + bar.durationInFrames - 1}`"
                        @click="seekTo(bar.from)"
                      >
                        <svg
                          v-if="audioWaveforms[bar.key]?.length"
                          class="rf-audio-waveform"
                          viewBox="0 0 100 20"
                          preserveAspectRatio="none"
                          aria-hidden="true"
                        >
                          <rect
                            v-for="(amp, idx) in audioWaveforms[bar.key]"
                            :key="idx"
                            :x="(idx / audioWaveforms[bar.key].length) * 100"
                            :y="10 - Math.max(1, amp * 9)"
                            :width="Math.max(0.55, (100 / audioWaveforms[bar.key].length) * 0.72)"
                            :height="Math.max(2, amp * 18)"
                            rx="0.3"
                          />
                        </svg>
                        <span class="rf-sequence-label">{{ bar.label }}</span>
                        <span class="rf-mono">{{ bar.from }}–{{ bar.from + bar.durationInFrames - 1 }}</span>
                      </button>
                    </div>
                  </div>
                </div>

                <!-- Continuous Draggable Playhead Hairline aligned to track coordinate space -->
                <div v-if="!isStill" class="rf-playhead-overlay" aria-hidden="true">
                  <div class="rf-playhead-line" :style="{ left: `${playheadPct}%` }">
                    <span class="rf-playhead-cap" />
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Clean Underline-Tab Right Inspector -->
        <aside v-if="inspectorOpen && !isFocus" class="rf-inspector">
          <div class="rf-inspector-tabs" role="tablist" aria-label="Inspector sections">
            <button
              type="button"
              role="tab"
              :aria-selected="inspectorTab === 'props'"
              class="rf-inspector-tab"
              :class="{ 'is-active': inspectorTab === 'props' }"
              @click="inspectorTab = 'props'"
            >
              <Sliders :size="13" aria-hidden="true" /> Props
            </button>
            <button
              type="button"
              role="tab"
              :aria-selected="inspectorTab === 'renders'"
              class="rf-inspector-tab"
              :class="{ 'is-active': inspectorTab === 'renders' }"
              @click="inspectorTab = 'renders'; loadInspectorRenders()"
            >
              <Layers :size="13" aria-hidden="true" /> Renders
            </button>
            <button
              type="button"
              role="tab"
              :aria-selected="inspectorTab === 'assets'"
              class="rf-inspector-tab"
              :class="{ 'is-active': inspectorTab === 'assets' }"
              @click="inspectorTab = 'assets'; loadPublicAssets()"
            >
              <FolderOpen :size="13" aria-hidden="true" /> Assets
            </button>
          </div>

          <template v-if="inspectorTab === 'props'">
            <div v-if="activeComposition" class="rf-comp-summary">
              <span class="rf-mono">{{ activeComposition.width }}×{{ activeComposition.height }}</span>
              <span aria-hidden="true">·</span>
              <span>{{ isStill ? 'Still' : `${activeComposition.fps} fps (${activeComposition.durationInFrames}f)` }}</span>
            </div>
            <p v-else class="rf-field-hint">Open the project switcher and click Sync to discover compositions.</p>

            <div class="rf-inspector-section">
              <div class="rf-stage-header">
                <h3 class="rf-panel-title">Input props</h3>
                <button
                  type="button"
                  class="k-btn k-btn--text rf-btn-compact rf-mono"
                  @click="propsMode = propsMode === 'form' ? 'json' : 'form'"
                >
                  {{ propsMode === 'form' ? '{ } JSON' : 'Form' }}
                </button>
              </div>

              <template v-if="propsMode === 'form' && schemaFields.length > 0">
                <div v-for="field in schemaFields" :key="field.key" class="rf-field">
                  <label class="rf-field-label" :for="`rf-prop-${field.key}`">{{ field.key }}</label>
                  <div v-if="field.type === 'color'" class="rf-color-field">
                    <input
                      :id="`rf-prop-${field.key}`"
                      type="color"
                      class="rf-color-swatch"
                      :value="String(field.value)"
                      @input="updateSchemaField(field.key, ($event.target as HTMLInputElement).value)"
                    />
                    <input
                      type="text"
                      class="k-input rf-mono"
                      :value="String(field.value)"
                      @change="updateSchemaField(field.key, ($event.target as HTMLInputElement).value)"
                    />
                  </div>
                  <label v-else-if="field.type === 'boolean'" class="rf-checkbox-field">
                    <input
                      :id="`rf-prop-${field.key}`"
                      type="checkbox"
                      :checked="Boolean(field.value)"
                      @change="updateSchemaField(field.key, ($event.target as HTMLInputElement).checked)"
                    />
                    <span>{{ field.value ? 'Enabled' : 'Disabled' }}</span>
                  </label>
                  <input
                    v-else-if="field.type === 'number'"
                    :id="`rf-prop-${field.key}`"
                    type="number"
                    step="any"
                    class="k-input rf-mono"
                    :value="Number(field.value)"
                    @input="updateSchemaField(field.key, Number(($event.target as HTMLInputElement).value))"
                  />
                  <input
                    v-else-if="field.type === 'string'"
                    :id="`rf-prop-${field.key}`"
                    type="text"
                    class="k-input"
                    :value="String(field.value)"
                    @input="updateSchemaField(field.key, ($event.target as HTMLInputElement).value)"
                  />
                  <p v-else class="rf-field-hint rf-mono">Switch to JSON to edit nested field.</p>
                </div>
              </template>

              <template v-else>
                <textarea
                  v-model="propsEditorText"
                  class="k-input rf-props-textarea"
                  rows="8"
                  spellcheck="false"
                  aria-label="Composition props JSON"
                />
                <span v-if="propsError" class="rf-field-error">{{ propsError }}</span>
                <div>
                  <button type="button" class="k-btn k-btn--primary rf-btn-compact" @click="applyProps">Apply props</button>
                </div>
              </template>
            </div>
          </template>

          <template v-else-if="inspectorTab === 'renders'">
            <div class="rf-inspector-section">
              <div class="rf-stage-header">
                <h3 class="rf-panel-title">History</h3>
                <button
                  type="button"
                  class="k-btn k-btn--text rf-btn-compact"
                  :disabled="rendersLoading"
                  title="Refresh renders"
                  @click="loadInspectorRenders"
                >
                  <RefreshCw :size="12" :class="{ 'k-spin': rendersLoading }" aria-hidden="true" />
                </button>
              </div>
              <InlineNotification v-if="rendersError" variant="error">{{ rendersError }}</InlineNotification>
              <p v-if="!rendersLoading && renders.length === 0" class="rf-field-hint">
                No renders saved yet. Use Export ▾ to render an MP4 or save a storyboard.
              </p>
              <div v-else class="rf-inspector-renders">
                <div v-for="r in renders" :key="r.id" class="rf-inspector-render-item">
                  <div class="rf-render-header">
                    <strong class="rf-mono">{{ r.compositionId }}</strong>
                    <div class="rf-chip-row">
                      <span class="k-badge">{{ r.mode }}</span>
                      <button
                        type="button"
                        class="k-btn k-btn--text rf-btn-compact"
                        :disabled="deletingRender[r.id]"
                        aria-label="Delete render"
                        @click="deleteSavedRender(r)"
                      >
                        <Trash2 :size="13" aria-hidden="true" />
                      </button>
                    </div>
                  </div>
                  <div class="rf-meta-line">
                    <span>{{ r.width }}×{{ r.height }} · {{ r.fps }}fps</span>
                    <span>{{ formatBytes(r.fileSizeBytes) }}</span>
                    <ResourceTimestamp :value="r.createdAt" />
                  </div>
                  <div v-if="r.keyframes?.length" class="rf-keyframes rf-keyframes--compact">
                    <div v-for="kf in r.keyframes.slice(0, 3)" :key="kf.id" class="rf-keyframe-card">
                      <div class="rf-keyframe-thumb">
                        <AuthImage
                          :api="api"
                          :thumbnail-id="kf.id"
                          :alt="`Frame ${kf.frame}`"
                        />
                      </div>
                      <div class="rf-keyframe-meta rf-mono">f{{ kf.frame }}</div>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </template>

          <template v-else>
            <div class="rf-inspector-section">
              <div class="rf-stage-header">
                <h3 class="rf-panel-title">public/</h3>
                <label class="k-btn k-btn--ghost rf-btn-compact">
                  <Upload :size="12" aria-hidden="true" />
                  {{ uploadingAsset ? 'Uploading…' : 'Upload' }}
                  <input
                    type="file"
                    multiple
                    accept="audio/*,image/*,video/*"
                    style="display: none"
                    :disabled="uploadingAsset || !backingProjectName"
                    @change="handleAssetFileSelected"
                  />
                </label>
              </div>
              <InlineNotification v-if="assetsError" variant="error">{{ assetsError }}</InlineNotification>
              <p v-if="!assetsLoading && publicAssets.length === 0" class="rf-field-hint">
                No files in <code>public/</code> of <strong>{{ backingProjectName }}</strong> yet.
              </p>
              <div v-else class="rf-assets-list">
                <div v-for="file in publicAssets" :key="file.path" class="rf-asset-row">
                  <div class="rf-asset-meta">
                    <span class="rf-mono">{{ file.path }}</span>
                    <span class="rf-field-hint">{{ formatBytes(file.size) }}</span>
                  </div>
                  <button
                    type="button"
                    class="k-btn k-btn--text rf-btn-compact"
                    :title="assetSnippet(file.path)"
                    @click="copyAssetSnippet(file.path)"
                  >
                    <Copy :size="12" aria-hidden="true" />
                  </button>
                </div>
              </div>
            </div>
          </template>
        </aside>
      </div>
    </template>
  </div>
</template>
