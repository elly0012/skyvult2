/**
 * The Skyvult SVG assets, inlined so their parts can move. Paths are copied from
 * public/sorofam/{currency,play}/*.svg unchanged; only grouping and class names are added.
 * All motion is CSS (transform / opacity / stroke-dashoffset), plays once per mount, and
 * rests on the original drawing, which is also what reduced motion shows.
 * Replay by changing `play` (it remounts the drawing).
 */
import { memo } from 'react'
import { useStickerEnv } from './manager'

const INK = '#15162B'
const IVORY = '#FFF5D8'

interface MotionProps {
  size?: number
  /** Change to replay. */
  play?: string | number
  /** Show the resting drawing without animating (e.g. before the first change). */
  still?: boolean
  className?: string
  title?: string
}

function Frame({ size = 48, play, still, className, title, kind, children }: MotionProps & { kind: string; children: React.ReactNode }) {
  return (
    <svg key={play} className={`mo mo-${kind} ${still ? 'mo--rest' : ''} ${className ?? ''}`}
      width={size} height={size} viewBox="0 0 128 128" strokeLinecap="round" strokeLinejoin="round"
      role={title ? 'img' : undefined} aria-hidden={title ? undefined : true}>
      {title && <title>{title}</title>}
      {children}
    </svg>
  )
}

/** 4-point sparkle, the same shape the asset set uses. */
const sparkPath = (x: number, y: number, r: number) =>
  `M${x} ${y - r} Q${x + r * 0.23} ${y - r * 0.23} ${x + r} ${y} Q${x + r * 0.23} ${y + r * 0.23} ${x} ${y + r} Q${x - r * 0.23} ${y + r * 0.23} ${x - r} ${y} Q${x - r * 0.23} ${y - r * 0.23} ${x} ${y - r}Z`

// ── 1. Spark currency: spins, bounces, sparkles (1.2 s) ─────────────────
export const SparkCoin = memo(function SparkCoin(p: MotionProps) {
  const { lite } = useStickerEnv()
  const sparks: [number, number, number, number][] = lite
    ? [[8, 22, 12, 0.15], [122, 30, 10, 0.3]]
    : [[8, 22, 12, 0.15], [122, 30, 10, 0.3], [118, 104, 9, 0.45], [12, 98, 8, 0.55]]
  return (
    <Frame {...p} kind="coin" title={p.title}>
      <g className="mo-coin__body">
        <g transform="translate(64 60) scale(1) translate(-64 -64)">
          <circle cx="64" cy="72" r="50" fill="#F17D28" stroke={INK} strokeWidth="5.4" />
          <path d="M35 104V112 M48 108V117 M64 109V119 M80 108V117 M93 104V112" fill="none" stroke={INK} strokeWidth="3.1" />
          <circle cx="64" cy="62" r="50" fill="#FFA340" stroke={INK} strokeWidth="5.3" />
          <circle cx="64" cy="62" r="41" fill="#FFD459" stroke={INK} strokeWidth="2.6" />
          <path d="M29 46Q37 29 57 26 M90 87L95 81" fill="none" stroke={IVORY} strokeWidth="5.4" />
        </g>
        <path d="M64 29 Q71.13 52.87 95 60 Q71.13 67.13 64 91 Q56.87 67.13 33 60 Q56.87 52.87 64 29Z" fill={INK} />
      </g>
      {sparks.map(([x, y, r, d], i) => (
        <path key={i} className="mo-spark" style={{ animationDelay: `${d}s` }} d={sparkPath(x, y, r)} fill={IVORY} stroke={INK} strokeWidth="2.6" />
      ))}
    </Frame>
  )
})

// ── 2. Soro: springs up with trails, elastic landing (0.9 s) ────────────
export const SoroArrow = memo(function SoroArrow(p: MotionProps) {
  return (
    <Frame {...p} kind="soro" title={p.title}>
      <g className="mo-soro__trails" fill="none" strokeWidth="5">
        <path className="mo-trail" d="M46 108V126" stroke="#C5F768" />
        <path className="mo-trail" style={{ animationDelay: '0.05s' }} d="M64 112V128" stroke={IVORY} />
        <path className="mo-trail" style={{ animationDelay: '0.1s' }} d="M82 108V126" stroke="#C5F768" />
      </g>
      <g className="mo-soro__arrow">
        <path d="M12 61L64 13L116 61H89V109H39V61Z" fill="#73B549" stroke={INK} strokeWidth="5.5" />
        <path d="M12 54L64 8L116 54H87V99H41V54Z" fill="#C5F768" stroke={INK} strokeWidth="5.5" />
        <path d="M36 45L63 21" fill="none" stroke={IVORY} strokeWidth="6" />
        <path d="M53 110V119M75 110V119" fill="none" stroke={INK} strokeWidth="7" />
        <path d="M53 112V119M75 112V119" fill="none" stroke="#C5F768" strokeWidth="4" />
      </g>
    </Frame>
  )
})

// ── 3. Fam: drops, soft impact, bounce (0.9 s) ──────────────────────────
export const FamArrow = memo(function FamArrow(p: MotionProps) {
  return (
    <Frame {...p} kind="fam" title={p.title}>
      <g className="mo-fam__impact" fill="none" stroke={IVORY} strokeWidth="4.5">
        <path d="M34 118L20 112" /><path d="M94 118L108 112" /><path d="M40 126L26 126" /><path d="M88 126L102 126" />
      </g>
      <g className="mo-fam__arrow">
        <g transform="rotate(180 64 64)">
          <path d="M12 61L64 13L116 61H89V109H39V61Z" fill="#E85850" stroke={INK} strokeWidth="5.5" />
          <path d="M12 54L64 8L116 54H87V99H41V54Z" fill="#FF9479" stroke={INK} strokeWidth="5.5" />
          <path d="M36 45L63 21" fill="none" stroke={IVORY} strokeWidth="6" />
          <path d="M53 110V119M75 110V119" fill="none" stroke={INK} strokeWidth="7" />
          <path d="M53 112V119M75 112V119" fill="none" stroke="#FF9479" strokeWidth="4" />
        </g>
      </g>
    </Frame>
  )
})

// ── 4. Locked: shackle snaps shut, confirmation ripple (0.8 s) ──────────
export const LockSnap = memo(function LockSnap(p: MotionProps) {
  return (
    <Frame {...p} kind="lock" title={p.title}>
      <circle className="mo-lock__ripple" cx="64" cy="61" r="54" fill="none" stroke="#C5F768" strokeWidth="6" />
      <g className="mo-lock__body">
        <circle cx="64" cy="69" r="52" fill="#6664CA" stroke={INK} strokeWidth="5.5" />
        <circle cx="64" cy="61" r="52" fill="#ADABFF" stroke={INK} strokeWidth="5.5" />
        <path d="M27 39Q34 25 50 21" fill="none" stroke={IVORY} strokeWidth="5" />
        <g transform="translate(64 61) scale(0.94) translate(-64 -64)">
          <g className="mo-lock__shackle">
            <path d="M45 61V48A19 19 0 0 1 83 48V61" fill="none" stroke={INK} strokeWidth="14" />
            <path d="M45 61V48A19 19 0 0 1 83 48V61" fill="none" stroke={IVORY} strokeWidth="7" />
          </g>
          <g className="mo-lock__case">
            <rect x="35" y="52" width="58" height="44" rx="9" fill="#FFD459" stroke={INK} strokeWidth="4.8" />
            <circle cx="64" cy="70" r="6.5" fill={INK} />
            <path d="M64 73V82" fill="none" stroke={INK} strokeWidth="6" />
          </g>
        </g>
      </g>
    </Frame>
  )
})

// ── 5. Correct: disc pops, check draws (0.75 s; particles come from <Burst>) ──
export const CorrectMark = memo(function CorrectMark(p: MotionProps) {
  return (
    <Frame {...p} kind="correct" title={p.title}>
      <g className="mo-pop">
        <circle cx="64" cy="69" r="52" fill="#73B549" stroke={INK} strokeWidth="5.5" />
        <circle cx="64" cy="61" r="52" fill="#C5F768" stroke={INK} strokeWidth="5.5" />
        <path d="M27 39Q34 25 50 21" fill="none" stroke={IVORY} strokeWidth="5" />
      </g>
      <path className="mo-draw" pathLength={100} d="M37 64L56 81L92 42" fill="none" stroke={INK} strokeWidth="12" />
    </Frame>
  )
})

// ── 6. Incorrect: cross draws, gentle shake (0.8 s, calm) ───────────────
export const MissMark = memo(function MissMark(p: MotionProps) {
  return (
    <Frame {...p} kind="miss" title={p.title}>
      <g className="mo-miss__shake">
        <circle cx="64" cy="69" r="52" fill="#E85850" stroke={INK} strokeWidth="5.5" />
        <circle cx="64" cy="61" r="52" fill="#FF9479" stroke={INK} strokeWidth="5.5" />
        <path d="M27 39Q34 25 50 21" fill="none" stroke={IVORY} strokeWidth="5" />
        <path className="mo-draw" pathLength={100} d="M44 41L84 81" fill="none" stroke={INK} strokeWidth="12" />
        <path className="mo-draw" pathLength={100} style={{ animationDelay: '0.22s' }} d="M84 41L44 81" fill="none" stroke={INK} strokeWidth="12" />
      </g>
    </Frame>
  )
})

// ── 7. Cancelled: return arrow turns once (0.9 s) ───────────────────────
export const ReturnMark = memo(function ReturnMark(p: MotionProps) {
  return (
    <Frame {...p} kind="return" title={p.title}>
      <circle cx="64" cy="69" r="52" fill="#8586A6" stroke={INK} strokeWidth="5.5" />
      <circle cx="64" cy="61" r="52" fill="#D2D4EE" stroke={INK} strokeWidth="5.5" />
      <path d="M27 39Q34 25 50 21" fill="none" stroke={IVORY} strokeWidth="5" />
      <g className="mo-return__arrow">
        <path d="M38 62A27 27 0 1 1 48 83" fill="none" stroke={INK} strokeWidth="8" />
        <path d="M26 44L38 65L57 50" fill="none" stroke={INK} strokeWidth="8" />
      </g>
    </Frame>
  )
})

// ── 8. Crown: drawn in the set's style (ink outline, sun fill, ivory highlight); floats ──
export const Crown = memo(function Crown({ size = 22, className }: { size?: number; className?: string }) {
  return (
    <svg className={`mo-crown ${className ?? ''}`} width={size} height={size} viewBox="0 0 128 128" aria-hidden="true"
      strokeLinecap="round" strokeLinejoin="round">
      <path d="M18 96L12 38L42 62L64 22L86 62L116 38L110 96Z" fill="#FFA340" stroke={INK} strokeWidth="7" transform="translate(0 8)" />
      <path d="M18 88L12 30L42 54L64 14L86 54L116 30L110 88Z" fill="#FFD459" stroke={INK} strokeWidth="7" />
      <path d="M18 100H110V112H18Z" fill="#FFA340" stroke={INK} strokeWidth="7" />
      <path d="M28 44L32 74" fill="none" stroke={IVORY} strokeWidth="6" />
      <circle cx="64" cy="66" r="9" fill="#ADABFF" stroke={INK} strokeWidth="5" />
    </svg>
  )
})

/** Flat 2D sparkles for metallic shine around a badge. */
export function Glints({ count = 3 }: { count?: number }) {
  const spots: [number, number, number][] = [[14, 18, 0.35], [86, 12, 0.6], [92, 78, 0.85]]
  return (
    <svg className="glints" viewBox="0 0 100 100" aria-hidden="true">
      {spots.slice(0, count).map(([x, y, d], i) => (
        <path key={i} className="glint" style={{ animationDelay: `${d}s` }} d={sparkPath(x, y, 7)} fill={IVORY} stroke={INK} strokeWidth="2" />
      ))}
    </svg>
  )
}
