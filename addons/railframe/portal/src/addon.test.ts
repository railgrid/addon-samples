import { describe, expect, it } from 'vitest'
import {
  elementTag,
  formatBytes,
  formatDuration,
  formatTimecode,
  newRenderJob,
  newVideoProject,
  normalizeAudioTracks,
  renderJobStatus,
  videoProjectStatus,
  type RenderJob,
  type VideoProject,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('is the name the console gives the script, or the railframe build name', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-addon-1f3a-0123456789ab' }))).toBe(
      'railgrid-addon-addon-1f3a-0123456789ab',
    )
    expect(elementTag(null)).toBe('railgrid-addon-railframe')
  })
})

describe('videoProjectStatus', () => {
  const vp = (generation: number, observed: number, ready?: string, deletionTimestamp?: string): VideoProject => ({
    metadata: { name: 'launch-reel', generation, ...(deletionTimestamp ? { deletionTimestamp } : {}) },
    status: { observedGeneration: observed, conditions: ready ? [{ type: 'Ready', status: ready }] : [] },
  })

  it('is Ready once reconciled at the current generation', () => {
    expect(videoProjectStatus(vp(2, 2, 'True'))).toBe('Ready')
  })

  it('is Pending while lagging or without a Ready condition, Failed on False, Deleting on deletionTimestamp', () => {
    expect(videoProjectStatus(vp(3, 2, 'True'))).toBe('Pending')
    expect(videoProjectStatus(vp(1, 0))).toBe('Pending')
    expect(videoProjectStatus(vp(1, 0, 'False'))).toBe('Failed')
    expect(videoProjectStatus(vp(2, 2, 'True', '2026-12-30T12:00:00Z'))).toBe('Deleting')
  })
})

describe('renderJobStatus', () => {
  const job = (phase?: string, ready?: { status: string; reason?: string }, deletionTimestamp?: string): RenderJob => ({
    metadata: { name: 'job-1', ...(deletionTimestamp ? { deletionTimestamp } : {}) },
    status: { phase, conditions: ready ? [{ type: 'Ready', ...ready }] : [] },
  })

  it('reflects phase, Ready condition, and deletionTimestamp', () => {
    expect(renderJobStatus(job('Completed'))).toBe('Ready')
    expect(renderJobStatus(job('Failed'))).toBe('Failed')
    expect(renderJobStatus(job('Capturing', { status: 'False', reason: 'Capturing' }))).toBe('Pending')
    expect(renderJobStatus(job('Pending', { status: 'False', reason: 'Pending' }))).toBe('Pending')
    expect(renderJobStatus(job('Pending', { status: 'False', reason: 'InvalidSpec' }))).toBe('Failed')
    expect(renderJobStatus(job(undefined, { status: 'True' }))).toBe('Ready')
    expect(renderJobStatus(job('Completed', { status: 'True' }, '2026-12-30T12:00:00Z'))).toBe('Deleting')
  })
})

describe('resource builders and formatters', () => {
  it('builds a VideoProject with trimmed optional fields', () => {
    expect(
      newVideoProject('launch-reel', {
        displayName: ' Launch Reel ',
        description: ' Product teaser ',
        projectRef: 'railframe-demo',
        defaultComposition: 'LaunchPromo',
        seedTemplate: 'marketing-demo',
        previewAccess: 'public',
      }),
    ).toEqual({
      apiVersion: 'railframe.samples.railgrid.ai/v1alpha1',
      kind: 'VideoProject',
      metadata: { name: 'launch-reel' },
      spec: {
        displayName: 'Launch Reel',
        description: 'Product teaser',
        projectRef: 'railframe-demo',
        defaultComposition: 'LaunchPromo',
        seedTemplate: 'marketing-demo',
        previewAccess: 'public',
      },
    })
  })

  it('normalizes persisted AudioTrackSummary entries into AudioTrackManifest', () => {
    expect(
      normalizeAudioTracks([
        { src: 'audio/theme.wav', name: 'Theme', startFrame: 15, volumePercent: 80, playbackRatePct: 125 },
        { src: 'audio/theme.wav', name: 'Theme', startFrame: 15, volumePercent: 80, playbackRatePct: 125 },
      ]),
    ).toEqual([
      {
        id: 'audio/theme.wav|15|0|',
        src: 'audio/theme.wav',
        name: 'Theme',
        startFrame: 15,
        startFrom: 0,
        endAt: undefined,
        durationInFrames: undefined,
        volume: 0.8,
        volumeSamples: undefined,
        playbackRate: 1.25,
        loop: undefined,
      },
    ])
  })

  it('builds a RenderJob with storyboard defaults and optional parameters', () => {
    expect(
      newRenderJob('launch-reel-storyboard', {
        videoProjectRef: 'launch-reel',
        compositionId: 'LaunchPromo',
        fps: 30,
        width: 1280,
        height: 720,
        startFrame: 0,
        endFrame: 90,
        keyframeCount: 6,
        propsJson: ' {"headline":"Ship faster"} ',
      }),
    ).toEqual({
      apiVersion: 'railframe.samples.railgrid.ai/v1alpha1',
      kind: 'RenderJob',
      metadata: { name: 'launch-reel-storyboard' },
      spec: {
        videoProjectRef: 'launch-reel',
        compositionId: 'LaunchPromo',
        mode: 'storyboard',
        fps: 30,
        width: 1280,
        height: 720,
        startFrame: 0,
        endFrame: 90,
        keyframeCount: 6,
        propsJson: '{"headline":"Ship faster"}',
      },
    })
  })

  it('formats byte sizes, frame durations, and MM:SS:FF timecodes', () => {
    expect(formatBytes()).toBe('—')
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(2048)).toBe('2.0 KB')
    expect(formatBytes(2 * 1024 * 1024)).toBe('2.00 MB')
    expect(formatDuration(150, 30)).toBe('5.0s')
    expect(formatDuration(0, 30)).toBe('0.0s')
    expect(formatTimecode(0, 30)).toBe('00:00:00')
    expect(formatTimecode(45, 30)).toBe('00:01:15')
    expect(formatTimecode(1862, 30)).toBe('01:02:02')
  })

  it('treats non-fatal provisioning reasons as Pending instead of Failed', () => {
    for (const reason of ['CreatingProject', 'SyncingScaffold', 'ProvisioningBrowser', 'StartingPreview', 'AuthorizingPreview']) {
      expect(
        videoProjectStatus({
          metadata: { name: 'demo', generation: 1 },
          status: {
            observedGeneration: 1,
            phase: reason,
            conditions: [{ type: 'Ready', status: 'False', reason }],
          },
        }),
      ).toBe('Pending')
    }
    expect(
      videoProjectStatus({
        metadata: { name: 'demo', generation: 1 },
        status: {
          observedGeneration: 1,
          phase: 'Inspecting',
          conditions: [{ type: 'Ready', status: 'False', reason: 'InspectFailed' }],
        },
      }),
    ).toBe('Failed')
  })
})
