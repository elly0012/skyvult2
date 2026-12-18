import { CircleCheck, Circle, Target } from 'lucide-react'
import { api } from '../api'
import { useAsync } from '../hooks'

/** "New in 5h 20m" until 00:00 GMT. */
function untilNew(endsAt: number) {
  const m = Math.max(0, Math.round((endsAt - Date.now()) / 60_000))
  return m >= 60 ? `${Math.floor(m / 60)}h ${m % 60}m` : `${m}m`
}

/**
 * Today's three missions. XP only, never points, and skipping a day costs nothing.
 * `refreshKey` changes when a round settles or XP moves, so progress follows play.
 */
export function Missions({ refreshKey }: { refreshKey: string }) {
  const { data } = useAsync(() => api.getMissions(), [refreshKey])
  if (!data) return null
  const done = data.missions.filter(m => m.done).length
  return (
    <section className="glass missions" aria-label="Today's missions">
      <header className="missions__head">
        <span><Target size={16} /> <b>Today's missions</b> <span className="muted small">{done}/{data.missions.length} done</span></span>
        <span className="muted small">New in {untilNew(data.endsAt)}</span>
      </header>
      <ul>
        {data.missions.map(m => (
          <li key={m.id} className={m.done ? 'is-done' : ''}>
            {m.done ? <CircleCheck size={18} className="missions__icon missions__icon--done" /> : <Circle size={18} className="missions__icon" />}
            <span className="missions__text">
              <b className="small">{m.title}</b>
              <span className="muted small">{m.detail}</span>
            </span>
            <span className="missions__progress">
              <span className="small num">{m.done ? 'Done' : `${m.progress}/${m.goal}`}</span>
              <span className="small xp-gain">+{m.xp} XP</span>
            </span>
            {m.goal > 1 && !m.done && (
              <span className="xp-meter missions__meter" aria-hidden="true"><span style={{ width: `${(m.progress / m.goal) * 100}%` }} /></span>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}
