import { Music, Pause, Play as PlayIcon, Square, Zap } from 'lucide-react'
import { useEffect, useState } from 'react'
import { sound, SOUNDS, type SoundId } from '../sound/manager'
import { SoundSettings } from '../sound/SoundSettings'
import { useSound } from '../sound/useSound'
import { AnimatedSticker } from '../stickers/AnimatedSticker'
import { STICKER_IDS, STICKERS } from '../stickers/catalog'
import { CorrectMark, FamArrow, LockSnap, MissMark, ReturnMark, SoroArrow, SparkCoin } from '../stickers/Motion'

const LABELS: Record<SoundId, string> = {
  tap: 'Button tap', back: 'Back / close', pass: 'Pass', soro: 'Up pick', fam: 'Down pick', lock: 'Prediction locked',
  reveal: 'Result reveal', correct: 'Correct', incorrect: 'Incorrect', cancelled: 'Cancelled round', coin: 'Coin / points',
  achievement: 'Achievement', champion: 'Tournament joined', invite: 'Invitation', host: 'Room host / join room',
  message: 'New message', notice: 'Team reply notice',
}

/** Motion paired with its sound, to check they land together. */
const SYNCED: { id: SoundId; render: (k: number) => React.ReactNode }[] = [
  { id: 'soro', render: k => <SoroArrow size={64} play={k} /> },
  { id: 'fam', render: k => <FamArrow size={64} play={k} /> },
  { id: 'lock', render: k => <LockSnap size={64} play={k} /> },
  { id: 'correct', render: k => <CorrectMark size={64} play={k} /> },
  { id: 'incorrect', render: k => <MissMark size={64} play={k} /> },
  { id: 'cancelled', render: k => <ReturnMark size={64} play={k} /> },
  { id: 'coin', render: k => <SparkCoin size={64} play={k} /> },
]

/** Development-only: every sound, sticker sync, volumes and live diagnostics. */
export function SoundLab() {
  const s = useSound()
  const [k, setK] = useState<Record<string, number>>({})
  const [stats, setStats] = useState(sound.stats())
  const bump = (id: string) => setK(v => ({ ...v, [id]: (v[id] ?? 0) + 1 }))

  useEffect(() => {
    const t = setInterval(() => setStats(sound.stats()), 400)
    return () => clearInterval(t)
  }, [])

  const off = !s.settings.enabled || s.settings.muted

  return (
    <div className="screen">
      <h2 className="screen__title">Sound lab</h2>
      <p className="muted small">Development only. {off ? 'Sound is off: turn it on below to hear anything.' : 'Tap any tile to hear it.'}</p>

      <SoundSettings />

      <section className="glass panel sound-diag small" aria-live="polite">
        <span>Audio: <b>{stats.context}</b></span>
        <span>Decoded: <b>{stats.decoded.length}</b></span>
        <span>Playing: <b>{stats.voices}</b></span>
        <span>Music: <b>{stats.music ? 'on' : 'off'}</b></span>
        {stats.failed.length > 0 && <span className="error">Missing: {stats.failed.join(', ')}</span>}
      </section>

      <h3>Sound effects</h3>
      <div className="lab">
        {(Object.keys(SOUNDS) as SoundId[]).map(id => (
          <button key={id} className="glass lab__tile sound-tile" data-sound="none" onClick={() => { sound.preload([id]); sound.play(id) }}>
            <PlayIcon size={18} />
            <span className="small">{LABELS[id]}</span>
            <span className="muted small">{SOUNDS[id].bus}</span>
          </button>
        ))}
      </div>

      <h3>Animation + sound</h3>
      <div className="lab">
        {SYNCED.map(({ id, render }) => (
          <button key={id} className="glass lab__tile" data-sound="none" onClick={() => { bump(id); sound.play(id) }}>
            {render(k[id] ?? 0)}
            <span className="small">{LABELS[id]}</span>
          </button>
        ))}
      </div>

      <h3>Sticker sync</h3>
      <p className="muted small">Each sticker plays its own sound once, starting with its first frame. Previews and loops stay silent.</p>
      <div className="lab">
        {STICKER_IDS.map(id => (
          <button key={id} className="glass lab__tile" data-sound="none" onClick={() => bump(`st:${id}`)}>
            <AnimatedSticker id={id} size={64} mode={k[`st:${id}`] ? 'once' : 'static'} playKey={k[`st:${id}`]} sound />
            <span className="small">{STICKERS[id].title}</span>
          </button>
        ))}
      </div>

      <h3>Music and stress tests</h3>
      <div className="sound-tools">
        <button className="btn-ghost" data-sound="none" onClick={() => (s.musicPlaying ? s.stopMusic() : sound.setBus('music', { on: true }))}>
          {s.musicPlaying ? <><Pause size={15} /> Stop lobby music</> : <><Music size={15} /> Play lobby music</>}
        </button>
        <button className="btn-ghost" data-sound="none" onClick={() => { for (let i = 0; i < 12; i++) setTimeout(() => sound.play('tap'), i * 15) }}>
          <Zap size={15} /> 12 taps in 0.2 s (duplicates dropped)
        </button>
        <button className="btn-ghost" data-sound="none" onClick={() => (['soro', 'fam', 'lock', 'reveal', 'correct', 'incorrect', 'cancelled', 'coin', 'host'] as SoundId[]).forEach(id => sound.play(id))}>
          <Zap size={15} /> 9 sounds at once (max 6 voices)
        </button>
        <button className="btn-ghost" data-sound="none" onClick={() => sound.stop()}><Square size={15} /> Stop all effects</button>
      </div>
    </div>
  )
}
