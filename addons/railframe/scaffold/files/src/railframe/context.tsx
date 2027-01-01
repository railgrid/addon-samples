import React, { createContext, useContext } from 'react';

export interface VideoConfig<TProps extends Record<string, unknown> = Record<string, unknown>> {
  id: string;
  title: string;
  kind?: 'composition' | 'still';
  folder?: string;
  fps: number;
  width: number;
  height: number;
  durationInFrames: number;
  defaultProps: TProps;
}

export interface RailframeContextValue {
  frame: number;
  config: VideoConfig;
  props: Record<string, unknown>;
  setFrame: (frame: number) => void;
  isPlaying: boolean;
  captureMode: boolean;
  playbackRate: number;
  masterMuted: boolean;
  masterVolume: number;
}

export const RailframeContext = createContext<RailframeContextValue | null>(null);

export const SequenceFrameContext = createContext<number | null>(null);

export interface SequenceMeta {
  from: number;
  durationInFrames?: number;
}

export const SequenceMetaContext = createContext<SequenceMeta>({ from: 0 });

export interface SequenceMarker {
  name: string;
  from: number;
  durationInFrames?: number;
}

export interface SequenceRegistryValue {
  registerSequence: (marker: SequenceMarker) => () => void;
}

export const SequenceRegistryContext = createContext<SequenceRegistryValue | null>(null);

export type FrameTask = (frame: number) => Promise<void>;

export interface FrameTaskRegistryValue {
  registerFrameTask: (task: FrameTask) => () => void;
}

export const FrameTaskRegistryContext = createContext<FrameTaskRegistryValue | null>(null);

export function useCurrentFrame(): number {
  const seqFrame = useContext(SequenceFrameContext);
  if (seqFrame !== null) {
    return seqFrame;
  }
  const ctx = useContext(RailframeContext);
  if (!ctx) {
    throw new Error('useCurrentFrame must be used inside a <Composition> or <RailframeRoot>');
  }
  return ctx.frame;
}

export function useVideoConfig(): VideoConfig {
  const ctx = useContext(RailframeContext);
  if (!ctx) {
    throw new Error('useVideoConfig must be used inside a <Composition> or <RailframeRoot>');
  }
  return ctx.config;
}

export function useInputProps<T extends Record<string, unknown> = Record<string, unknown>>(): T {
  const ctx = useContext(RailframeContext);
  if (!ctx) {
    throw new Error('useInputProps must be used inside a <Composition> or <RailframeRoot>');
  }
  return ctx.props as T;
}

export interface AudioTrackDescriptor {
  id: string;
  src: string;
  startFrame: number;
  durationInFrames?: number;
  startFrom: number;
  endAt?: number;
  volume: number;
  volumeSamples?: number[];
  playbackRate?: number;
  loop: boolean;
  name?: string;
}

export interface AudioRegistryValue {
  registerTrack: (track: AudioTrackDescriptor) => () => void;
}

export const AudioRegistryContext = createContext<AudioRegistryValue | null>(null);

// Deterministic delayRender / continueRender handle store.
let nextHandleId = 1;
const pendingHandles = new Map<number, string>();
const idleWaiters = new Set<() => void>();

export function delayRender(label = 'render'): number {
  const handle = nextHandleId++;
  pendingHandles.set(handle, label);
  return handle;
}

export function continueRender(handle: number): void {
  if (!pendingHandles.has(handle)) return;
  pendingHandles.delete(handle);
  if (pendingHandles.size === 0) {
    const waiters = Array.from(idleWaiters);
    idleWaiters.clear();
    for (const resolve of waiters) {
      resolve();
    }
  }
}

export function getPendingRenderHandles(): number {
  return pendingHandles.size;
}

export async function waitForDelayRenders(timeoutMs = 15000): Promise<void> {
  if (pendingHandles.size === 0) return;
  await new Promise<void>((resolve) => {
    let settled = false;
    const done = () => {
      if (settled) return;
      settled = true;
      idleWaiters.delete(done);
      clearTimeout(timer);
      resolve();
    };
    const timer = setTimeout(done, timeoutMs);
    idleWaiters.add(done);
  });
}
