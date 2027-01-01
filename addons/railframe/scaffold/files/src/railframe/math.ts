export type ExtrapolateType = 'clamp' | 'extend' | 'identity';

export interface InterpolateOptions {
  extrapolateLeft?: ExtrapolateType;
  extrapolateRight?: ExtrapolateType;
  easing?: (t: number) => number;
}

const cubicBezier =
  (x1: number, y1: number, x2: number, y2: number) =>
  (t: number): number => {
    if (t <= 0) return 0;
    if (t >= 1) return 1;
    const sampleX = (u: number) =>
      3 * (1 - u) * (1 - u) * u * x1 + 3 * (1 - u) * u * u * x2 + u * u * u;
    const sampleY = (u: number) =>
      3 * (1 - u) * (1 - u) * u * y1 + 3 * (1 - u) * u * u * y2 + u * u * u;
    let lo = 0;
    let hi = 1;
    for (let i = 0; i < 16; i++) {
      const mid = (lo + hi) / 2;
      if (sampleX(mid) < t) lo = mid;
      else hi = mid;
    }
    return sampleY((lo + hi) / 2);
  };

const bounceOut = (t: number): number => {
  const n1 = 7.5625;
  const d1 = 2.75;
  if (t < 1 / d1) return n1 * t * t;
  if (t < 2 / d1) {
    const u = t - 1.5 / d1;
    return n1 * u * u + 0.75;
  }
  if (t < 2.5 / d1) {
    const u = t - 2.25 / d1;
    return n1 * u * u + 0.9375;
  }
  const u = t - 2.625 / d1;
  return n1 * u * u + 0.984375;
};

export const Easing = {
  linear: (t: number): number => t,
  ease: cubicBezier(0.25, 0.1, 0.25, 1),
  easeIn: (t: number): number => t * t * t,
  easeOut: (t: number): number => 1 - Math.pow(1 - t, 3),
  easeInOut: (t: number): number =>
    t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2,
  quad: (t: number): number => t * t,
  cubic: (t: number): number => t * t * t,
  poly:
    (n: number) =>
    (t: number): number =>
      Math.pow(t, n),
  sin: (t: number): number => 1 - Math.cos((t * Math.PI) / 2),
  circle: (t: number): number => 1 - Math.sqrt(Math.max(0, 1 - t * t)),
  exp: (t: number): number => (t === 0 ? 0 : Math.pow(2, 10 * t - 10)),
  elastic:
    (bounciness = 1) =>
    (t: number): number => {
      const p = bounciness * Math.PI;
      return 1 - Math.pow(Math.cos((t * Math.PI) / 2), 3) * Math.cos(t * p);
    },
  bounce: (t: number): number => 1 - bounceOut(1 - t),
  back:
    (s = 1.70158) =>
    (t: number): number => {
      const c3 = s + 1;
      return c3 * t * t * t - s * t * t;
    },
  in:
    (fn: (t: number) => number) =>
    (t: number): number =>
      fn(t),
  out:
    (fn: (t: number) => number) =>
    (t: number): number =>
      1 - fn(1 - t),
  inOut:
    (fn: (t: number) => number) =>
    (t: number): number =>
      t < 0.5 ? fn(t * 2) / 2 : 1 - fn((1 - t) * 2) / 2,
  bezier: cubicBezier,
  cubicBezier,
};

export function interpolate(
  input: number,
  inputRange: readonly number[],
  outputRange: readonly number[],
  options: InterpolateOptions = {},
): number {
  if (inputRange.length !== outputRange.length || inputRange.length < 2) {
    throw new Error('interpolate requires inputRange and outputRange of equal length >= 2');
  }
  const extrapolateLeft = options.extrapolateLeft ?? 'extend';
  const extrapolateRight = options.extrapolateRight ?? 'extend';
  const easing = options.easing ?? Easing.linear;

  let segment = 0;
  for (let i = 1; i < inputRange.length - 1; i++) {
    if (input >= inputRange[i]) {
      segment = i;
    }
  }

  const inMin = inputRange[segment];
  const inMax = inputRange[segment + 1];
  const outMin = outputRange[segment];
  const outMax = outputRange[segment + 1];

  if (input < inputRange[0]) {
    if (extrapolateLeft === 'identity') return input;
    if (extrapolateLeft === 'clamp') return outputRange[0];
  }
  if (input > inputRange[inputRange.length - 1]) {
    if (extrapolateRight === 'identity') return input;
    if (extrapolateRight === 'clamp') return outputRange[outputRange.length - 1];
  }

  if (inMax === inMin) {
    return outMin;
  }

  let progress = (input - inMin) / (inMax - inMin);
  if (progress >= 0 && progress <= 1) {
    progress = easing(progress);
  }
  return outMin + progress * (outMax - outMin);
}

type RGBA = [number, number, number, number];

function parseColor(raw: string): RGBA {
  const s = raw.trim();
  if (s.startsWith('#')) {
    const hex = s.slice(1);
    if (hex.length === 3 || hex.length === 4) {
      const r = parseInt(hex[0] + hex[0], 16);
      const g = parseInt(hex[1] + hex[1], 16);
      const b = parseInt(hex[2] + hex[2], 16);
      const a = hex.length === 4 ? parseInt(hex[3] + hex[3], 16) / 255 : 1;
      return [r, g, b, a];
    }
    if (hex.length === 6 || hex.length === 8) {
      const r = parseInt(hex.slice(0, 2), 16);
      const g = parseInt(hex.slice(2, 4), 16);
      const b = parseInt(hex.slice(4, 6), 16);
      const a = hex.length === 8 ? parseInt(hex.slice(6, 8), 16) / 255 : 1;
      return [r, g, b, a];
    }
  }
  const m = /^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)(?:\s*,\s*([\d.]+))?\s*\)$/i.exec(s);
  if (m) {
    return [
      Number(m[1]),
      Number(m[2]),
      Number(m[3]),
      m[4] !== undefined ? Number(m[4]) : 1,
    ];
  }
  throw new Error(`interpolateColors: unsupported color format "${raw}"`);
}

/**
 * Clean-room color interpolation supporting #rgb, #rrggbb, #rrggbbaa, rgb(), and rgba().
 */
export function interpolateColors(
  input: number,
  inputRange: readonly number[],
  outputColors: readonly string[],
): string {
  if (inputRange.length !== outputColors.length || inputRange.length < 2) {
    throw new Error('interpolateColors requires inputRange and outputColors of equal length >= 2');
  }
  const parsed = outputColors.map(parseColor);
  const opts = { extrapolateLeft: 'clamp' as const, extrapolateRight: 'clamp' as const };
  const r = Math.round(interpolate(input, inputRange, parsed.map((c) => c[0]), opts));
  const g = Math.round(interpolate(input, inputRange, parsed.map((c) => c[1]), opts));
  const b = Math.round(interpolate(input, inputRange, parsed.map((c) => c[2]), opts));
  const a = interpolate(input, inputRange, parsed.map((c) => c[3]), opts);
  const clampedR = Math.max(0, Math.min(255, r));
  const clampedG = Math.max(0, Math.min(255, g));
  const clampedB = Math.max(0, Math.min(255, b));
  const clampedA = Math.max(0, Math.min(1, a));
  if (clampedA >= 0.999) {
    return `rgb(${clampedR}, ${clampedG}, ${clampedB})`;
  }
  return `rgba(${clampedR}, ${clampedG}, ${clampedB}, ${clampedA.toFixed(3)})`;
}

export interface SpringConfig {
  damping?: number;
  stiffness?: number;
  mass?: number;
  overshootClamping?: boolean;
}

export interface SpringOptions {
  frame: number;
  fps: number;
  config?: SpringConfig;
  from?: number;
  to?: number;
  delay?: number;
  durationInFrames?: number;
}

export function spring({
  frame,
  fps,
  config = {},
  from = 0,
  to = 1,
  delay = 0,
  durationInFrames,
}: SpringOptions): number {
  const effectiveFrame = frame - delay;
  if (effectiveFrame <= 0) {
    return from;
  }
  if (durationInFrames !== undefined && durationInFrames > 0 && effectiveFrame >= durationInFrames) {
    return to;
  }

  const damping = config.damping ?? 14;
  const stiffness = config.stiffness ?? 120;
  const mass = config.mass ?? 1;
  const overshootClamping = config.overshootClamping ?? false;

  // Fixed-timestep integration for strict determinism on arbitrary frame seeks.
  const substeps = 4;
  const totalSeconds =
    durationInFrames !== undefined && durationInFrames > 0
      ? (effectiveFrame / durationInFrames) * 1.25
      : effectiveFrame / Math.max(fps, 1);
  const steps = Math.max(1, Math.round(effectiveFrame * substeps));
  const dt = totalSeconds / steps;

  let x = 0;
  let v = 0;
  for (let i = 0; i < steps; i++) {
    const force = -stiffness * (x - 1) - damping * v;
    const accel = force / mass;
    v += accel * dt;
    x += v * dt;
    if (overshootClamping && x > 1) {
      x = 1;
      v = 0;
    }
  }

  if (Math.abs(1 - x) < 0.0005 && Math.abs(v) < 0.0005) {
    x = 1;
  }
  return from + x * (to - from);
}

/**
 * Estimates how many frames a spring takes to settle within threshold of 1.
 */
export function measureSpring({
  fps,
  config = {},
  threshold = 0.005,
}: {
  fps: number;
  config?: SpringConfig;
  threshold?: number;
}): number {
  const maxFrames = Math.max(1, Math.round(fps * 10));
  let settled = 0;
  for (let f = 1; f <= maxFrames; f++) {
    const val = spring({ frame: f, fps, config });
    if (Math.abs(1 - val) <= threshold) {
      settled++;
      if (settled >= 3) return f;
    } else {
      settled = 0;
    }
  }
  return maxFrames;
}

export function random(seed: string | number): number {
  const str = String(seed);
  let h = 2166136261;
  for (let i = 0; i < str.length; i++) {
    h ^= str.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  h ^= h >>> 16;
  h = Math.imul(h, 0x85ebca6b);
  h ^= h >>> 13;
  h = Math.imul(h, 0xc2b2ae35);
  h ^= h >>> 16;
  return (h >>> 0) / 4294967296;
}
