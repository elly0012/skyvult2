import { ArrowDown, ArrowRight, ArrowUp } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, type RoundLogEntry } from '../api'
import { fmt, signed } from '../hooks'

const DIR = {
  up: { icon: ArrowUp, word: 'Up' },
  down: { icon: ArrowDown, word: 'Down' },
  flat: { icon: ArrowRight, word: 'Flat' },
} as const

/** The room's last 10 settled rounds: direction, move, crowd split and your result. Refreshes after each round. */
export function RoundLog({ roomId, refreshKey }: { roomId: string; refreshKey: unknown }) {
  const [log, setLog] = useState<RoundLogEntry[] | null>(null)
  const [error, setError] = useState(false)

  useEffect(() => {
    let live = true
    api.getRoundLog(roomId, 10).then(l => { if (live) { setLog(l); setError(false) } }, () => { if (live) setError(true) })
    return () => { live = false }
  }, [roomId, refreshKey])

  const ups = log?.filter(r => r.outcome === 'up').length ?? 0
  const downs = log?.filter(r => r.outcome === 'down').length ?? 0

  return (
    <section className="glass rlog" aria-labelledby="rlog-title">
      <header className="rlog__head">
        <h3 id="rlog-title">Last 10 rounds</h3>
        {log && log.length > 0 && <span className="muted small">{ups} up · {downs} down</span>}
      </header>
      {log && log.length > 0 && (
        // Oldest → newest, left to right, like the chart.
        <ol className="rlog__strip" aria-hidden="true">
          {[...log].reverse().map(r => { const D = DIR[r.outcome].icon; return <li key={r.roundId} className={`rlog__chip rlog--${r.outcome}`}><D size={13} strokeWidth={2.5} /></li> })}
        </ol>
      )}
      {error && <p className="muted small">Couldn't load recent rounds.</p>}
      {!log && !error && <p className="muted small">Loading…</p>}
      {log?.length === 0 && <p className="muted small">No finished rounds yet.</p>}
      {log && log.length > 0 && (
        <ol className="rlog__list">
          {log.map(r => {
            const D = DIR[r.outcome]
            const move = r.closeValue - r.openValue
            const total = r.picks.up + r.picks.down
            const upPct = total ? Math.round((r.picks.up / total) * 100) : null
            const played = r.myPick === 'up' || r.myPick === 'down'
            return (
              <li key={r.roundId} className="rlog__row">
                <span className={`rlog__dir rlog--${r.outcome}`}><D.icon size={15} strokeWidth={2.5} /></span>
                <span className="rlog__main">
                  <b>{D.word} <span className="num">{signed(move)}</span></b>
                  <span className="muted small num">
                    {fmt(r.openValue)} → {fmt(r.closeValue)}{upPct != null && <> · {upPct}% picked up</>}
                  </span>
                </span>
                <span className={`rlog__me num ${played ? (r.myDelta > 0 ? 'up' : r.myDelta < 0 ? 'down' : '') : 'muted'}`}>
                  {played ? <>You {r.myPick === 'up' ? '↑' : '↓'} {signed(r.myDelta)}</> : r.myPick === 'pass' ? 'Passed' : '—'}
                </span>
              </li>
            )
          })}
        </ol>
      )}
    </section>
  )
}
