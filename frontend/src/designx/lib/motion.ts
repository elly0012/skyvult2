/**
 * DesignX motion system: named easing curves and frame-rate independent
 * followers that ease in AND out.
 *
 * Why not plain lerp? `x += (target - x) * k` is an exponential ease-out:
 * it starts at full speed the instant the target moves, so a button press or
 * a wheel notch feels like a jolt. `smoothDamp` is a critically damped spring:
 * it accelerates from rest (ease-in), never overshoots, decelerates into the
 * target (ease-out), and carries velocity across re-targets, so chained inputs
 * blend instead of restarting.
 */
import { cubicBezier } from './time';

/** Cubic-bezier control points, usable in Motion (`ease: EASE.outExpo`) and CSS. */
export const EASE = {
  /** Gentle default for UI state changes. */
  standard: [0.2, 0, 0, 1],
  /** Strong deceleration: things arriving on screen. */
  outExpo: [0.16, 1, 0.3, 1],
  /** Quick start, long settle: the accordion's authored curve. */
  outSnappy: [0.32, 0.72, 0, 1],
  /** Leaving the screen: slow start, fast exit. */
  inQuart: [0.5, 0, 0.75, 0],
  /** Symmetric, cinematic: scroll-driven wipes (the slider's authored curve). */
  inOutWipe: [0.86, 0, 0.07, 1],
  /** Symmetric, softer: morphs and crossfades. */
  inOutCubic: [0.65, 0, 0.35, 1],
} as const satisfies Record<string, readonly [number, number, number, number]>;

export type EaseName = keyof typeof EASE;

/** `cubic-bezier(...)` string for inline styles. */
export const cssEase = (name: EaseName) => `cubic-bezier(${EASE[name].join(', ')})`;

const solved = new Map<EaseName, (x: number) => number>();
/** Solved easing function for a named curve (cached). */
export function ease(name: EaseName): (x: number) => number {
  let fn = solved.get(name);
  if (!fn) {
    const [x1, y1, x2, y2] = EASE[name];
    fn = cubicBezier(x1, y1, x2, y2);
    solved.set(name, fn);
  }
  return fn;
}

/** Polynomial eases: cheap enough for per-particle use. */
export const easeInOutCubic = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);
export const smootherstep = (t: number) => t * t * t * (t * (t * 6 - 15) + 10);

/** Map t into a [start, end] window and clamp to 0…1 (for staggered timelines). */
export const windowed = (t: number, start: number, end: number) => Math.min(Math.max((t - start) / (end - start), 0), 1);

/** Spring presets for Motion (`transition={SPRING.soft}`). */
export const SPRING = {
  /** Small playful overshoot: icons, toggles. */
  pop: { type: 'spring', visualDuration: 0.45, bounce: 0.28 },
  /** No visible overshoot: layout and panels. */
  soft: { type: 'spring', visualDuration: 0.55, bounce: 0.08 },
} as const;

/** Mutable follower state: value plus its velocity (units per second). */
export interface Damped {
  value: number;
  velocity: number;
}

export const damped = (value = 0): Damped => ({ value, velocity: 0 });

/**
 * Critically damped follow (Game Programming Gems 4, ch. 1.10).
 * `smoothTime` is roughly the time to cover most of the distance; the motion
 * is ~98% complete after 3 × smoothTime. Frame-rate independent.
 */
export function smoothDamp(state: Damped, target: number, smoothTime: number, dt: number, maxSpeed = Infinity): number {
  if (dt <= 0) return state.value;
  const T = Math.max(1e-4, smoothTime);
  const omega = 2 / T;
  const x = omega * dt;
  const decay = 1 / (1 + x + 0.48 * x * x + 0.235 * x * x * x);
  const maxChange = maxSpeed * T;
  const change = Math.min(Math.max(state.value - target, -maxChange), maxChange);
  const clampedTarget = state.value - change;
  const temp = (state.velocity + omega * change) * dt;
  state.velocity = (state.velocity - omega * temp) * decay;
  let out = clampedTarget + (change + temp) * decay;
  // Never overshoot the real target.
  if (target - state.value > 0 === out > target) {
    out = target;
    state.velocity = 0;
  }
  state.value = out;
  return out;
}

/** True once a follower is at rest on its target. */
export const isSettled = (state: Damped, target: number, epsilon: number) =>
  Math.abs(target - state.value) < epsilon && Math.abs(state.velocity) < epsilon * 10;
