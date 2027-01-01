import React, { useContext, useEffect, useId, useRef } from 'react';
import {
  AudioRegistryContext,
  continueRender,
  delayRender,
  FrameTaskRegistryContext,
  RailframeContext,
  SequenceMetaContext,
  useCurrentFrame,
  useVideoConfig,
} from './context';

/**
 * Normalizes a public/ asset path (e.g. "logo.png" or "/audio/intro.mp3")
 * against the Vite base URL so compositions work in preview and export.
 */
export function staticFile(path: string): string {
  const cleaned = path.replace(/^\/+/, '');
  const base =
    (typeof import.meta !== 'undefined' &&
      (import.meta as unknown as { env?: { BASE_URL?: string } }).env?.BASE_URL) ||
    '/';
  const normalizedBase = base.endsWith('/') ? base : `${base}/`;
  return `${normalizedBase}${cleaned}`;
}

export type VolumeProp = number | ((frame: number) => number);

function resolveVolume(vol: VolumeProp | undefined, frame: number): number {
  if (typeof vol === 'function') {
    const v = vol(frame);
    return Number.isFinite(v) ? Math.max(0, Math.min(1, v)) : 0;
  }
  const v = vol ?? 1;
  return Number.isFinite(v) ? Math.max(0, Math.min(1, v)) : 1;
}

function sampleVolumeCurve(
  vol: VolumeProp | undefined,
  durationFrames: number,
  maxSamples = 128,
): { baseVolume: number; samples?: number[] } {
  if (typeof vol !== 'function') {
    return { baseVolume: resolveVolume(vol, 0) };
  }
  const total = Math.max(1, durationFrames);
  const count = Math.min(maxSamples, total);
  const samples: number[] = [];
  let sum = 0;
  for (let i = 0; i < count; i++) {
    const f = count === 1 ? 0 : Math.round((i / (count - 1)) * (total - 1));
    const v = resolveVolume(vol, f);
    samples.push(Number(v.toFixed(4)));
    sum += v;
  }
  return {
    baseVolume: count > 0 ? Number((sum / count).toFixed(4)) : 1,
    samples,
  };
}

export interface AudioProps {
  src: string;
  name?: string;
  startFrom?: number;
  endAt?: number;
  volume?: VolumeProp;
  playbackRate?: number;
  muted?: boolean;
  loop?: boolean;
}

export type AudioTrackProps = AudioProps;

export const Audio: React.FC<AudioProps> = ({
  src,
  name,
  startFrom = 0,
  endAt,
  volume = 1,
  playbackRate = 1,
  muted = false,
  loop = false,
}) => {
  const id = useId();
  const registry = useContext(AudioRegistryContext);
  const rootCtx = useContext(RailframeContext);
  const seqMeta = useContext(SequenceMetaContext);
  const frame = useCurrentFrame();
  const { fps, durationInFrames: compDuration } = useVideoConfig();
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const captureMode = rootCtx?.captureMode ?? false;
  const isPlaying = rootCtx?.isPlaying ?? false;
  const globalRate = rootCtx?.playbackRate ?? 1;
  const masterMuted = rootCtx?.masterMuted ?? false;
  const masterVolume = rootCtx?.masterVolume ?? 1;

  const trackDuration = seqMeta.durationInFrames ?? Math.max(1, compDuration - seqMeta.from);
  const effectiveVol = muted ? 0 : resolveVolume(volume, frame);
  const isVolumeFn = typeof volume === 'function';

  useEffect(() => {
    if (!registry || muted) return;
    const { baseVolume, samples } = sampleVolumeCurve(volume, trackDuration);
    return registry.registerTrack({
      id,
      name,
      src,
      startFrame: seqMeta.from,
      durationInFrames: seqMeta.durationInFrames,
      startFrom,
      endAt,
      volume: baseVolume,
      volumeSamples: samples,
      playbackRate,
      loop,
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [registry, id, name, src, seqMeta.from, seqMeta.durationInFrames, startFrom, endAt, isVolumeFn, muted, loop, playbackRate, trackDuration]);

  useEffect(() => {
    const el = audioRef.current;
    if (!el) return;
    if (captureMode || muted || masterMuted) {
      el.muted = true;
      el.pause();
      return;
    }
    el.muted = false;
    el.volume = Math.max(0, Math.min(1, effectiveVol * masterVolume));
    el.loop = loop;
    el.playbackRate = Math.max(0.25, Math.min(4, playbackRate * globalRate));

    const effectiveEnd = endAt !== undefined ? Math.min(endAt, seqMeta.durationInFrames ?? endAt) : undefined;
    const withinRange = frame >= 0 && (effectiveEnd === undefined || frame < effectiveEnd);
    const expectedSeconds = Math.max(0, ((frame + startFrom) / Math.max(fps, 1)) * playbackRate);

    if (Math.abs(el.currentTime - expectedSeconds) > 0.25) {
      try {
        el.currentTime = expectedSeconds;
      } catch {
        // Ignore until metadata loads.
      }
    }

    if (isPlaying && withinRange) {
      if (el.paused) {
        void el.play().catch(() => {});
      }
    } else if (!el.paused) {
      el.pause();
    }
  }, [captureMode, muted, masterMuted, masterVolume, isPlaying, globalRate, playbackRate, frame, fps, startFrom, endAt, seqMeta.durationInFrames, effectiveVol, loop]);

  if (captureMode) {
    return null;
  }

  return <audio ref={audioRef} src={src} preload="auto" style={{ display: 'none' }} />;
};

export const AudioTrack = Audio;

export interface VideoProps extends Omit<React.VideoHTMLAttributes<HTMLVideoElement>, 'src' | 'muted' | 'loop'> {
  src: string;
  name?: string;
  startFrom?: number;
  endAt?: number;
  playbackRate?: number;
  volume?: VolumeProp;
  muted?: boolean;
  loop?: boolean;
}

/**
 * Deterministic <Video> and <OffthreadVideo> components.
 * In preview mode, stays synchronized with the timeline frame and play state.
 * In deterministic capture mode (?railframeRender=1), holds delayRender() until
 * metadata loads and registers a frame task so every __railframeSeek(frame)
 * awaits exact HTMLVideoElement seek + frame paint before Playwright screenshots.
 */
export const Video: React.FC<VideoProps> = ({
  src,
  name,
  startFrom = 0,
  endAt,
  playbackRate = 1,
  volume = 1,
  muted = false,
  loop = false,
  style,
  ...rest
}) => {
  const id = useId();
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const readyHandleRef = useRef<number | null>(null);
  const registry = useContext(AudioRegistryContext);
  const frameTaskRegistry = useContext(FrameTaskRegistryContext);
  const rootCtx = useContext(RailframeContext);
  const seqMeta = useContext(SequenceMetaContext);
  const frame = useCurrentFrame();
  const { fps, durationInFrames: compDuration } = useVideoConfig();

  const captureMode = rootCtx?.captureMode ?? false;
  const isPlaying = rootCtx?.isPlaying ?? false;
  const globalRate = rootCtx?.playbackRate ?? 1;
  const masterMuted = rootCtx?.masterMuted ?? false;
  const masterVolume = rootCtx?.masterVolume ?? 1;
  const trackDuration = seqMeta.durationInFrames ?? Math.max(1, compDuration - seqMeta.from);
  const effectiveVol = muted ? 0 : resolveVolume(volume, frame);
  const isVolumeFn = typeof volume === 'function';

  // Hold render readiness until video data is decoded.
  useEffect(() => {
    if (!src) return;
    const el = videoRef.current;
    if (el && el.readyState >= 2) return;
    const handle = delayRender(`Video:${src}`);
    readyHandleRef.current = handle;
    const finish = () => {
      if (readyHandleRef.current !== null) {
        continueRender(readyHandleRef.current);
        readyHandleRef.current = null;
      }
    };
    const timer = window.setTimeout(finish, 8000);
    return () => {
      window.clearTimeout(timer);
      finish();
    };
  }, [src]);

  // Register embedded video audio track for WebCodecs export when unmuted.
  useEffect(() => {
    if (!registry || muted) return;
    const { baseVolume, samples } = sampleVolumeCurve(volume, trackDuration);
    return registry.registerTrack({
      id: `video-audio:${id}`,
      name,
      src,
      startFrame: seqMeta.from,
      durationInFrames: seqMeta.durationInFrames,
      startFrom,
      endAt,
      volume: baseVolume,
      volumeSamples: samples,
      playbackRate,
      loop,
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [registry, id, name, src, seqMeta.from, seqMeta.durationInFrames, startFrom, endAt, isVolumeFn, muted, loop, playbackRate, trackDuration]);

  // Deterministic frame-seek task used by Playwright capture mode.
  useEffect(() => {
    if (!frameTaskRegistry) return;
    return frameTaskRegistry.registerFrameTask(async (globalFrame: number) => {
      const el = videoRef.current;
      if (!el) return;
      el.pause();
      el.muted = true;
      const localFrame = Math.max(0, globalFrame - seqMeta.from);
      if (endAt !== undefined && localFrame >= endAt) return;
      const rawSeconds = Math.max(0, ((localFrame + startFrom) / Math.max(fps, 1)) * playbackRate);
      const duration = Number.isFinite(el.duration) && el.duration > 0 ? el.duration : undefined;
      const targetTime = duration
        ? loop
          ? rawSeconds % duration
          : Math.min(rawSeconds, Math.max(0, duration - 0.001))
        : rawSeconds;

      if (Math.abs(el.currentTime - targetTime) < 0.008 && el.readyState >= 2) {
        return;
      }

      await new Promise<void>((resolve) => {
        let settled = false;
        const done = () => {
          if (settled) return;
          settled = true;
          el.removeEventListener('seeked', onSeeked);
          el.removeEventListener('error', done);
          window.clearTimeout(timer);
          resolve();
        };
        const onSeeked = () => {
          const rvfc = (el as HTMLVideoElement & {
            requestVideoFrameCallback?: (cb: () => void) => number;
          }).requestVideoFrameCallback;
          if (typeof rvfc === 'function') {
            rvfc.call(el, done);
          } else {
            done();
          }
        };
        const timer = window.setTimeout(done, 1500);
        el.addEventListener('seeked', onSeeked, { once: true });
        el.addEventListener('error', done, { once: true });
        try {
          el.currentTime = targetTime;
        } catch {
          done();
        }
      });
    });
  }, [frameTaskRegistry, seqMeta.from, startFrom, endAt, fps, playbackRate, loop]);

  // Interactive preview playback sync.
  useEffect(() => {
    const el = videoRef.current;
    if (!el || captureMode) return;
    el.muted = muted || masterMuted;
    el.volume = Math.max(0, Math.min(1, effectiveVol * masterVolume));
    el.loop = loop;
    el.playbackRate = Math.max(0.25, Math.min(4, playbackRate * globalRate));

    const effectiveEnd = endAt !== undefined ? Math.min(endAt, seqMeta.durationInFrames ?? endAt) : undefined;
    const withinRange = frame >= 0 && (effectiveEnd === undefined || frame < effectiveEnd);
    const rawSeconds = Math.max(0, ((frame + startFrom) / Math.max(fps, 1)) * playbackRate);
    const duration = Number.isFinite(el.duration) && el.duration > 0 ? el.duration : undefined;
    const expectedSeconds = duration
      ? loop
        ? rawSeconds % duration
        : Math.min(rawSeconds, Math.max(0, duration - 0.001))
      : rawSeconds;

    if (!isPlaying) {
      if (!el.paused) el.pause();
      if (Math.abs(el.currentTime - expectedSeconds) > 0.02) {
        try {
          el.currentTime = expectedSeconds;
        } catch {
          // Ignore until metadata loads.
        }
      }
      return;
    }

    if (Math.abs(el.currentTime - expectedSeconds) > 0.35) {
      try {
        el.currentTime = expectedSeconds;
      } catch {
        // Ignore until metadata loads.
      }
    }
    if (withinRange) {
      if (el.paused) {
        void el.play().catch(() => {});
      }
    } else if (!el.paused) {
      el.pause();
    }
  }, [captureMode, muted, masterMuted, masterVolume, isPlaying, globalRate, playbackRate, frame, fps, startFrom, endAt, seqMeta.durationInFrames, effectiveVol, loop]);

  const finishLoad = () => {
    if (readyHandleRef.current !== null) {
      const h = readyHandleRef.current;
      readyHandleRef.current = null;
      continueRender(h);
    }
  };

  return (
    <video
      {...rest}
      ref={videoRef}
      src={src}
      playsInline
      preload="auto"
      muted={captureMode || muted || masterMuted}
      style={style}
      onLoadedData={(e) => {
        finishLoad();
        rest.onLoadedData?.(e);
      }}
      onError={(e) => {
        finishLoad();
        rest.onError?.(e);
      }}
    />
  );
};

export const OffthreadVideo = Video;

export type ImgProps = React.ImgHTMLAttributes<HTMLImageElement>;

export const Img: React.FC<ImgProps> = ({ src, onLoad, onError, ...rest }) => {
  const handleRef = useRef<number | null>(null);

  useEffect(() => {
    if (!src) return;
    const handle = delayRender(`Img:${src}`);
    handleRef.current = handle;
    return () => {
      if (handleRef.current !== null) {
        continueRender(handleRef.current);
        handleRef.current = null;
      }
    };
  }, [src]);

  const finish = () => {
    if (handleRef.current !== null) {
      const h = handleRef.current;
      handleRef.current = null;
      continueRender(h);
    }
  };

  return (
    <img
      {...rest}
      src={src}
      onLoad={(e) => {
        const img = e.currentTarget;
        if (typeof img.decode === 'function') {
          void img.decode().catch(() => {}).finally(finish);
        } else {
          finish();
        }
        onLoad?.(e);
      }}
      onError={(e) => {
        finish();
        onError?.(e);
      }}
    />
  );
};
