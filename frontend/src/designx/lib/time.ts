/** Frame-rate independence helpers. Reference constants are per 60 Hz frame. */

/** Longest step a simulation may integrate (tab resume, breakpoints). */
export const MAX_DT = 1 / 20;

export const clampDt = (dt: number, max = MAX_DT) => Math.min(Math.max(dt, 0), max);

/** Convert a per-frame lerp factor `a` at 60 Hz to the factor for `dt` seconds. */
export const lerpFactor = (a: number, dt: number) => 1 - Math.pow(1 - a, dt * 60);

/** Convert a per-frame multiplicative decay `k` (e.g. friction .75) to `dt`. */
export const decayFactor = (k: number, dt: number) => Math.pow(k, dt * 60);

/** Frames elapsed at the 60 Hz reference for `dt` seconds. */
export const frames = (dt: number) => dt * 60;

export const clamp = (v: number, lo: number, hi: number) => Math.min(Math.max(v, lo), hi);

export const lerp = (a: number, b: number, t: number) => a + (b - a) * t;

/** Positive modulo: posMod(-1, 5) === 4. */
export const posMod = (a: number, n: number) => ((a % n) + n) % n;

export const fract = (v: number) => v - Math.floor(v);

/** Deterministic PRNG (mulberry32) for reproducible fixtures. */
export function mulberry32(seed: number) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/**
 * CSS-style cubic-bezier easing (x1,y1,x2,y2), solved with Newton + bisection.
 * Used to shape scroll-driven segments locally with the reference curves.
 */
export function cubicBezier(x1: number, y1: number, x2: number, y2: number) {
  const cx = 3 * x1;
  const bx = 3 * (x2 - x1) - cx;
  const ax = 1 - cx - bx;
  const cy = 3 * y1;
  const by = 3 * (y2 - y1) - cy;
  const ay = 1 - cy - by;
  const sx = (t: number) => ((ax * t + bx) * t + cx) * t;
  const sy = (t: number) => ((ay * t + by) * t + cy) * t;
  const dx = (t: number) => (3 * ax * t + 2 * bx) * t + cx;
  return (x: number) => {
    if (x <= 0) return 0;
    if (x >= 1) return 1;
    let t = x;
    for (let i = 0; i < 8; i++) {
      const e = sx(t) - x;
      if (Math.abs(e) < 1e-6) return sy(t);
      const d = dx(t);
      if (Math.abs(d) < 1e-6) break;
      t -= e / d;
    }
    let lo = 0;
    let hi = 1;
    t = x;
    for (let i = 0; i < 40; i++) {
      const v = sx(t);
      if (Math.abs(v - x) < 1e-6) break;
      if (v < x) lo = t;
      else hi = t;
      t = (lo + hi) / 2;
    }
    return sy(t);
  };
}
