// Audio waveform peak computation and cached loader for Railframe Studio's
// multi-track timeline (<Audio> / <AudioTrack> lanes).
import type { AudioTrackManifest } from './addon'
import type { RailframeAPI } from './api'
import { normalizePublicAssetPath } from './exportMp4'

const waveformCache = new Map<string, Promise<number[]>>()

/**
 * Downsamples PCM samples into normalized [0..1] peak amplitude bars for SVG
 * waveform rendering.
 */
export function computeWaveformPeaks(samples: Float32Array, buckets = 120): number[] {
  const safeBuckets = Math.max(1, Math.round(buckets))
  if (samples.length === 0) return new Array(safeBuckets).fill(0)
  const out = new Array<number>(safeBuckets)
  const step = samples.length / safeBuckets
  let globalMax = 0

  for (let i = 0; i < safeBuckets; i++) {
    const start = Math.floor(i * step)
    const end = Math.max(start + 1, Math.min(samples.length, Math.floor((i + 1) * step)))
    let peak = 0
    for (let j = start; j < end; j++) {
      const v = Math.abs(samples[j])
      if (v > peak) peak = v
    }
    out[i] = peak
    if (peak > globalMax) globalMax = peak
  }

  if (globalMax <= 0.0001) return out.map(() => 0.08)
  const scale = 1 / globalMax
  for (let i = 0; i < out.length; i++) {
    out[i] = Math.max(0.06, Math.min(1, Number((out[i] * scale).toFixed(3))))
  }
  return out
}

/**
 * Computes normalized waveform peaks for an AudioBuffer sliced to a track's
 * timeline window (respecting startFrom, endAt, durationInFrames, playbackRate,
 * loop, and volume / volumeSamples).
 */
export function extractTrackWaveformPeaks(
  buffer: AudioBuffer,
  track: AudioTrackManifest,
  fps: number,
  compDurationFrames: number,
  buckets = 120,
): number[] {
  const safeFps = Math.max(1, fps || 30)
  const sampleRate = Math.max(1, buffer.sampleRate || 48_000)
  const channel = buffer.getChannelData(0)
  if (!channel.length) return new Array(Math.max(1, buckets)).fill(0.08)

  const startFrame = Math.max(0, track.startFrame ?? 0)
  const clipFrames =
    track.endAt !== undefined && track.endAt > (track.startFrom ?? 0)
      ? track.endAt - (track.startFrom ?? 0)
      : (track.durationInFrames ?? Math.max(1, compDurationFrames - startFrame))
  const rate = Math.max(0.25, Math.min(4, track.playbackRate ?? 1))
  const trimOffsetSamples = Math.max(0, Math.round(((track.startFrom ?? 0) / safeFps) * rate * sampleRate))
  const windowSamples = Math.max(1, Math.round((Math.max(1, clipFrames) / safeFps) * rate * sampleRate))

  const sliced = new Float32Array(Math.min(windowSamples, Math.max(1, sampleRate * 120)))
  for (let i = 0; i < sliced.length; i++) {
    const srcIdx = trimOffsetSamples + Math.round((i / sliced.length) * windowSamples)
    if (track.loop && channel.length > 0) {
      sliced[i] = channel[srcIdx % channel.length]
    } else if (srcIdx < channel.length) {
      sliced[i] = channel[srcIdx]
    } else {
      sliced[i] = 0
    }
  }

  const peaks = computeWaveformPeaks(sliced, buckets)
  if (track.volumeSamples && track.volumeSamples.length >= 2) {
    const curve = track.volumeSamples
    return peaks.map((p, idx) => {
      const pos = (idx / Math.max(1, peaks.length - 1)) * (curve.length - 1)
      const lo = Math.floor(pos)
      const hi = Math.min(curve.length - 1, lo + 1)
      const frac = pos - lo
      const gain = Math.max(0, Math.min(1, curve[lo] * (1 - frac) + curve[hi] * frac))
      return Math.max(0.04, Number((p * gain).toFixed(3)))
    })
  }
  const gain = Math.max(0.1, Math.min(1, track.volume ?? 1))
  return peaks.map(p => Math.max(0.04, Number((p * gain).toFixed(3))))
}

export async function loadTrackWaveform(options: {
  api: RailframeAPI
  projectName: string
  track: AudioTrackManifest
  fps: number
  compDurationFrames: number
  buckets?: number
}): Promise<number[]> {
  const { api, projectName, track, fps, compDurationFrames, buckets = 120 } = options
  const assetPath = normalizePublicAssetPath(track.src)
  if (!assetPath || !projectName || typeof AudioContext === 'undefined') {
    return []
  }

  const volumeCurveKey = track.volumeSamples?.length
    ? track.volumeSamples.map(v => v.toFixed(2)).join(',')
    : ''
  const cacheKey = [
    projectName,
    assetPath,
    track.startFrame ?? 0,
    track.startFrom ?? 0,
    track.endAt ?? '',
    track.durationInFrames ?? '',
    track.playbackRate ?? 1,
    track.volume ?? 1,
    volumeCurveKey,
    track.loop ? '1' : '0',
    fps,
    buckets,
  ].join('|')

  const existing = waveformCache.get(cacheKey)
  if (existing) return existing

  const task = (async () => {
    const rawBytes = await api.fetchProjectRawFile(projectName, assetPath)
    const decodeCtx = new AudioContext()
    try {
      const decoded = await decodeCtx.decodeAudioData(rawBytes.slice(0))
      return extractTrackWaveformPeaks(decoded, track, fps, compDurationFrames, buckets)
    } finally {
      await decodeCtx.close().catch(() => {})
    }
  })().catch(() => {
    waveformCache.delete(cacheKey)
    return []
  })

  waveformCache.set(cacheKey, task)
  return task
}
