import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import {
  AudioRegistryContext,
  type AudioTrackDescriptor,
  type FrameTask,
  FrameTaskRegistryContext,
  RailframeContext,
  type SequenceMarker,
  SequenceRegistryContext,
  type VideoConfig,
  waitForDelayRenders,
} from './context';
import type { CompositionProps, FolderProps, RegisteredComposition, StillProps } from './composition';

export const RAILFRAME_PROTOCOL = 'railframe/v1';

export interface RailframeManifestComposition {
  id: string;
  title: string;
  kind: 'composition' | 'still';
  folder: string;
  fps: number;
  width: number;
  height: number;
  durationInFrames: number;
  defaultProps: Record<string, unknown>;
}

export interface RailframeManifest {
  compositions: RailframeManifestComposition[];
  activeCompositionId: string;
  frame: number;
  fps: number;
  width: number;
  height: number;
  durationInFrames: number;
  props: Record<string, unknown>;
  sequences: SequenceMarker[];
  audioTracks: AudioTrackDescriptor[];
}

export interface RailframeBridge {
  ready: boolean;
  version: string;
  getManifest: () => RailframeManifest;
  selectComposition: (id: string, propsJson?: string) => Promise<RailframeManifest>;
  seek: (frame: number) => Promise<{
    compositionId: string;
    frame: number;
    width: number;
    height: number;
    durationInFrames: number;
    fps: number;
    ready: boolean;
  }>;
  setCaptureMode: (enabled: boolean) => Promise<void>;
  getAudioTracks: () => AudioTrackDescriptor[];
  getSequences: () => SequenceMarker[];
}

declare global {
  interface Window {
    __RAILFRAME__?: RailframeBridge;
    __railframeGetManifest?: () => RailframeManifest;
    __railframeSeek?: (frame: number) => Promise<{
      compositionId: string;
      frame: number;
      width: number;
      height: number;
      durationInFrames: number;
      fps: number;
      ready: boolean;
    }>;
  }
}

function collectCompositions(children: React.ReactNode, folderPrefix = ''): RegisteredComposition[] {
  const out: RegisteredComposition[] = [];
  React.Children.forEach(children, (child) => {
    if (!React.isValidElement(child)) return;
    if (child.type === React.Fragment) {
      out.push(...collectCompositions((child.props as { children?: React.ReactNode }).children, folderPrefix));
      return;
    }
    const displayName = (child.type as { displayName?: string } | undefined)?.displayName;
    if (displayName === 'RailframeFolder') {
      const fp = child.props as FolderProps;
      const nextPrefix = folderPrefix ? `${folderPrefix}/${fp.name}` : fp.name;
      out.push(...collectCompositions(fp.children, nextPrefix));
      return;
    }
    if (displayName === 'RailframeStill') {
      const sp = child.props as Partial<StillProps>;
      if (sp.id && sp.component && sp.width && sp.height) {
        out.push({
          id: sp.id,
          title: sp.title || sp.id,
          kind: 'still',
          folder: folderPrefix,
          fps: 1,
          width: sp.width,
          height: sp.height,
          durationInFrames: 1,
          defaultProps: (sp.defaultProps ?? {}) as Record<string, unknown>,
          component: sp.component as React.ComponentType<Record<string, unknown>>,
        });
      }
      return;
    }
    const props = child.props as Partial<CompositionProps>;
    if (props.id && props.component && props.fps && props.width && props.height && props.durationInFrames) {
      out.push({
        id: props.id,
        title: props.title || props.id,
        kind: 'composition',
        folder: folderPrefix,
        fps: props.fps,
        width: props.width,
        height: props.height,
        durationInFrames: props.durationInFrames,
        defaultProps: (props.defaultProps ?? {}) as Record<string, unknown>,
        component: props.component as React.ComponentType<Record<string, unknown>>,
      });
    }
  });
  return out;
}

async function waitForPaint(frame?: number, tasks?: Iterable<FrameTask>): Promise<void> {
  if (typeof document !== 'undefined' && document.fonts?.ready) {
    try {
      await document.fonts.ready;
    } catch {
      // Ignore font readiness failures.
    }
  }
  await waitForDelayRenders();
  if (frame !== undefined && tasks) {
    const taskList = Array.from(tasks);
    if (taskList.length > 0) {
      await Promise.allSettled(taskList.map((task) => task(frame)));
    }
  }
  await waitForDelayRenders();
  await new Promise<void>((resolve) => {
    requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
  });
}

function parseInitialParams(): {
  compositionId: string;
  frame: number;
  embedMode: boolean;
  captureMode: boolean;
  propsOverride: Record<string, unknown> | null;
} {
  if (typeof window === 'undefined') {
    return { compositionId: '', frame: 0, embedMode: false, captureMode: false, propsOverride: null };
  }
  const params = new URLSearchParams(window.location.search);
  const compositionId = params.get('composition') || '';
  const frameRaw = Number.parseInt(params.get('frame') || '0', 10);
  const frame = Number.isFinite(frameRaw) && frameRaw >= 0 ? frameRaw : 0;
  const captureMode = params.get('railframeRender') === '1' || params.get('capture') === '1';
  const embedMode = captureMode || params.get('embed') === '1';
  let propsOverride: Record<string, unknown> | null = null;
  const propsParam = params.get('props');
  if (propsParam) {
    try {
      const parsed = JSON.parse(propsParam);
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        propsOverride = parsed as Record<string, unknown>;
      }
    } catch {
      try {
        const decoded = atob(propsParam);
        const parsed = JSON.parse(decoded);
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
          propsOverride = parsed as Record<string, unknown>;
        }
      } catch {
        // Ignore malformed props query parameter.
      }
    }
  }
  return { compositionId, frame, embedMode, captureMode, propsOverride };
}

function postToParent(message: Record<string, unknown>): void {
  if (typeof window === 'undefined' || !window.parent || window.parent === window) return;
  try {
    window.parent.postMessage({ protocol: RAILFRAME_PROTOCOL, ...message }, '*');
  } catch {
    // Ignore cross-origin frame messaging errors.
  }
}

class StageErrorBoundary extends React.Component<
  { resetKey: string; onError: (error: Error) => void; children: React.ReactNode },
  { error: Error | null }
> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error): { error: Error } {
    return { error };
  }

  componentDidCatch(error: Error): void {
    this.props.onError(error);
  }

  componentDidUpdate(prevProps: { resetKey: string }): void {
    if (prevProps.resetKey !== this.props.resetKey && this.state.error) {
      this.setState({ error: null });
    }
  }

  render() {
    if (this.state.error) {
      return (
        <div
          style={{
            width: '100%',
            height: '100%',
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            justifyContent: 'center',
            gap: 10,
            padding: 32,
            background: '#180c0f',
            color: '#fecdd3',
            fontFamily: 'ui-monospace, monospace',
            textAlign: 'center',
          }}
        >
          <strong style={{ fontSize: 18 }}>Composition Error</strong>
          <span style={{ fontSize: 13, maxWidth: 640, opacity: 0.9 }}>{this.state.error.message}</span>
        </div>
      );
    }
    return this.props.children;
  }
}

const CHECKERBOARD_BG =
  'linear-gradient(45deg, #1f1f23 25%, transparent 25%), ' +
  'linear-gradient(-45deg, #1f1f23 25%, transparent 25%), ' +
  'linear-gradient(45deg, transparent 75%, #1f1f23 75%), ' +
  'linear-gradient(-45deg, transparent 75%, #1f1f23 75%)';

export const RailframeRoot: React.FC<{ children?: React.ReactNode }> = ({ children }) => {
  const compositions = useMemo(() => collectCompositions(children), [children]);
  const initial = useMemo(() => parseInitialParams(), []);
  const [activeId, setActiveId] = useState<string>(() => {
    if (initial.compositionId && compositions.some((c) => c.id === initial.compositionId)) {
      return initial.compositionId;
    }
    return compositions[0]?.id ?? '';
  });
  const [frame, setFrameState] = useState<number>(initial.frame);
  const [isPlaying, setIsPlaying] = useState<boolean>(false);
  const [playbackRate, setPlaybackRate] = useState<number>(1);
  const [loopEnabled, setLoopEnabled] = useState<boolean>(true);
  const [range, setRange] = useState<{ inFrame: number; outFrame: number } | null>(null);
  const [masterMuted, setMasterMuted] = useState<boolean>(false);
  const [masterVolume, setMasterVolume] = useState<number>(1);
  const [viewportOpts, setViewportOpts] = useState<{
    zoom: 'fit' | '50' | '100';
    checkerboard: boolean;
    guides: boolean;
  }>({ zoom: 'fit', checkerboard: false, guides: false });
  const [windowSize, setWindowSize] = useState<{ w: number; h: number }>(() => ({
    w: typeof window !== 'undefined' ? window.innerWidth : 1280,
    h: typeof window !== 'undefined' ? window.innerHeight : 720,
  }));

  const [embedMode] = useState<boolean>(initial.embedMode);
  const [captureMode, setCaptureModeState] = useState<boolean>(initial.captureMode);
  const [propsOverride, setPropsOverride] = useState<Record<string, unknown> | null>(initial.propsOverride);
  const [registryVersion, setRegistryVersion] = useState<number>(0);

  const tracksRef = useRef<Map<string, AudioTrackDescriptor>>(new Map());
  // Cumulative audio map survives <Sequence> unmounts during capture stepping.
  const discoveredAudioRef = useRef<Map<string, AudioTrackDescriptor>>(new Map());
  const sequencesRef = useRef<Map<string, SequenceMarker>>(new Map());
  const frameTasksRef = useRef<Set<FrameTask>>(new Set());

  const activeComp = useMemo(
    () => compositions.find((c) => c.id === activeId) ?? compositions[0] ?? null,
    [compositions, activeId],
  );

  // Clear cumulative registries synchronously before switching compositions
  // (never inside a post-render useEffect, which runs AFTER child <Sequence>
  // and <Audio> effects and would wipe newly mounted markers).
  const prevActiveCompIdRef = useRef<string | undefined>(activeComp?.id);
  if (prevActiveCompIdRef.current !== activeComp?.id) {
    prevActiveCompIdRef.current = activeComp?.id;
    discoveredAudioRef.current.clear();
    sequencesRef.current.clear();
  }

  useEffect(() => {
    setRange(null);
  }, [activeComp?.id]);

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const onResize = () => setWindowSize({ w: window.innerWidth, h: window.innerHeight });
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  const maxFrame = activeComp ? Math.max(0, activeComp.durationInFrames - 1) : 0;
  const clampedFrame = Math.max(0, Math.min(frame, maxFrame));

  const mergedProps = useMemo(
    () => ({ ...(activeComp?.defaultProps ?? {}), ...(propsOverride ?? {}) }),
    [activeComp, propsOverride],
  );

  const setFrame = useCallback(
    (next: number) => {
      const clamped = Math.max(0, Math.min(Math.round(next), maxFrame));
      setFrameState(clamped);
    },
    [maxFrame],
  );

  useEffect(() => {
    if (captureMode || !isPlaying || !activeComp || activeComp.durationInFrames <= 1) return;
    let rafId = 0;
    const rate = Math.max(0.25, Math.min(4, playbackRate));
    const intervalMs = 1000 / Math.max(activeComp.fps * rate, 1);
    const startBound = range ? Math.max(0, Math.min(range.inFrame, maxFrame)) : 0;
    const endBound = range ? Math.max(startBound, Math.min(range.outFrame, maxFrame)) : maxFrame;
    let lastTick = performance.now();
    const tick = (now: number) => {
      if (now - lastTick >= intervalMs) {
        lastTick = now - ((now - lastTick) % intervalMs);
        setFrameState((prev) => {
          if (prev + 1 > endBound) {
            if (loopEnabled) return startBound;
            setIsPlaying(false);
            return endBound;
          }
          if (prev < startBound) return startBound;
          return prev + 1;
        });
      }
      rafId = requestAnimationFrame(tick);
    };
    rafId = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(rafId);
  }, [captureMode, isPlaying, playbackRate, loopEnabled, range, activeComp, maxFrame]);

  const registerTrack = useCallback((track: AudioTrackDescriptor) => {
    tracksRef.current.set(track.id, track);
    const stableKey = `${track.src}|${track.startFrame}|${track.startFrom}|${track.endAt ?? ''}`;
    const prev = discoveredAudioRef.current.get(stableKey);
    discoveredAudioRef.current.set(stableKey, track);
    if (!prev || prev.volume !== track.volume || prev.playbackRate !== track.playbackRate || prev.name !== track.name) {
      setRegistryVersion((v) => v + 1);
    }
    return () => {
      tracksRef.current.delete(track.id);
    };
  }, []);

  const registerSequence = useCallback((marker: SequenceMarker) => {
    const key = `${marker.name}:${marker.from}:${marker.durationInFrames ?? ''}`;
    const isNew = !sequencesRef.current.has(key);
    sequencesRef.current.set(key, marker);
    if (isNew) {
      setRegistryVersion((v) => v + 1);
    }
    return () => {
      // Keep sequence markers discovered for the active composition timeline.
    };
  }, []);

  const registerFrameTask = useCallback((task: FrameTask) => {
    frameTasksRef.current.add(task);
    return () => {
      frameTasksRef.current.delete(task);
    };
  }, []);

  const frameTaskRegistryValue = useMemo(() => ({ registerFrameTask }), [registerFrameTask]);
  const sequenceRegistryValue = useMemo(() => ({ registerSequence }), [registerSequence]);
  const audioRegistryValue = useMemo(() => ({ registerTrack }), [registerTrack]);

  const sortedSequences = useCallback((): SequenceMarker[] => {
    return Array.from(sequencesRef.current.values()).sort((a, b) => a.from - b.from);
  }, []);

  const allAudioTracks = useCallback((): AudioTrackDescriptor[] => {
    return Array.from(discoveredAudioRef.current.values()).sort((a, b) => a.startFrame - b.startFrame);
  }, []);

  const buildManifest = useCallback((): RailframeManifest => {
    return {
      compositions: compositions.map((c) => ({
        id: c.id,
        title: c.title,
        kind: c.kind ?? 'composition',
        folder: c.folder ?? '',
        fps: c.fps,
        width: c.width,
        height: c.height,
        durationInFrames: c.durationInFrames,
        defaultProps: c.defaultProps,
      })),
      activeCompositionId: activeComp?.id ?? '',
      frame: clampedFrame,
      fps: activeComp?.fps ?? 30,
      width: activeComp?.width ?? 1280,
      height: activeComp?.height ?? 720,
      durationInFrames: activeComp?.durationInFrames ?? 1,
      props: mergedProps,
      sequences: sortedSequences(),
      audioTracks: allAudioTracks(),
    };
  }, [compositions, activeComp, clampedFrame, mergedProps, sortedSequences, allAudioTracks]);

  const emitReady = useCallback(() => {
    if (!embedMode || captureMode) return;
    const manifest = buildManifest();
    postToParent({
      type: 'railframe:ready',
      compositions: manifest.compositions,
      activeCompositionId: manifest.activeCompositionId,
      sequences: manifest.sequences,
      audioTracks: manifest.audioTracks,
      currentFrame: manifest.frame,
    });
  }, [embedMode, captureMode, buildManifest]);

  useEffect(() => {
    emitReady();
  }, [emitReady, activeComp?.id, registryVersion, compositions.length]);

  useEffect(() => {
    if (!embedMode || captureMode) return;
    postToParent({
      type: 'railframe:frame',
      frame: clampedFrame,
      playing: isPlaying,
    });
  }, [embedMode, captureMode, clampedFrame, isPlaying]);

  useEffect(() => {
    const seekImpl = async (nextFrame: number) => {
      const comp = activeComp;
      const limit = comp ? Math.max(0, comp.durationInFrames - 1) : 0;
      const bounded = Math.max(0, Math.min(Math.round(nextFrame), limit));
      flushSync(() => {
        setIsPlaying(false);
        setFrameState(bounded);
      });
      await waitForPaint(bounded, frameTasksRef.current);
      return {
        compositionId: comp?.id ?? '',
        frame: bounded,
        width: comp?.width ?? 1280,
        height: comp?.height ?? 720,
        durationInFrames: comp?.durationInFrames ?? 1,
        fps: comp?.fps ?? 30,
        ready: true,
      };
    };

    const bridge: RailframeBridge = {
      ready: true,
      version: '1.1',
      getManifest: () => buildManifest(),
      selectComposition: async (id: string, propsJson?: string) => {
        const target = compositions.find((c) => c.id === id) ?? compositions[0];
        let nextProps: Record<string, unknown> | null = null;
        if (propsJson && propsJson.trim() !== '') {
          const parsed = JSON.parse(propsJson);
          if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
            nextProps = parsed as Record<string, unknown>;
          }
        }
        discoveredAudioRef.current.clear();
        sequencesRef.current.clear();
        flushSync(() => {
          setIsPlaying(false);
          if (target) {
            setActiveId(target.id);
          }
          setPropsOverride(nextProps);
          setFrameState(0);
        });
        await waitForPaint(0, frameTasksRef.current);
        return {
          compositions: compositions.map((c) => ({
            id: c.id,
            title: c.title,
            kind: c.kind ?? 'composition',
            folder: c.folder ?? '',
            fps: c.fps,
            width: c.width,
            height: c.height,
            durationInFrames: c.durationInFrames,
            defaultProps: c.defaultProps,
          })),
          activeCompositionId: target?.id ?? '',
          frame: 0,
          fps: target?.fps ?? 30,
          width: target?.width ?? 1280,
          height: target?.height ?? 720,
          durationInFrames: target?.durationInFrames ?? 1,
          props: { ...(target?.defaultProps ?? {}), ...(nextProps ?? {}) },
          sequences: sortedSequences(),
          audioTracks: allAudioTracks(),
        };
      },
      seek: seekImpl,
      setCaptureMode: async (enabled: boolean) => {
        flushSync(() => {
          if (enabled) {
            setIsPlaying(false);
          }
          setCaptureModeState(enabled);
        });
        await waitForPaint(frame, frameTasksRef.current);
      },
      getAudioTracks: allAudioTracks,
      getSequences: sortedSequences,
    };

    window.__RAILFRAME__ = bridge;
    window.__railframeGetManifest = () => bridge.getManifest();
    window.__railframeSeek = seekImpl;

    const onMessage = (event: MessageEvent) => {
      const data = event.data;
      if (!data || typeof data !== 'object') return;
      if (data.protocol && data.protocol !== RAILFRAME_PROTOCOL) return;
      if (data.type === 'railframe:ping') {
        emitReady();
      } else if (data.type === 'railframe:seek' && typeof data.frame === 'number') {
        setIsPlaying(false);
        setFrame(data.frame);
      } else if (
        (data.type === 'railframe:setComposition' || data.type === 'railframe:select') &&
        typeof (data.id ?? data.compositionId) === 'string'
      ) {
        const targetId = String(data.id ?? data.compositionId);
        if (compositions.some((c) => c.id === targetId)) {
          setIsPlaying(false);
          setActiveId(targetId);
          setFrameState(0);
        }
        if (data.props && typeof data.props === 'object' && !Array.isArray(data.props)) {
          setPropsOverride(data.props as Record<string, unknown>);
        } else if (data.props === null) {
          setPropsOverride(null);
        }
      } else if (data.type === 'railframe:setProps') {
        if (data.props && typeof data.props === 'object' && !Array.isArray(data.props)) {
          setPropsOverride(data.props as Record<string, unknown>);
        } else if (data.props === null) {
          setPropsOverride(null);
        }
      } else if (data.type === 'railframe:setPlaybackRate' && typeof data.rate === 'number') {
        if (Number.isFinite(data.rate) && data.rate > 0) {
          setPlaybackRate(data.rate);
        }
      } else if (data.type === 'railframe:setLoop' && typeof data.loop === 'boolean') {
        setLoopEnabled(data.loop);
      } else if (data.type === 'railframe:setRange') {
        if (data.inFrame === null || data.outFrame === null) {
          setRange(null);
        } else if (typeof data.inFrame === 'number' && typeof data.outFrame === 'number') {
          setRange({ inFrame: data.inFrame, outFrame: data.outFrame });
        }
      } else if (data.type === 'railframe:setAudio') {
        if (typeof data.muted === 'boolean') setMasterMuted(data.muted);
        if (typeof data.volume === 'number' && Number.isFinite(data.volume)) {
          setMasterVolume(Math.max(0, Math.min(1, data.volume)));
        }
      } else if (data.type === 'railframe:setViewport') {
        setViewportOpts((prev) => ({
          zoom:
            data.zoom === 'fit' || data.zoom === '50' || data.zoom === '100'
              ? data.zoom
              : prev.zoom,
          checkerboard: typeof data.checkerboard === 'boolean' ? data.checkerboard : prev.checkerboard,
          guides: typeof data.guides === 'boolean' ? data.guides : prev.guides,
        }));
      } else if (data.type === 'railframe:play') {
        if (!captureMode) {
          setIsPlaying(true);
        }
      } else if (data.type === 'railframe:pause') {
        setIsPlaying(false);
      }
    };
    window.addEventListener('message', onMessage);
    return () => {
      window.removeEventListener('message', onMessage);
    };
  }, [activeComp, buildManifest, captureMode, compositions, emitReady, frame, setFrame, sortedSequences, allAudioTracks]);

  if (!activeComp) {
    return (
      <div style={{ padding: 32, color: '#a1a1aa' }}>
        No Railframe &lt;Composition&gt; or &lt;Still&gt; registered in src/Root.tsx.
      </div>
    );
  }

  const ActiveComponent = activeComp.component;
  const videoConfig: VideoConfig = {
    id: activeComp.id,
    title: activeComp.title,
    kind: activeComp.kind,
    folder: activeComp.folder,
    fps: activeComp.fps,
    width: activeComp.width,
    height: activeComp.height,
    durationInFrames: activeComp.durationInFrames,
    defaultProps: activeComp.defaultProps,
  };

  const safeGuides =
    !captureMode && viewportOpts.guides ? (
      <div
        style={{
          position: 'absolute',
          inset: 0,
          pointerEvents: 'none',
          zIndex: 9999,
        }}
      >
        <div
          style={{
            position: 'absolute',
            inset: '5%',
            border: '1px dashed rgba(255,255,255,0.45)',
          }}
        />
        <div
          style={{
            position: 'absolute',
            inset: '10%',
            border: '1px dashed rgba(139,107,255,0.7)',
          }}
        />
      </div>
    ) : null;

  const stage = (
    <RailframeContext.Provider
      value={{
        frame: clampedFrame,
        config: videoConfig,
        props: mergedProps,
        setFrame,
        isPlaying,
        captureMode,
        playbackRate,
        masterMuted,
        masterVolume,
      }}
    >
      <FrameTaskRegistryContext.Provider value={frameTaskRegistryValue}>
        <SequenceRegistryContext.Provider value={sequenceRegistryValue}>
          <AudioRegistryContext.Provider value={audioRegistryValue}>
            <div
              id="railframe-stage"
              data-composition={activeComp.id}
              data-frame={clampedFrame}
              style={{
                position: 'relative',
                width: activeComp.width,
                height: activeComp.height,
                overflow: 'hidden',
                backgroundColor: viewportOpts.checkerboard && !captureMode ? '#141418' : '#09090b',
                backgroundImage: viewportOpts.checkerboard && !captureMode ? CHECKERBOARD_BG : undefined,
                backgroundSize: viewportOpts.checkerboard && !captureMode ? '24px 24px' : undefined,
                backgroundPosition: viewportOpts.checkerboard && !captureMode ? '0 0, 0 12px, 12px -12px, -12px 0px' : undefined,
                flexShrink: 0,
              }}
            >
              <StageErrorBoundary
                resetKey={`${activeComp.id}:${JSON.stringify(mergedProps)}`}
                onError={(err) =>
                  postToParent({
                    type: 'railframe:error',
                    message: err.message,
                    stack: err.stack,
                  })
                }
              >
                <ActiveComponent {...mergedProps} />
              </StageErrorBoundary>
              {safeGuides}
            </div>
          </AudioRegistryContext.Provider>
        </SequenceRegistryContext.Provider>
      </FrameTaskRegistryContext.Provider>
    </RailframeContext.Provider>
  );

  if (captureMode) {
    return (
      <div
        style={{
          position: 'fixed',
          inset: 0,
          margin: 0,
          padding: 0,
          overflow: 'hidden',
          background: '#09090b',
        }}
      >
        {stage}
      </div>
    );
  }

  // Embed mode: self-scale inside the iframe so the parent Studio iframe needs
  // zero CSS transform (prevents Chrome compositing overflow & uneven borders).
  if (embedMode) {
    const pad = 12;
    const fitScale = Math.min(
      1,
      Math.max(0.05, (windowSize.w - pad * 2) / Math.max(activeComp.width, 1)),
      Math.max(0.05, (windowSize.h - pad * 2) / Math.max(activeComp.height, 1)),
    );
    const scale =
      viewportOpts.zoom === '50' ? 0.5 : viewportOpts.zoom === '100' ? 1 : fitScale;
    const scaledW = Math.round(activeComp.width * scale);
    const scaledH = Math.round(activeComp.height * scale);
    return (
      <div
        style={{
          position: 'fixed',
          inset: 0,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          overflow: viewportOpts.zoom === 'fit' ? 'hidden' : 'auto',
          background: '#09090b',
        }}
      >
        <div
          style={{
            width: scaledW,
            height: scaledH,
            position: 'relative',
            flexShrink: 0,
            overflow: 'hidden',
            boxShadow: '0 8px 32px rgba(0,0,0,0.45)',
          }}
        >
          <div
            style={{
              width: activeComp.width,
              height: activeComp.height,
              transform: `scale(${scale})`,
              transformOrigin: 'top left',
            }}
          >
            {stage}
          </div>
        </div>
      </div>
    );
  }

  return (
    <div
      style={{
        minHeight: '100vh',
        display: 'flex',
        flexDirection: 'column',
        alignItems: 'center',
        justifyContent: 'center',
        padding: 20,
        gap: 14,
        background: '#09090b',
        color: '#f4f4f5',
      }}
    >
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          gap: 12,
          width: '100%',
          maxWidth: activeComp.width,
          justifyContent: 'space-between',
          fontSize: 13,
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
          <strong style={{ fontWeight: 600 }}>Railframe Studio</strong>
          <select
            value={activeComp.id}
            onChange={(e) => {
              setIsPlaying(false);
              setActiveId(e.target.value);
              setFrameState(0);
            }}
            style={{
              background: '#18181b',
              color: '#f4f4f5',
              border: '1px solid #27272a',
              borderRadius: 6,
              padding: '4px 10px',
              fontSize: 13,
            }}
          >
            {compositions.map((c) => (
              <option key={c.id} value={c.id}>
                {c.folder ? `${c.folder} / ` : ''}
                {c.title} ({c.width}×{c.height}
                {c.kind === 'still' ? ' still' : ` @ ${c.fps}fps`})
              </option>
            ))}
          </select>
        </div>
        <div style={{ fontFamily: 'ui-monospace, monospace', color: '#a1a1aa' }}>
          Frame {clampedFrame} / {Math.max(0, activeComp.durationInFrames - 1)} ({(clampedFrame / Math.max(activeComp.fps, 1)).toFixed(2)}s)
        </div>
      </div>

      <div
        style={{
          maxWidth: '100%',
          overflow: 'auto',
          border: '1px solid #27272a',
          borderRadius: 8,
          boxShadow: '0 24px 60px rgba(0, 0, 0, 0.5)',
        }}
      >
        {stage}
      </div>

      {activeComp.durationInFrames > 1 && (
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 12,
            width: '100%',
            maxWidth: activeComp.width,
          }}
        >
          <button
            type="button"
            onClick={() => setIsPlaying((p) => !p)}
            style={{
              background: '#6b48e8',
              color: '#fff',
              border: 'none',
              borderRadius: 6,
              padding: '6px 14px',
              fontWeight: 600,
              fontSize: 13,
              cursor: 'pointer',
            }}
          >
            {isPlaying ? 'Pause' : 'Play'}
          </button>
          <input
            type="range"
            min={0}
            max={maxFrame}
            value={clampedFrame}
            onChange={(e) => {
              setIsPlaying(false);
              setFrame(Number(e.target.value));
            }}
            style={{ flex: 1 }}
          />
        </div>
      )}
    </div>
  );
};

export const StudioBridge = RailframeRoot;
