import { RotateCcw } from 'lucide-react'
import { useState } from 'react'
import { Burst } from '../components/Wait'
import { AnimatedSticker } from '../stickers/AnimatedSticker'
import { Balance, BadgeSticker } from '../stickers/Badges'
import { STICKER_IDS, STICKERS } from '../stickers/catalog'
import { CorrectMark, Crown, FamArrow, LockSnap, MissMark, ReturnMark, SoroArrow, SparkCoin } from '../stickers/Motion'
import { artSrcSet } from '../components/Art'

/** Every sticker animation in one place, each with its own replay. Demo mode / admins only. */
export function StickerLab() {
  const [n, setN] = useState<Record<string, number>>({})
  const [points, setPoints] = useState(100)
  const replay = (k: string) => setN(v => ({ ...v, [k]: (v[k] ?? 0) + 1 }))

  const motion: [string, (k: number) => React.ReactNode][] = [
    ['Spark coin', k => <SparkCoin size={72} play={k} />],
    ['Up', k => <SoroArrow size={72} play={k} />],
    ['Down', k => <FamArrow size={72} play={k} />],
    ['Locked', k => <LockSnap size={72} play={k} />],
    ['Correct', k => <span className="result__art"><CorrectMark size={72} play={k} /><Burst key={k} tone="up" /></span>],
    ['Incorrect', k => <MissMark size={72} play={k} />],
    ['Cancelled', k => <ReturnMark size={72} play={k} />],
    ['Badge', k => <BadgeSticker key={k} art="badges-gold" size={72} seenKey={`lab:${k}:${Date.now()}`} />],
    ['Trophy', k => <img key={k} src="/sorofam/art/room-champion.webp" srcSet={artSrcSet('/sorofam/art/room-champion.webp')} sizes="72px" width={72} height={72} alt="" className="trophy-bounce" />],
    ['Crown', () => <Crown size={56} />],
  ]

  return (
    <div className="screen">
      <h2 className="screen__title">Sticker lab</h2>
      <p className="muted small">Tap any tile to replay it. With reduced motion on, every tile shows its resting drawing.</p>

      <section className="glass panel lab__balance">
        <Balance points={points} />
        <span className="lab__btns">
          <button className="chip" onClick={() => setPoints(p => p + 20)}>+20</button>
          <button className="chip" onClick={() => setPoints(p => Math.max(0, p - 0.6))}>−0.60</button>
        </span>
      </section>

      <h3>In-game motion (SVG)</h3>
      <div className="lab">
        {motion.map(([label, render]) => (
          <button key={label} className="glass lab__tile" onClick={() => replay(label)}>
            {render(n[label] ?? 0)}
            <span className="small">{label} <RotateCcw size={11} /></span>
          </button>
        ))}
      </div>

      <h3>Animated stickers (WebP · PNG fallback)</h3>
      <div className="lab">
        {STICKER_IDS.map(id => (
          <button key={id} className="glass lab__tile" data-sound="none" onClick={() => replay(id)}>
            <AnimatedSticker id={id} size={72} mode={n[id] ? 'once' : 'static'} playKey={n[id]} sound />
            <span className="small">{STICKERS[id].title} <RotateCcw size={11} /></span>
          </button>
        ))}
      </div>
    </div>
  )
}
