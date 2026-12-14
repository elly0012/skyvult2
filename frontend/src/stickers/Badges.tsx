import { memo, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { SoroFamAsset } from '../assets'
import { Art } from '../components/Art'
import { ease } from '../designx/lib/motion'
import { fmt } from '../hooks'
import { Glints, SparkCoin } from './Motion'
import { stickers, useStickerEnv } from './manager'
import { sound } from '../sound/manager'

/**
 * A badge that springs into view with a metallic sheen and glints, the first time this
 * `seenKey` is shown on this device. After that it is simply the badge: no replays.
 */
export const BadgeSticker = memo(function BadgeSticker({ art, size = 28, seenKey }: {
  art: SoroFamAsset; size?: number; seenKey: string
}) {
  const [celebrate] = useState(() => !stickers.hasSeen(seenKey))
  useEffect(() => { stickers.markSeen(seenKey) }, [seenKey])
  return (
    <span className={`badge-st ${celebrate ? 'badge-st--new' : ''}`} style={{ width: size, height: size }}>
      <Art name={art} size={size} />
      {celebrate && <><span className="badge-st__sheen" aria-hidden="true" /><Glints /></>}
    </span>
  )
})

/**
 * Points balance. On a confirmed change the coin spins and sparkles, the number counts to the
 * new value and the difference floats up once. All in about 1.2 s; nothing animates on mount.
 */
export const Balance = memo(function Balance({ points, demo }: { points: number; demo?: boolean }) {
  const prev = useRef(points)
  const num = useRef<HTMLSpanElement>(null)
  const { reduced } = useStickerEnv()
  const [pulse, setPulse] = useState<{ key: number; delta: number } | null>(null)

  // Layout effect: start the count from the old value before the new one is ever painted.
  useLayoutEffect(() => {
    const from = prev.current
    prev.current = points
    if (from === points) return
    setPulse(p => ({ key: (p?.key ?? 0) + 1, delta: points - from }))
    // Coin chime when points come in (stakes already have the Soro / Fam sound).
    if (points > from) sound.play('coin')
    const el = num.current!
    if (reduced) { el.textContent = fmt(points); return }
    const curve = ease('outExpo')
    const start = performance.now()
    let raf = 0
    const frame = (t: number) => {
      const k = Math.min(1, (t - start) / 700)
      el.textContent = fmt(from + (points - from) * curve(k))
      if (k < 1) raf = requestAnimationFrame(frame)
    }
    el.textContent = fmt(from)
    raf = requestAnimationFrame(frame)
    return () => { cancelAnimationFrame(raf); el.textContent = fmt(points) }
  }, [points, reduced])

  return (
    <span className="balance">
      <SparkCoin size={20} play={pulse?.key} still={!pulse} />
      <span ref={num} className="num">{fmt(points)}</span> <small>PTS</small>
      {pulse && (
        <span key={pulse.key} className={`balance__delta ${pulse.delta > 0 ? 'is-gain' : 'is-loss'}`} aria-hidden="true">
          {pulse.delta > 0 ? '+' : '−'}{fmt(Math.abs(pulse.delta))}
        </span>
      )}
      {demo && <span className="tag tag--demo">demo</span>}
    </span>
  )
})
