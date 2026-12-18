/**
 * Live chart, drawn on a canvas every frame.
 *
 * Smoothness comes from three things:
 *  1. Time-based x: the line scrolls continuously with the clock instead of stepping once per tick.
 *  2. Interpolation delay: we draw ~1 tick behind "now", so the head always lies *between* two known
 *     ticks and glides there; no extrapolation, no corrections.
 *  3. Followers: the y-range, colour and open line ease with smoothDamp, so rescaling never jumps.
 * No React state per frame; props are read from refs inside the loop.
 */
import { useEffect, useRef } from 'react'
import type { Tick } from '../api'
import { damped, isSettled, smoothDamp, type Damped } from '../designx/lib/motion'
import { clampDt } from '../designx/lib/time'
import { drawRocket } from './rocket'

interface Props {
  ticks: Tick[]
  openValue: number | null
  /** When the round locked (server ms): where the entry marker sits. */
  lockedAt?: number | null
  /** e.g. "Up ↑" — shown on the entry marker when the player has picked. */
  pickLabel?: string | null
  /** Server clock minus client clock, ms. */
  skew?: number
  tickMs?: number
  windowMs?: number
  /** Called every frame with the head value and its tone, so a live number can match the line exactly. */
  onHead?: (value: number, tone: Tone) => void
  /** The value the chart is pulled back toward: drawn as a faint "Middle" line, or an edge marker when off screen. */
  middle?: number | null
}

export type Tone = 'up' | 'down' | 'neutral'

const COLORS = {
  up: [193, 241, 98],      // --up
  down: [255, 155, 138],    // --down
  neutral: [248, 250, 252], // --text
} as const

const PAD_TOP = 18
const PAD_BOTTOM = 14
const PAD_RIGHT = 62 // room for the entry-value chip
const ACCENT = '193,241,98' // --accent: the entry point is "where you are"
const INK = '#10132a'

export function Chart({ ticks, openValue, lockedAt = null, pickLabel = null, skew = 0, tickMs = 400, windowMs = 30_000, onHead, middle = null }: Props) {
  const wrap = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const props = useRef({ ticks, openValue, lockedAt, pickLabel, skew, onHead, middle })
  props.current = { ticks, openValue, lockedAt, pickLabel, skew, onHead, middle }

  useEffect(() => {
    const el = canvas.current!
    const ctx = el.getContext('2d')!
    const reduced = matchMedia('(prefers-reduced-motion: reduce)').matches
    const delay = tickMs * 1.25

    let w = 0
    let h = 0
    let dpr = 1
    const resize = () => {
      const r = wrap.current!.getBoundingClientRect()
      dpr = Math.min(window.devicePixelRatio || 1, 2)
      w = r.width
      h = r.height
      el.width = Math.round(w * dpr)
      el.height = Math.round(h * dpr)
    }
    const ro = new ResizeObserver(resize)
    ro.observe(wrap.current!)
    resize()

    const lo: Damped = damped(NaN)
    const hi: Damped = damped(NaN)
    const rgb = COLORS.neutral.map(c => damped(c))
    const openAlpha = damped(0)
    const openY: Damped = damped(NaN)
    const tilt: Damped = damped(0)
    const thrust: Damped = damped(0.4)
    let phase = 0
    let prevHy = NaN

    let raf = 0
    let last = performance.now()
    let visible = true

    // Value at time t, linearly between the two ticks around it (held at the ends).
    const valueAt = (ts: Tick[], t: number) => {
      if (t >= ts[ts.length - 1].t) return ts[ts.length - 1].v
      for (let i = ts.length - 1; i > 0; i--) {
        if (ts[i - 1].t <= t) {
          const a = ts[i - 1]
          const b = ts[i]
          return a.v + (b.v - a.v) * ((t - a.t) / (b.t - a.t))
        }
      }
      return ts[0].v
    }

    const frame = (nowPerf: number) => {
      raf = 0
      const dt = clampDt((nowPerf - last) / 1000)
      last = nowPerf
      const { ticks: ts, openValue: ov, lockedAt: la, pickLabel: pl, skew: sk, onHead: head } = props.current
      if (ts.length >= 2 && w > 0) draw(ts, ov, la, pl, Date.now() + sk - delay, dt, head)
      if (visible) raf = requestAnimationFrame(frame)
    }

    // Rounded chip with text, clamped inside the canvas.
    const chip = (text: string, x: number, y: number, align: 'left' | 'center' | 'right') => {
      ctx.font = '600 11px "Inter Variable", system-ui, sans-serif'
      const tw = ctx.measureText(text).width
      const cw = tw + 14
      let cx = align === 'center' ? x - cw / 2 : align === 'right' ? x - cw : x
      cx = Math.max(2, Math.min(w - cw - 2, cx))
      ctx.beginPath()
      ctx.roundRect(cx, y - 10, cw, 20, 6)
      ctx.fillStyle = `rgb(${ACCENT})`
      ctx.fill()
      ctx.fillStyle = INK
      ctx.textBaseline = 'middle'
      ctx.fillText(text, cx + 7, y + 0.5)
    }

    const draw = (ts: Tick[], ov: number | null, la: number | null, pl: string | null, renderNow: number, dt: number,
      head?: (v: number, tone: Tone) => void) => {
      const st = (s: number) => (reduced ? 0 : s)
      const plotW = w - PAD_RIGHT
      const plotH = h - PAD_TOP - PAD_BOTTOM
      const t0 = renderNow - windowMs
      const xOf = (t: number) => ((t - t0) / windowMs) * plotW

      // Visible points: one before the window (so the line enters from the edge) up to the head.
      const pts: { t: number; v: number }[] = []
      for (let i = 0; i < ts.length; i++) {
        if (ts[i].t > renderNow) break
        if (ts[i].t >= t0 || (ts[i + 1] && ts[i + 1].t >= t0)) pts.push(ts[i])
      }
      const headV = valueAt(ts, renderNow)
      pts.push({ t: renderNow, v: headV })
      // Tone comes from the drawn head, not the latest tick, so number and line always agree.
      const tn: Tone = ov == null || headV.toFixed(2) === ov.toFixed(2) ? 'neutral' : headV > ov ? 'up' : 'down'
      head?.(headV, tn)

      // Range follows smoothly; first frame snaps.
      let mn = Infinity
      let mx = -Infinity
      for (const p of pts) { if (p.v < mn) mn = p.v; if (p.v > mx) mx = p.v }
      if (ov != null) { mn = Math.min(mn, ov); mx = Math.max(mx, ov) }
      const span = Math.max(mx - mn, 0.6)
      const tLo = mn - span * 0.18
      const tHi = mx + span * 0.18
      if (Number.isNaN(lo.value)) { lo.value = tLo; hi.value = tHi }
      smoothDamp(lo, tLo, st(0.45), dt)
      smoothDamp(hi, tHi, st(0.45), dt)
      const yOf = (v: number) => PAD_TOP + (1 - (v - lo.value) / (hi.value - lo.value)) * plotH

      const target = COLORS[tn]
      rgb.forEach((c, i) => smoothDamp(c, target[i], st(0.25), dt))
      const col = (a: number) => `rgba(${rgb[0].value | 0},${rgb[1].value | 0},${rgb[2].value | 0},${a})`

      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
      ctx.clearRect(0, 0, w, h)

      // Hairline grid.
      ctx.strokeStyle = 'rgba(255,255,255,0.05)'
      ctx.lineWidth = 1
      for (let i = 1; i <= 3; i++) {
        const y = Math.round(PAD_TOP + (plotH * i) / 4) + 0.5
        ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(plotW, y); ctx.stroke()
      }

      // Middle: where the chart is pulled back toward. A faint line when in view, else an edge marker
      // pointing to it (that's when the pull is strongest).
      const md = props.current.middle
      if (md != null) {
        ctx.font = '500 10.5px "Inter Variable", system-ui, sans-serif'
        ctx.textBaseline = 'middle'
        const my = yOf(md)
        if (my >= PAD_TOP && my <= h - PAD_BOTTOM) {
          const yy = Math.round(my) + 0.5
          ctx.strokeStyle = 'rgba(248,250,252,0.22)'
          ctx.setLineDash([2, 5])
          ctx.lineWidth = 1
          ctx.beginPath(); ctx.moveTo(0, yy); ctx.lineTo(plotW, yy); ctx.stroke()
          ctx.setLineDash([])
          ctx.fillStyle = 'rgba(248,250,252,0.5)'
          ctx.fillText(`Middle ${md}`, 6, yy - 8)
        } else {
          const above = my < PAD_TOP
          ctx.fillStyle = 'rgba(248,250,252,0.55)'
          ctx.fillText(`${above ? '↑' : '↓'} Middle ${md}`, 6, above ? 8 : h - 6)
        }
      }

      // Smooth path through midpoints (quadratic), so corners between ticks are rounded.
      const xy = pts.map(p => [xOf(p.t), yOf(p.v)] as const)
      const trace = () => {
        ctx.moveTo(xy[0][0], xy[0][1])
        for (let i = 1; i < xy.length - 1; i++) {
          const mx2 = (xy[i][0] + xy[i + 1][0]) / 2
          const my2 = (xy[i][1] + xy[i + 1][1]) / 2
          ctx.quadraticCurveTo(xy[i][0], xy[i][1], mx2, my2)
        }
        ctx.lineTo(xy[xy.length - 1][0], xy[xy.length - 1][1])
      }
      const [hx, hy] = xy[xy.length - 1]

      const fill = ctx.createLinearGradient(0, PAD_TOP, 0, h)
      fill.addColorStop(0, col(0.16))
      fill.addColorStop(1, col(0))
      ctx.beginPath(); trace(); ctx.lineTo(hx, h); ctx.lineTo(xy[0][0], h); ctx.closePath()
      ctx.fillStyle = fill
      ctx.fill()

      // Entry level follows the range smoothly and fades in at lock.
      smoothDamp(openAlpha, ov != null ? 1 : 0, st(0.18), dt)
      if (ov != null) {
        const ty = yOf(ov)
        if (Number.isNaN(openY.value) || openAlpha.value < 0.02) openY.value = ty
        smoothDamp(openY, ty, st(0.12), dt)
      }
      const showEntry = openAlpha.value > 0.01 && !Number.isNaN(openY.value)
      const ey = Math.round(openY.value) + 0.5

      // Gain / loss zone: between the line and the entry level since lock, tinted by direction.
      if (showEntry && ov != null && la != null && la < renderNow) {
        const zx = xOf(la)
        ctx.globalAlpha = openAlpha.value
        ctx.beginPath()
        ctx.moveTo(zx, ey)
        ctx.lineTo(zx, yOf(valueAt(ts, la)))
        for (let i = 0; i < xy.length; i++) if (pts[i].t > la) ctx.lineTo(xy[i][0], xy[i][1])
        ctx.lineTo(hx, ey)
        ctx.closePath()
        ctx.fillStyle = col(0.2)
        ctx.fill()
        ctx.globalAlpha = 1
      }

      ctx.beginPath(); trace()
      ctx.strokeStyle = col(1)
      ctx.lineWidth = 2
      ctx.lineJoin = 'round'
      ctx.lineCap = 'round'
      ctx.stroke()

      // Entry point: the level you're playing against, marked so it stands out.
      if (showEntry) {
        ctx.globalAlpha = openAlpha.value
        ctx.setLineDash([4, 4])
        ctx.strokeStyle = `rgba(${ACCENT},0.75)`
        ctx.lineWidth = 1.25
        ctx.beginPath(); ctx.moveTo(0, ey); ctx.lineTo(plotW, ey); ctx.stroke()
        ctx.setLineDash([])
        if (ov != null) chip(ov.toFixed(2), plotW + 6, ey, 'left')

        if (ov != null && la != null) {
          const ex = xOf(la)
          if (ex > -12) {
            // Lock moment: faint vertical, a ripple as it locks, then a ringed marker + label.
            ctx.strokeStyle = `rgba(${ACCENT},0.22)`
            ctx.lineWidth = 1
            ctx.beginPath(); ctx.moveTo(Math.round(ex) + 0.5, PAD_TOP); ctx.lineTo(Math.round(ex) + 0.5, h - PAD_BOTTOM); ctx.stroke()
            const since = renderNow - la
            if (!reduced && since >= 0 && since < 1400) {
              const p = since / 1400
              ctx.beginPath(); ctx.arc(ex, ey, 6 + p * 26, 0, Math.PI * 2)
              ctx.strokeStyle = `rgba(${ACCENT},${(1 - p) * 0.7})`
              ctx.lineWidth = 2
              ctx.stroke()
            }
            ctx.beginPath(); ctx.arc(ex, ey, 6.5, 0, Math.PI * 2)
            ctx.fillStyle = '#10132a'
            ctx.fill()
            ctx.strokeStyle = `rgb(${ACCENT})`
            ctx.lineWidth = 2.5
            ctx.stroke()
            ctx.beginPath(); ctx.arc(ex, ey, 2.5, 0, Math.PI * 2)
            ctx.fillStyle = `rgb(${ACCENT})`
            ctx.fill()
            // Label sits behind the marker (over the past), so it never covers the live head.
            const above = ey - 26 > 4
            chip(pl ? `Entry · ${pl}` : 'Entry', ex - 10, above ? ey - 22 : ey + 22, 'right')
          }
        }
        ctx.globalAlpha = 1
      }

      // Head: the Skyvult rocket, porthole on the line's end, tilted with the slope (eased, ±49°).
      // Thrust follows how fast the line moves: an idle burn when calm, a long flame on a sharp move.
      let k = xy.length - 2
      while (k > 0 && hx - xy[k][0] < 32) k--
      const [bx, by] = xy[Math.max(0, k)]
      const aim = Math.max(-49, Math.min(49, (Math.atan2(hy - by, Math.max(1, hx - bx)) * 180) / Math.PI))
      const speed = Number.isFinite(prevHy) && dt > 0 ? Math.abs(hy - prevHy) / dt : 0 // px per second
      prevHy = hy
      if (reduced) { tilt.value = aim; thrust.value = 0.35 }
      else {
        smoothDamp(tilt, aim, 0.3, dt)
        smoothDamp(thrust, Math.min(1, 0.3 + speed / 90), 0.25, dt)
        phase += dt * (1.1 + thrust.value * 1.6) // the exhaust beats faster under more thrust
      }
      const size = w < 600 ? 24 : 27
      drawRocket(ctx, hx, hy, tilt.value, size, phase, thrust.value, dpr)

      if (isSettled(openAlpha, 0, 1e-3) && ov == null) openY.value = NaN
    }

    const start = () => {
      if (!raf && visible) { last = performance.now(); raf = requestAnimationFrame(frame) }
    }
    const io = new IntersectionObserver(([e]) => {
      visible = e.isIntersecting && !document.hidden
      start()
    })
    io.observe(el)
    const onVis = () => { visible = !document.hidden; start() }
    document.addEventListener('visibilitychange', onVis)
    start()

    return () => {
      cancelAnimationFrame(raf)
      ro.disconnect()
      io.disconnect()
      document.removeEventListener('visibilitychange', onVis)
    }
  }, [tickMs, windowMs])

  return (
    <div ref={wrap} className="chart" role="img" aria-label="Live fictional chart">
      <canvas ref={canvas} />
    </div>
  )
}
