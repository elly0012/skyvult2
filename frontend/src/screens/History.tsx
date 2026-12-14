import { Art } from '../components/Art'
import { api } from '../api'
import { Empty } from '../components/Mascot'
import { fmt, signed, useAsync } from '../hooks'

export function History({ limit, embedded = false }: { limit?: number; embedded?: boolean }) {
  const { data, error } = useAsync(() => api.getHistory(), [])
  const rows = limit ? data?.slice(0, limit) : data

  return (
    <div className={embedded ? '' : 'screen'}>
      {!embedded && <h2 className="screen__title">History</h2>}
      {error && <p className="error">{error}</p>}
      {!data && !error && <p className="muted">Loading…</p>}
      {data?.length === 0 && <Empty text="No rounds yet. Make a pick on the Play tab!" art="art-points-treasure" />}
      <ul className="cards">
        {rows?.map(h => {
          const tone = h.delta > 0 ? 'up' : h.delta < 0 ? 'down' : 'neutral'
          const art = h.pick === 'pass' ? 'play-pass' : h.outcome === 'flat' ? 'play-cancelled' : h.delta > 0 ? 'play-correct' : 'play-incorrect'
          return (
            <li key={h.roundId} className="glass hist">
              <span className="hist__icon"><Art name={art} size={30} /></span>
              <span className="room__body">
                <span className="row__title">
                  {h.pick === 'up' ? 'Up' : h.pick === 'down' ? 'Down' : 'Passed'}
                  <span className="muted small"> · {h.roomName}</span>
                </span>
                <span className="muted small">
                  {new Date(h.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })} · {fmt(h.openValue)} → {fmt(h.closeValue)}
                </span>
              </span>
              <span className={`delta delta--${tone}`}>{h.pick === 'pass' ? '—' : signed(h.delta)}</span>
            </li>
          )
        })}
      </ul>
    </div>
  )
}
