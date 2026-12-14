/**
 * Waiting, made satisfying. Everything here is CSS-driven from one clock (the phase end time), so it is
 * smooth on the compositor, needs no per-frame React state, and picks up mid-way after a re-render.
 *
 *  Beads     one bead per second; each fills smoothly, then "clicks" (a small pop) when it completes.
 *  Rolling   digits roll up into place when the number changes.
 *  WaitRing  a ring fills around your pick while a comet rides its leading edge.
 *  CountUp   eases a number from 0 to its value (DesignX outExpo).
 *  Burst     a ring of sparks for the reveal.
 */
import { useEffect, useMemo, useRef, type ReactNode } from 'react'
import { ease } from '../designx/lib/motion'

/** One bead per second of the phase. `endsAt` is server time; `skew` = server − client. */
export function Beads({ total, endsAt, skew, tone = 'neutral' }: {
  total: number; endsAt: number; skew: number; tone?: 'neutral' | 'locked' | 'settled'
}) {
  // Measured once per phase: recomputing on re-render would shift running animations and stutter.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const elapsed = useMemo(() => Math.max(0, total * 1000 - Math.max(0, endsAt - (Date.now() + skew))), [endsAt, total])
  return (
    <div className={`beads beads--${tone}`} role="presentation" key={endsAt}>
      {Array.from({ length: total }, (_, i) => {
        const delay = i * 1000 - elapsed // negative = already part-way through
        return (
          <span key={i} className="bead" style={{ ['--d' as string]: `${delay}ms`, ['--pop' as string]: `${delay + 1000}ms` }}>
            <i />
          </span>
        )
      })}
    </div>
  )
}

/** A number whose digits roll up into place on change. */
export function Rolling({ value, className }: { value: number | string; className?: string }) {
  return (
    <span className={`rolling ${className ?? ''}`}>
      <span key={String(value)} className="rolling__in">{value}</span>
    </span>
  )
}

/** Ring that fills over the remaining time, with a comet at its head and `children` in the middle. */
export function WaitRing({ endsAt, totalMs, skew = 0, size = 76, children }: {
  endsAt: number; totalMs: number; skew?: number; size?: number; children?: ReactNode
}) {
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const remaining = useMemo(() => Math.max(0, endsAt - (Date.now() + skew)), [endsAt])
  const from = Math.min(1, Math.max(0, 1 - remaining / totalMs))
  const r = 44
  const c = 2 * Math.PI * r
  const vars = {
    ['--c' as string]: c,
    ['--from' as string]: from,
    ['--dur' as string]: `${remaining}ms`,
    ['--rot-from' as string]: `${from * 360}deg`,
  }
  return (
    <span className="wait-ring" style={{ width: size, height: size, ...vars }} key={endsAt}>
      <svg viewBox="0 0 100 100" aria-hidden="true">
        <circle className="wait-ring__track" cx="50" cy="50" r={r} />
        <circle className="wait-ring__fill" cx="50" cy="50" r={r} strokeDasharray={c} />
        <g className="wait-ring__comet"><circle cx="50" cy={50 - r} r="4.5" /></g>
      </svg>
      <span className="wait-ring__center">{children}</span>
    </span>
  )
}

/** Eases from 0 to `value` once, writing text directly (no re-render per frame). */
export function CountUp({ value, format, ms = 900 }: { value: number; format: (n: number) => string; ms?: number }) {
  const el = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    const node = el.current!
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) { node.textContent = format(value); return }
    const curve = ease('outExpo')
    const start = performance.now()
    let raf = 0
    const frame = (t: number) => {
      const p = Math.min(1, (t - start) / ms)
      node.textContent = format(value * curve(p))
      if (p < 1) raf = requestAnimationFrame(frame)
    }
    raf = requestAnimationFrame(frame)
    return () => cancelAnimationFrame(raf)
  }, [value, format, ms])
  return <span ref={el}>{format(0)}</span>
}

/** Sparks flying outward from the centre of the parent (which must be position: relative). */
export function Burst({ count = 10, tone = 'neutral' }: { count?: number; tone?: 'up' | 'down' | 'neutral' }) {
  return (
    <span className={`burst burst--${tone}`} aria-hidden="true">
      {Array.from({ length: count }, (_, i) => (
        <i key={i} style={{ ['--a' as string]: `${(360 / count) * i}deg`, ['--dist' as string]: `${46 + (i % 3) * 10}px` }} />
      ))}
    </span>
  )
}
