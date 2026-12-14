/**
 * The Skyvult rocket, drawn on a canvas. Shapes and colours are ported 1:1 from the Skyvult-Rocket
 * pack (SkyvultChart.tsx → Rocket). Coordinates are relative to the tip of the line: the window
 * (centre of the porthole) sits exactly on (0, 0). The sprite is 192 units wide.
 *
 *   phase   exhaust cycle (any number; 1 = one full beat)
 *   thrust  0..1: flame length (idle burn → full burn)
 */
const INK = '#10132A', WHITE = '#F8FAFC', LIME = '#C1F162', AQUA = '#73E6DE'
const TURN = Math.PI * 2

let paths: Record<string, Path2D> | null = null
const P = () => (paths ??= {
  flameOuter: new Path2D('M0-12 Q-21-18-43-8 L-32-6 Q-45-2-65 0 Q-46 11-31 9 L-40 13 Q-20 18 0 11Z'),
  flameInner: new Path2D('M0-7 Q-16-8-39 0 Q-19 9 0 7Z'),
  hull: new Path2D('M-50-18 Q-28-34 3-31 Q39-29 66-4 Q70 0 66 4 Q39 29 3 31 Q-28 34-50 18Z'),
  fins: new Path2D('M-45-11 L-63-49 Q-37-54-12-25 L-12 25 Q-37 54-63 49 L-45 11Z'),
  cone: new Path2D('M32-24 Q50-18 66-4 Q70 0 66 4 Q50 18 32 24 Q44 0 32-24Z'),
  tail: new Path2D('M-60-17 H-41 V17 H-60 Q-65 0-60-17Z'),
  shade: new Path2D('M-48 6 Q-13 28 47 12 L35 20 Q4 39-46 17Z'),
  nozzle: new Path2D('M-66 0 Q-44-12-25-3 L-21 0 L-25 3 Q-44 12-66 0Z'),
  glint: new Path2D('M-10 5 Q1 6 9-8 Q16 6 2 12 Q-6 13-10 5Z'),
})

function circle(ctx: CanvasRenderingContext2D, r: number, fill: string) {
  ctx.beginPath(); ctx.arc(0, 0, r, 0, TURN); ctx.fillStyle = fill; ctx.fill()
}

// The body never changes shape, so it is drawn once per pixel size into a cached image;
// only the exhaust is drawn every frame. Body extent in sprite units (with halo): x -70..74, y -58..58.
const BX = -70, BY = -58, BW = 144, BH = 116
const bodies = new Map<number, HTMLCanvasElement>()
function body(pxPerUnit: number) {
  const key = Math.round(pxPerUnit * 1000)
  let c = bodies.get(key)
  if (c) return c
  c = document.createElement('canvas')
  c.width = Math.ceil(BW * pxPerUnit); c.height = Math.ceil(BH * pxPerUnit)
  const g = c.getContext('2d')!
  g.scale(pxPerUnit, pxPerUnit); g.translate(-BX, -BY)
  drawBody(g)
  if (bodies.size > 6) bodies.clear()
  bodies.set(key, c)
  return c
}

function drawBody(ctx: CanvasRenderingContext2D) {
  const p = P()
  ctx.lineJoin = 'round'; ctx.lineCap = 'round'
  // White halo so the rocket reads on any background.
  ctx.fillStyle = WHITE; ctx.strokeStyle = WHITE; ctx.lineWidth = 10
  for (const k of ['fins', 'tail', 'hull'] as const) { ctx.fill(p[k]); ctx.stroke(p[k]) }
  ctx.strokeStyle = INK; ctx.lineWidth = 5
  const part = (path: Path2D, fill: string) => { ctx.fillStyle = fill; ctx.fill(path); ctx.stroke(path) }
  part(p.fins, LIME)
  part(p.tail, '#7784BF')
  part(p.hull, WHITE)
  ctx.fillStyle = '#B7C6EF'; ctx.fill(p.shade)
  part(p.cone, LIME)
  ctx.stroke(p.hull)
  ctx.lineWidth = 4; part(p.nozzle, LIME)
  // Porthole: exactly on the line's tip.
  circle(ctx, 18.5, INK)
  circle(ctx, 12.4, AQUA)
  ctx.fillStyle = '#36B8DF'; ctx.fill(p.glint)
  circle(ctx, 6.6, WHITE)
}

/**
 * Draw at (x, y) in CSS px, rotated `angle` degrees (positive = nose down), `size` CSS px wide.
 * `dpr`: the canvas pixel ratio, so the cached body is sharp.
 */
export function drawRocket(ctx: CanvasRenderingContext2D, x: number, y: number, angle: number, size: number, phase: number, thrust: number, dpr = 1) {
  const p = P()
  const t = Math.max(0, Math.min(1, thrust))
  const beat = Math.sin(TURN * phase), flare = Math.sin(3 * TURN * phase)
  const length = 0.47 + 0.44 * t + 0.065 * beat + 0.055 * flare
  const unit = size / 192

  ctx.save()
  ctx.translate(x, y)
  ctx.rotate((angle * Math.PI) / 180)
  ctx.scale(unit, unit)
  // Exhaust: stretches with thrust and flickers with the phase.
  ctx.save()
  ctx.translate(-57, 0); ctx.scale(length, 1)
  ctx.fillStyle = LIME; ctx.fill(p.flameOuter)
  ctx.fillStyle = WHITE; ctx.fill(p.flameInner)
  ctx.restore()
  ctx.drawImage(body(unit * dpr), BX, BY, BW, BH)
  ctx.restore()
}
