import { CalendarClock, ChevronLeft, Users } from 'lucide-react'
import { Art, badgeFor, artSrcSet } from '../components/Art'
import { useState } from 'react'
import { api, type Tournament } from '../api'
import { LeaderRows } from '../components/LeaderRows'
import { useAsync } from '../hooks'
import { BadgeSticker } from '../stickers/Badges'
import { sound } from '../sound/manager'

const when = (t: Tournament) => {
  const opts: Intl.DateTimeFormatOptions = { weekday: 'short', hour: '2-digit', minute: '2-digit' }
  if (t.status === 'live') return `Ends ${new Date(t.endsAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}`
  if (t.status === 'upcoming') return `Starts ${new Date(t.startsAt).toLocaleString([], opts)}`
  return `Ended ${new Date(t.endsAt).toLocaleString([], opts)}`
}

export function Tournaments({ onPlay }: { onPlay: (t: Tournament) => void }) {
  const { data, error, reload } = useAsync(() => api.listTournaments(), [])
  const [open, setOpen] = useState<string | null>(null)
  const selected = data?.find(t => t.id === open)

  if (selected) return <Detail t={selected} onBack={() => setOpen(null)} onPlay={onPlay} onJoined={reload} />

  return (
    <div className="screen">
      <h2 className="screen__title">Tournaments</h2>
      <p className="muted small">Free to enter. Winners get badges for their profile.</p>
      {error && <p className="error">{error}</p>}
      <ul className="cards">
        {data?.map(t => (
          <li key={t.id}>
            <button className={`glass tourney tourney--${t.status}`} onClick={() => setOpen(t.id)}>
              <span className="tourney__icon"><Art name={t.status === 'live' ? 'play-lightning' : t.status === 'upcoming' ? 'play-pending' : 'play-history'} size={34} /></span>
              <span className="room__body">
                <span className="row__title">{t.name} <span className={`status status--${t.status}`}>{t.status}</span></span>
                <span className="muted small">{t.description}</span>
                <span className="room__meta small">
                  <span><CalendarClock size={13} /> {when(t)}</span>
                  <span><Users size={13} /> {t.players}/{t.maxPlayers}</span>
                  {t.joined && <span className="tag">joined</span>}
                </span>
              </span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}

function Detail({ t, onBack, onPlay, onJoined }: {
  t: Tournament; onBack: () => void; onPlay: (t: Tournament) => void; onJoined: () => void
}) {
  const { data: standings } = useAsync(() => api.getStandings(t.id), [t.id, t.joined])
  const [error, setError] = useState<string | null>(null)

  async function join() {
    setError(null)
    try { await api.joinTournament(t.id); sound.play('champion'); onJoined() }
    catch (e) { setError((e as Error).message) }
  }

  return (
    <div className="screen">
      <button className="link link--back" onClick={onBack}><ChevronLeft size={16} /> All tournaments</button>
      <section className="glass hero">
        <img src="/sorofam/art/room-champion.webp" srcSet={artSrcSet('/sorofam/art/room-champion.webp')} sizes="140px" width={140} height={140} alt="" className="hero__art trophy-bounce" />
        <h2>{t.name}</h2>
        <span className={`status status--${t.status}`}>{t.status}</span>
        <p className="muted">{t.description}</p>
        <p className="small muted"><CalendarClock size={13} /> {when(t)} · <Users size={13} /> {t.players}/{t.maxPlayers} players</p>
        <div className="prizes">
          {t.prizes.map((p, i) => (
            <span key={p} className={`prize prize--${i + 1}`}><BadgeSticker art={badgeFor(p)} size={22} seenKey={`prize:${t.id}:${i}`} /> {p}</span>
          ))}
        </div>
        {t.status !== 'finished' && (
          t.joined
            ? t.status === 'live' && <button className="cta" onClick={() => onPlay(t)}>Play now</button>
            : <button className="cta" onClick={join}>Join for free</button>
        )}
        {t.joined && t.status === 'upcoming' && <p className="small">You're in! Come back when it starts.</p>}
        {error && <p className="error">{error}</p>}
      </section>
      <h3>Standings</h3>
      {standings ? <LeaderRows rows={standings} /> : <p className="muted">Loading…</p>}
    </div>
  )
}
