import { describe, expect, it } from 'vitest'
import { computeWaveformPeaks, extractTrackWaveformPeaks } from './audioWaveform'

describe('computeWaveformPeaks', () => {
  it('normalizes peaks into [0..1] buckets', () => {
    const samples = new Float32Array([0.1, -0.5, 0.25, -1.0, 0.2, 0.4])
    const peaks = computeWaveformPeaks(samples, 3)
    expect(peaks).toHaveLength(3)
    expect(peaks[0]).toBeCloseTo(0.5, 2)
    expect(peaks[1]).toBeCloseTo(1.0, 2)
    expect(peaks[2]).toBeCloseTo(0.4, 2)
  })

  it('returns flat floor bars for silence', () => {
    const peaks = computeWaveformPeaks(new Float32Array(16), 4)
    expect(peaks).toEqual([0.08, 0.08, 0.08, 0.08])
  })

  it('applies volume curves when slicing AudioBuffer-like objects', () => {
    const fakeBuffer = {
      sampleRate: 10,
      length: 20,
      numberOfChannels: 1,
      getChannelData: () => new Float32Array(20).fill(0.8),
    } as unknown as AudioBuffer

    const peaks = extractTrackWaveformPeaks(
      fakeBuffer,
      {
        id: 't1',
        src: 'audio/theme.wav',
        startFrame: 0,
        startFrom: 0,
        volume: 1,
        volumeSamples: [0, 1],
      },
      10,
      20,
      3,
    )
    expect(peaks).toHaveLength(3)
    expect(peaks[0]).toBeLessThan(peaks[2])
    expect(peaks[2]).toBeCloseTo(1, 2)
  })
})
