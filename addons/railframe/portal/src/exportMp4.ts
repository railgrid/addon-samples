// Client-side WebCodecs + mp4-muxer + OfflineAudioContext MP4 exporter.
// Streams deterministic frames from POST .../capture-frames (NDJSON), mixes any
// <Audio> / <AudioTrack> assets fetched safely via ctx.fetch (files-raw on the
// API origin) using OfflineAudioContext + AudioEncoder (AAC), muxes H.264 + AAC
// into MP4 in the browser, triggers download, and records metadata + sample
// keyframes into Postgres via POST .../renders.

import { ArrayBufferTarget, Muxer } from 'mp4-muxer'
import type { AudioTrackManifest, CompositionSummary, Render, VideoProject } from './addon'
import type { RailframeAPI } from './api'

export interface ExportMp4Progress {
  phase: 'probing' | 'capturing' | 'audio' | 'flushing' | 'saving'
  captured: number
  total: number
  currentFrame: number
}

export type ExportQuality = 'draft' | 'standard' | 'master'

export interface ExportMp4Options {
  api: RailframeAPI
  videoProject: VideoProject
  composition: CompositionSummary
  audioTracks?: AudioTrackManifest[]
  startFrame?: number
  endFrame?: number
  quality?: ExportQuality
  propsJson?: string
  onProgress?: (progress: ExportMp4Progress) => void
  signal?: AbortSignal
}

export interface ExportMp4Result {
  blob: Blob
  filename: string
  render: Render | null
  sizeBytes: number
  codec: string
  audioCodec?: string
  framesEncoded: number
}

const AUDIO_SAMPLE_RATE = 48_000
const AUDIO_CHANNELS = 2
const AUDIO_BITRATE = 128_000
const AUDIO_CHUNK_FRAMES = 1024

export function isWebCodecsSupported(): boolean {
  return typeof VideoEncoder !== 'undefined' && typeof VideoFrame !== 'undefined' && typeof createImageBitmap === 'function'
}

export function isWebCodecsAudioSupported(): boolean {
  return (
    typeof AudioEncoder !== 'undefined' &&
    typeof AudioData !== 'undefined' &&
    typeof OfflineAudioContext !== 'undefined' &&
    typeof AudioContext !== 'undefined'
  )
}

/**
 * Normalizes an <Audio src="..."> value into a workspace-relative public/ path
 * suitable for apps projects/files-raw?path=... requests (Console CSP-safe).
 */
export function normalizePublicAssetPath(src: string): string | null {
  const trimmed = src.trim()
  if (!trimmed) return null
  if (/^(https?:|data:|blob:)/i.test(trimmed)) {
    try {
      const parsed = new URL(trimmed)
      const pathname = parsed.pathname.replace(/^\/+/, '')
      if (!pathname) return null
      return pathname.startsWith('public/') ? pathname : `public/${pathname}`
    } catch {
      return null
    }
  }
  const withoutQuery = trimmed.split('?')[0].split('#')[0]
  const cleaned = withoutQuery.replace(/^\/+/, '')
  if (!cleaned) return null
  return cleaned.startsWith('public/') ? cleaned : `public/${cleaned}`
}

/**
 * Merges audio track manifests from the live studio bridge and the capture-frames
 * start event, deduplicating by (src, startFrame, startFrom).
 */
export function mergeAudioTracks(
  primary?: AudioTrackManifest[],
  secondary?: AudioTrackManifest[],
): AudioTrackManifest[] {
  const out: AudioTrackManifest[] = []
  const seen = new Set<string>()
  for (const list of [primary, secondary]) {
    if (!list) continue
    for (const t of list) {
      if (!t?.src) continue
      const key = `${t.src}|${t.startFrame ?? 0}|${t.startFrom ?? 0}|${t.endAt ?? ''}`
      if (seen.has(key)) continue
      seen.add(key)
      out.push(t)
    }
  }
  return out
}

/**
 * Slices a rendered AudioBuffer into interleaved/planar Float32 chunks ready for
 * WebCodecs AudioData (f32-planar).
 */
export function extractPlanarAudioChunk(
  buffer: AudioBuffer,
  frameOffset: number,
  frameCount: number,
): Float32Array {
  const channels = Math.min(AUDIO_CHANNELS, buffer.numberOfChannels)
  const out = new Float32Array(frameCount * AUDIO_CHANNELS)
  for (let ch = 0; ch < AUDIO_CHANNELS; ch++) {
    const srcChannel = buffer.getChannelData(ch < channels ? ch : 0)
    const slice = srcChannel.subarray(frameOffset, frameOffset + frameCount)
    out.set(slice, ch * frameCount)
  }
  return out
}

function base64ToBlob(base64: string, mediaType: string): Blob {
  const binary = atob(base64)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i)
  }
  return new Blob([bytes], { type: mediaType || 'image/jpeg' })
}

function bitrateForQuality(width: number, height: number, fps: number, quality: ExportQuality): number {
  const factor = quality === 'draft' ? 0.06 : quality === 'master' ? 0.22 : 0.12
  const maxBitrate = quality === 'draft' ? 6_000_000 : quality === 'master' ? 24_000_000 : 14_000_000
  return Math.max(1_500_000, Math.min(maxBitrate, Math.round(width * height * fps * factor)))
}

async function pickSupportedH264Config(
  width: number,
  height: number,
  fps: number,
  quality: ExportQuality = 'standard',
): Promise<{ codec: string; config: VideoEncoderConfig }> {
  const bitrate = bitrateForQuality(width, height, fps, quality)
  const candidates = ['avc1.4d002a', 'avc1.42001f', 'avc1.640028', 'avc1.4d001f']
  for (const codec of candidates) {
    const config: VideoEncoderConfig = {
      codec,
      width,
      height,
      bitrate,
      framerate: fps,
      avc: { format: 'avc' },
    }
    try {
      const support = await VideoEncoder.isConfigSupported(config)
      if (support.supported) {
        return { codec, config }
      }
    } catch {
      // Try next H.264 profile.
    }
  }
  throw new Error('This browser does not support hardware or software H.264 VideoEncoder in WebCodecs.')
}

async function isAacEncoderSupported(): Promise<boolean> {
  if (!isWebCodecsAudioSupported()) return false
  try {
    const res = await AudioEncoder.isConfigSupported({
      codec: 'mp4a.40.2',
      sampleRate: AUDIO_SAMPLE_RATE,
      numberOfChannels: AUDIO_CHANNELS,
      bitrate: AUDIO_BITRATE,
    })
    return Boolean(res.supported)
  } catch {
    return false
  }
}

async function renderAudioTrackMix(
  api: RailframeAPI,
  projectName: string,
  tracks: AudioTrackManifest[],
  fps: number,
  startFrame: number,
  totalFrames: number,
  signal?: AbortSignal,
): Promise<AudioBuffer | null> {
  if (!tracks.length || !projectName) return null
  const totalSeconds = Math.max(0.1, totalFrames / Math.max(1, fps))
  const totalSamples = Math.ceil(totalSeconds * AUDIO_SAMPLE_RATE)

  const decodeCtx = new AudioContext({ sampleRate: AUDIO_SAMPLE_RATE })
  const decodedCache = new Map<string, AudioBuffer>()

  try {
    for (const track of tracks) {
      if (signal?.aborted) throw new DOMException('Export cancelled', 'AbortError')
      const assetPath = normalizePublicAssetPath(track.src)
      if (!assetPath || decodedCache.has(assetPath)) continue
      const rawBytes = await api.fetchProjectRawFile(projectName, assetPath, signal)
      const audioBuf = await decodeCtx.decodeAudioData(rawBytes.slice(0))
      decodedCache.set(assetPath, audioBuf)
    }
  } finally {
    await decodeCtx.close().catch(() => {})
  }

  const offline = new OfflineAudioContext(AUDIO_CHANNELS, totalSamples, AUDIO_SAMPLE_RATE)
  let scheduledCount = 0

  for (const track of tracks) {
    const assetPath = normalizePublicAssetPath(track.src)
    if (!assetPath) continue
    const buf = decodedCache.get(assetPath)
    if (!buf) continue

    const source = offline.createBufferSource()
    source.buffer = buf
    source.loop = Boolean(track.loop)
    source.playbackRate.value = Math.max(0.25, Math.min(4, track.playbackRate ?? 1))

    const gain = offline.createGain()
    const baseGain = Math.max(0, Math.min(2, track.volume ?? 1))
    gain.gain.value = baseGain

    source.connect(gain)
    gain.connect(offline.destination)

    const trackStartSec = Math.max(0, ((track.startFrame ?? 0) - startFrame) / Math.max(1, fps))
    const trimOffsetSec = Math.max(0, ((track.startFrom ?? 0) / Math.max(1, fps)) * (track.playbackRate ?? 1))
    const clipFrames =
      track.endAt !== undefined && track.endAt > (track.startFrom ?? 0)
        ? track.endAt - (track.startFrom ?? 0)
        : track.durationInFrames
    const maxPlaySec =
      clipFrames !== undefined && clipFrames > 0
        ? Math.min(totalSeconds - trackStartSec, clipFrames / Math.max(1, fps))
        : totalSeconds - trackStartSec

    if (maxPlaySec <= 0) continue

    if (track.volumeSamples && track.volumeSamples.length >= 2) {
      const curve = new Float32Array(track.volumeSamples.map(v => Math.max(0, Math.min(2, v))))
      try {
        gain.gain.setValueCurveAtTime(curve, trackStartSec, maxPlaySec)
      } catch {
        gain.gain.setValueAtTime(baseGain, trackStartSec)
      }
    }

    if (source.loop) {
      source.start(trackStartSec, trimOffsetSec % Math.max(0.01, buf.duration), maxPlaySec)
    } else {
      source.start(trackStartSec, trimOffsetSec, maxPlaySec)
    }
    scheduledCount++
  }

  if (scheduledCount === 0) return null
  return offline.startRendering()
}

async function encodeMixedAudio(
  mixedBuffer: AudioBuffer,
  muxer: Muxer<ArrayBufferTarget>,
  signal?: AbortSignal,
): Promise<string> {
  const codec = 'mp4a.40.2'
  let audioError: Error | null = null
  const audioEncoder = new AudioEncoder({
    output: (chunk, meta) => {
      muxer.addAudioChunk(chunk, meta)
    },
    error: err => {
      audioError = err instanceof Error ? err : new Error(String(err))
    },
  })
  audioEncoder.configure({
    codec,
    sampleRate: AUDIO_SAMPLE_RATE,
    numberOfChannels: AUDIO_CHANNELS,
    bitrate: AUDIO_BITRATE,
  })

  try {
    const totalSamples = mixedBuffer.length
    for (let offset = 0; offset < totalSamples; offset += AUDIO_CHUNK_FRAMES) {
      if (audioError) throw audioError
      if (signal?.aborted) throw new DOMException('Export cancelled', 'AbortError')
      const count = Math.min(AUDIO_CHUNK_FRAMES, totalSamples - offset)
      const data = extractPlanarAudioChunk(mixedBuffer, offset, count)
      const timestampUs = Math.round((offset / AUDIO_SAMPLE_RATE) * 1_000_000)
      const audioData = new AudioData({
        format: 'f32-planar',
        sampleRate: AUDIO_SAMPLE_RATE,
        numberOfChannels: AUDIO_CHANNELS,
        numberOfFrames: count,
        timestamp: timestampUs,
        data: data as BufferSource,
      })
      try {
        audioEncoder.encode(audioData)
      } finally {
        audioData.close()
      }
    }
    if (audioError) throw audioError
    await audioEncoder.flush()
    return codec
  } finally {
    if (audioEncoder.state !== 'closed') {
      audioEncoder.close()
    }
  }
}

export async function exportCompositionToMp4(options: ExportMp4Options): Promise<ExportMp4Result> {
  if (!isWebCodecsSupported()) {
    throw new Error('WebCodecs VideoEncoder is not available in this browser.')
  }

  const { api, videoProject, composition, propsJson, onProgress, signal } = options
  const fps = Math.max(1, composition.fps || 30)
  const rawWidth = composition.width || 1280
  const rawHeight = composition.height || 720
  // H.264 4:2:0 requires even pixel dimensions.
  const width = rawWidth - (rawWidth % 2)
  const height = rawHeight - (rawHeight % 2)

  const maxFrame = Math.max(0, (composition.durationInFrames || 1) - 1)
  const startFrame = Math.max(0, Math.min(options.startFrame ?? 0, maxFrame))
  const endFrame = Math.max(startFrame, Math.min(options.endFrame ?? maxFrame, maxFrame))
  const totalFrames = endFrame - startFrame + 1

  onProgress?.({ phase: 'probing', captured: 0, total: totalFrames, currentFrame: startFrame })
  const { codec, config } = await pickSupportedH264Config(width, height, fps, options.quality ?? 'standard')
  const aacSupported = await isAacEncoderSupported()

  const target = new ArrayBufferTarget()
  let muxer: Muxer<ArrayBufferTarget> | null = null
  let activeTracks: AudioTrackManifest[] = mergeAudioTracks(options.audioTracks)

  let encoderError: Error | null = null
  let encoder: VideoEncoder | null = null

  const ensurePipeline = (streamTracks?: AudioTrackManifest[]) => {
    if (muxer && encoder) return
    activeTracks = mergeAudioTracks(streamTracks, options.audioTracks)
    const enableAudio = activeTracks.length > 0 && aacSupported
    const activeMuxer = new Muxer({
      target,
      video: {
        codec: 'avc',
        width,
        height,
      },
      ...(enableAudio
        ? {
            audio: {
              codec: 'aac',
              numberOfChannels: AUDIO_CHANNELS,
              sampleRate: AUDIO_SAMPLE_RATE,
            },
          }
        : {}),
      fastStart: 'in-memory',
    })
    muxer = activeMuxer
    encoder = new VideoEncoder({
      output: (chunk, meta) => {
        activeMuxer.addVideoChunk(chunk, meta)
      },
      error: err => {
        encoderError = err instanceof Error ? err : new Error(String(err))
      },
    })
    encoder.configure(config)
  }

  const frameDurationUs = Math.round(1_000_000 / fps)
  const keyframeCount = Math.min(6, totalFrames)
  const sampleStride = keyframeCount > 1 ? Math.max(1, Math.floor((totalFrames - 1) / (keyframeCount - 1))) : 1
  const sampledKeyframes: Array<{ frame: number; mediaType: string; imageBase64: string }> = []
  let framesEncoded = 0
  let audioCodecUsed: string | undefined

  try {
    await api.captureFramesStream(
      videoProject.metadata.name,
      {
        compositionId: composition.id,
        startFrame,
        endFrame,
        step: 1,
        propsJson: propsJson?.trim() || undefined,
        width,
        height,
        format: 'jpeg',
      },
      async event => {
        if (encoderError) throw encoderError
        if (signal?.aborted) throw new DOMException('Export cancelled', 'AbortError')
        if (event.type === 'start') {
          ensurePipeline(event.audioTracks)
          return
        }
        if (event.type === 'audioManifest') {
          activeTracks = mergeAudioTracks(activeTracks, event.audioTracks)
          return
        }
        if (event.type !== 'frame') return

        ensurePipeline()
        const activeEncoder = encoder!

        const blob = base64ToBlob(event.imageBase64, event.mediaType)
        const bitmap = await createImageBitmap(blob)
        const timestamp = event.index * frameDurationUs
        const videoFrame = new VideoFrame(bitmap, {
          timestamp,
          duration: frameDurationUs,
        })

        try {
          const isKeyFrame = event.index % Math.max(1, fps) === 0
          activeEncoder.encode(videoFrame, { keyFrame: isKeyFrame })
          framesEncoded++
        } finally {
          videoFrame.close()
          bitmap.close()
        }

        if (
          sampledKeyframes.length < keyframeCount &&
          (event.index % sampleStride === 0 || event.index === totalFrames - 1)
        ) {
          sampledKeyframes.push({
            frame: event.frame,
            mediaType: event.mediaType,
            imageBase64: event.imageBase64,
          })
        }

        onProgress?.({
          phase: 'capturing',
          captured: event.index + 1,
          total: totalFrames,
          currentFrame: event.frame,
        })
      },
      signal,
    )

    if (encoderError) throw encoderError
    ensurePipeline()

    if (activeTracks.length > 0 && aacSupported && muxer) {
      const projectName = videoProject.status?.projectName || videoProject.spec?.projectRef || videoProject.metadata.name
      onProgress?.({ phase: 'audio', captured: framesEncoded, total: totalFrames, currentFrame: endFrame })
      const mixedBuffer = await renderAudioTrackMix(
        api,
        projectName,
        activeTracks,
        fps,
        startFrame,
        framesEncoded || totalFrames,
        signal,
      )
      if (mixedBuffer) {
        audioCodecUsed = await encodeMixedAudio(mixedBuffer, muxer, signal)
      }
    }

    onProgress?.({ phase: 'flushing', captured: framesEncoded, total: totalFrames, currentFrame: endFrame })
    await encoder!.flush()
  } finally {
    const activeEncoder = encoder as VideoEncoder | null
    if (activeEncoder && activeEncoder.state !== 'closed') {
      activeEncoder.close()
    }
  }

  muxer!.finalize()
  const mp4Blob = new Blob([target.buffer], { type: 'video/mp4' })
  const filename = `${videoProject.metadata.name}-${composition.id}.mp4`

  onProgress?.({ phase: 'saving', captured: framesEncoded, total: totalFrames, currentFrame: endFrame })
  let savedRender: Render | null = null
  try {
    const res = await api.createRender({
      videoProject: videoProject.metadata.name,
      videoProjectUid: videoProject.metadata.uid,
      compositionId: composition.id,
      mode: 'mp4-client',
      fps,
      width,
      height,
      durationFrames: framesEncoded,
      codec: audioCodecUsed ? `${codec}+${audioCodecUsed}` : codec,
      fileSizeBytes: mp4Blob.size,
      propsJson: propsJson?.trim() || undefined,
      keyframes: sampledKeyframes,
    })
    savedRender = res.render
  } catch {
    // Recording metadata in Postgres is best-effort after the MP4 has already been encoded.
  }

  return {
    blob: mp4Blob,
    filename,
    render: savedRender,
    sizeBytes: mp4Blob.size,
    codec: audioCodecUsed ? `${codec}+${audioCodecUsed}` : codec,
    audioCodec: audioCodecUsed,
    framesEncoded,
  }
}

export function triggerBlobDownload(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

export async function exportStillPng(options: {
  api: RailframeAPI
  videoProjectName: string
  composition: CompositionSummary
  frame: number
  propsJson?: string
}): Promise<{ filename: string; sizeBytes: number }> {
  const res = await options.api.captureFrame(options.videoProjectName, {
    compositionId: options.composition.id,
    frame: Math.max(0, Math.round(options.frame)),
    width: options.composition.width,
    height: options.composition.height,
    propsJson: options.propsJson?.trim() || undefined,
    format: 'png',
  })
  const blob = base64ToBlob(res.imageBase64, res.mediaType || 'image/png')
  const suffix = options.composition.kind === 'still' ? '' : `-f${res.frame}`
  const filename = `${options.videoProjectName}-${options.composition.id}${suffix}.png`
  triggerBlobDownload(blob, filename)
  return { filename, sizeBytes: blob.size }
}
