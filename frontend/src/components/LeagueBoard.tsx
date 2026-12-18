import { ArrowDown, ArrowUp } from 'lucide-react'
import { Fragment } from 'react'
import { api, type League, type LeagueRow } from '../api'
import { useAsync } from '../hooks'
import { Art, Avatar } from './Art'

const TIER_ART = ['badges-bronze', 'badges-silver', 'badges-gold', 'badges-trailblazer'] as const

function endsIn(endsAt: number) {
  const m = Math.max(0, Math.round((endsAt - Date.now()) / 60_000))
  const d = Math.floor(m / 1440)
  const h = Math.floor((m % 1440) / 60)
  return d > 0 ? `${d}d ${h}h` : h > 0 ? `${h}h ${m % 60}m` : `${m}m`
}

/** This week's league group: rank, promotion and demotion zones, and how last week went. */
export function LeagueBoard({ refreshKey }: { refreshKey?: unknown }) {
  const { data, error } = useAsync(() => api.getLeague(), [refreshKey])
  if (error) return <p className="error">{error}</p>
  if (!data) return <p className="muted">Loading…</p>
  const top = data.tierIndex === data.tiers.length - 1
  const next = data.tiers[data.tierIndex + 1]
  const me = data.rows.find(r => r.isMe)
  return (
    <div className="league">
      <section className="glass league__head">
        <Art name={TIER_ART[data.tierIndex] ?? 'badges-trailblazer'} size={48} />
        <div className="league__title">
          <b>{data.tier} league</b>
          {me && (
            <span className="small league__me">
              You're <b>#{me.rank}</b> of {data.rows.length} · score <b className="num">{me.score.toFixed(1)}</b>
              {me.zone === 'up' ? ' · moving up' : me.zone === 'down' ? ' · moving down' : me.calls < data.minCalls && !top ? ` · ${data.minCalls - me.calls} more calls to be able to move up` : ''}
            </span>
          )}
          <span className="muted small">Week ends in {endsIn(data.endsAt)} · Monday 00:00 GMT</span>
        </div>
        <Tiers league={data} />
      </section>

      {data.last && <LastWeek last={data.last} />}

      {!data.joined ? (
        <div className="glass league__empty">
          <p><b>Make a call to join this week's {data.tier} league.</b></p>
          <p className="muted small">You'll be placed in a group of up to {data.size} players who are playing this week.</p>
        </div>
      ) : (
        <ol className="leaders league__rows">
          {data.rows.map((r, i) => (
            <Fragment key={r.userId}>
              {divider(data.rows, i)}
              <Row r={r} />
            </Fragment>
          ))}
        </ol>
      )}

      <p className="muted small league__rules">
        Ranked by <b>score</b>: your win rate, pulled toward 50 until you've made enough calls, so playing more doesn't win by itself.
        {!top && <> The top of the group moves up to {next} (with at least {data.minCalls} calls this week)</>}
        {data.tierIndex > 0 ? <>{top ? ' The bottom' : ', the bottom'} moves down.</> : top ? '' : '.'}
        {' '}Skipping a week changes nothing. Rewards are badges only.
      </p>
    </div>
  )
}

function divider(rows: LeagueRow[], i: number) {
  const prev = rows[i - 1]
  const r = rows[i]
  if (i === 0 && r.zone === 'up') return <li className="league__zone league__zone--up" aria-hidden="true">Moving up</li>
  if (prev && prev.zone !== 'down' && r.zone === 'down') return <li className="league__zone league__zone--down" aria-hidden="true">Moving down</li>
  if (prev?.zone === 'up' && r.zone !== 'up') return <li className="league__zone" aria-hidden="true" />
  return null
}

function Row({ r }: { r: LeagueRow }) {
  return (
    <li className={`leader league__row league__row--${r.zone} ${r.isMe ? 'leader--me' : ''}`}>
      <span className="leader__rank">{r.rank}</span>
      <span className="leader__avatar"><Avatar id={r.userId} asset={r.avatar || undefined} size={34} /></span>
      <span className="leader__name">
        <span className="leader__title"><span className="leader__nick">{r.name}</span>{r.isMe && <span className="tag">you</span>}</span>
        <span className="leader__desc">{r.right}/{r.calls} right</span>
      </span>
      <span className="league__score">
        {r.zone === 'up' && <ArrowUp size={14} className="league__arrow--up" aria-label="moving up" />}
        {r.zone === 'down' && <ArrowDown size={14} className="league__arrow--down" aria-label="moving down" />}
        <b className="num">{r.score.toFixed(1)}</b>
      </span>
    </li>
  )
}

function Tiers({ league }: { league: League }) {
  return (
    <ol className="league__tiers" aria-label="League tiers">
      {league.tiers.map((t, i) => <li key={t} className={i === league.tierIndex ? 'on' : i < league.tierIndex ? 'past' : ''}>{t}</li>)}
    </ol>
  )
}

function LastWeek({ last }: { last: NonNullable<League['last']> }) {
  const text = last.move === 'up' ? 'you moved up' : last.move === 'down' ? 'you moved down' : `you stay in ${last.tier}`
  return (
    <p className={`glass league__last league__last--${last.move}`}>
      Last week: <b>#{last.rank} of {last.size}</b> in {last.tier}, {text}.
    </p>
  )
}
