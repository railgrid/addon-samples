import { describe, expect, it } from 'vitest'
import { mergeAudioTracks, normalizePublicAssetPath } from './exportMp4'

describe('exportMp4 audio helpers', () => {
  it('normalizes staticFile and URL paths into public/ workspace paths', () => {
    expect(normalizePublicAssetPath('/audio/intro.mp3')).toBe('public/audio/intro.mp3')
    expect(normalizePublicAssetPath('theme.wav')).toBe('public/theme.wav')
    expect(normalizePublicAssetPath('public/sfx/click.ogg?v=1')).toBe('public/sfx/click.ogg')
    expect(normalizePublicAssetPath('https://preview.example.dev/music/bg.mp3')).toBe('public/music/bg.mp3')
    expect(normalizePublicAssetPath('')).toBeNull()
  })

  it('merges and deduplicates audio track manifests across sources', () => {
    const merged = mergeAudioTracks(
      [
        { id: 't1', src: '/intro.mp3', startFrame: 0, startFrom: 0, volume: 0.8 },
        { id: 't2', src: '/whoosh.wav', startFrame: 30, startFrom: 0, volume: 1 },
      ],
      [
        { id: 'dup', src: '/intro.mp3', startFrame: 0, startFrom: 0, volume: 0.8 },
        { id: 't3', src: '/outro.mp3', startFrame: 120, startFrom: 15, volume: 0.5 },
      ],
    )
    expect(merged.map(t => t.src)).toEqual(['/intro.mp3', '/whoosh.wav', '/outro.mp3'])
  })
})
