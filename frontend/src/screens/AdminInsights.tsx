import { RotateCcw } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { api, type AdminInsights, type PlayerActivity, type ProgressInsights } from '../api'
import { Avatar } from '../components/Art'
import { Sheet } from '../components/Sheet'
import { fmt, signed, timeAgo, useAsync } from '../hooks'
import './insights.css'

// Admin → Insights: who plays, whether they come back, when and how they play.
// Everything is in GMT, which is local time for most players.

const pct = (x: number) => `${Math.round(x * 100)}%`
const num = (n: number) => n.toLocaleString()
const dayLabel = (ms: number) => new Date(ms).toLocaleDateString(undefined, { day: 'numeric', month: 'short', timeZone: 'UTC' })
const weekday = (ms: number) => new Date(ms).toLocaleDateString(undefined, { weekday: 'short', timeZone: 'UTC' })
const mins = (m: number) => (m < 60 ? `${Math.round(m)} min` : `${Math.floor(m / 60)} h ${Math.round(m % 60)} min`)
const DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']
const LENGTHS = ['< 1 min', '1–5 min', '5–15 min', '15–30 min', '30–60 min', '60+ min']

export function Insights() {
  const [fresh, setFresh] = useState(0)
  const { data: d, error } = useAsync(() => api.getInsights(), [fresh])
  const [player, setPlayer] = useState<string | null>(null)
  if (error) return <p className="error">{error}</p>
  if (!d) return <p className="muted">Loading…</p>
  return (
    <div className="ins">
      <p className="muted small ins__note">
        Days and hours are GMT. A player is <b>active</b> on a day if they opened the app or made a pick.
        Figures are up to a minute old ({timeAgo(d.generatedAt)}).{' '}
        <button className="link" onClick={() => setFresh(f => f + 1)}><RotateCcw size={13} /> Refresh</button>
      </p>

      <Section title="Who's playing">
        <Tiles tiles={[
          ['Active today', num(d.active.today)],
          ['This week', num(d.active.week)],
          ['This month', num(d.active.month)],
          ['Stickiness', pct(d.active.stickiness), 'Average day ÷ month. Above 20% is a habit'],
          ['Time per player', mins(d.time.minutesPerDay), 'App open, per active day (7 days)'],
          ['Out of points', num(d.outOfPoints), 'Played this week, can’t afford a pick'],
        ]} />
        <DailyChart daily={d.daily} />
      </Section>

      <Section title="Do they come back?">
        <Tiles tiles={[
          ['Next day', pct(d.retention.d1.rate), `of ${num(d.retention.d1.of)} who joined`],
          ['After a week', pct(d.retention.d7.rate), `came back on day 7, of ${num(d.retention.d7.of)}`],
          ['After a month', pct(d.retention.d30.rate), `came back on day 30, of ${num(d.retention.d30.of)}`],
        ]} />
        <Cohorts cohorts={d.retention.cohorts} />
        <Funnel steps={d.funnel} />
      </Section>

      <Section title="When they play">
        <Heatmap hours={d.hours} />
      </Section>

      <Section title="How they play" sub={`From the latest ${num(d.behaviour.sample)} picks this week`}>
        <PickMix b={d.behaviour} />
        <Tiles tiles={[
          ['Time to decide', `${d.behaviour.decisionSec.toFixed(1)} s`, 'From the round opening (10 s window)'],
          ['Last-second picks', pct(d.behaviour.lastSecond), 'In the final 2 s before the lock'],
          ['Picks that win', pct(d.behaviour.winRate), 'Up/down picks with a gain'],
        ]} />
        <PlayAgain b={d.behaviour} />
      </Section>

      <Section title="Time in the app" sub={`${num(d.time.visits)} visits by ${num(d.time.players)} players in the last 7 days · typical visit ${mins(d.time.medianVisitMinutes)}`}>
        <Bars label="Visits by length" items={d.time.lengths.map((n, i) => ({ key: LENGTHS[i], label: LENGTHS[i], value: n, readout: `${LENGTHS[i]}: ${num(n)} visits` }))} labelEvery={1} />
      </Section>

      <Section title="Rooms" sub="Last 7 days">
        <Meter rows={d.rooms.map(r => ({ id: r.id, label: r.name, value: r.picks, note: `${num(r.picks)} picks · ${num(r.rounds)} rounds · ${r.rounds ? (r.picks / r.rounds).toFixed(1) : 0} a round` }))} />
      </Section>

      <Progress p={d.progress} />

      <Section title="Players to look at">
        <div className="grid grid--2 ins__lists">
          <PlayerList title="Slipping away" hint="Active on 3+ of the last 30 days, gone for a week. Worth a message."
            empty="No regulars have gone quiet." rows={d.slipping.map(p => ({ ...p, note: `${p.activeDays} days active · last ${dayLabel(p.lastActive)}` }))} onOpen={setPlayer} />
          <PlayerList title="Long play today" hint="3+ hours with the app open today. Check in on their wellbeing if it keeps happening."
            empty="Nobody has played 3+ hours today." rows={d.longPlay.map(p => ({ ...p, note: mins(p.minutes) }))} onOpen={setPlayer} />
        </div>
      </Section>

      <PlayerSheet id={player} onClose={() => setPlayer(null)} />
    </div>
  )
}

// ── XP, missions and leagues ──

function Progress({ p }: { p: ProgressInsights }) {
  const latest = p.missionDays[p.missionDays.length - 1]
  const inLeague = p.tiers.reduce((n, t) => n + t.thisWeek, 0)
  const moved = p.lastWeek.up + p.lastWeek.stay + p.lastWeek.down
  return (
    <>
      <Section title="Levels and streaks" sub={`${num(p.players)} players have made at least one call`}>
        <Tiles tiles={[
          ['Level 7 or more', pct(p.players ? p.levels.slice(3).reduce((n, l) => n + l.players, 0) / p.players : 0), 'About a week of regular play'],
          ['Hit the XP cap today', num(p.cappedToday), 'About 100 calls today: a long-play signal'],
          ['Best run of 5+', num(p.streakBadges.find(b => b.label === '5 in a row')?.players ?? 0), 'Players with the 5-in-a-row badge'],
        ]} />
        <Bars label="Players by level" labelEvery={1} height={100} defaultReadout="Players by level"
          items={p.levels.map(l => ({ key: l.label, label: `Lv ${l.label}`, value: l.players, readout: `Level ${l.label}: ${num(l.players)} players (${pct(p.players ? l.players / p.players : 0)})` }))} />
        <Meter rows={p.streakBadges.map(b => ({ id: b.label, label: b.label, value: b.players, note: `${num(b.players)} players` }))} />
        {p.cappedToday > 0 && <p className="small muted">Players at the XP cap stop earning XP for the day; nothing else changes. If the same names keep showing up, check Long play below.</p>}
      </Section>

      <Section title="Daily missions" sub="Last 14 days">
        <Tiles tiles={[
          ['Finished one today', num(latest?.any ?? 0)],
          ['All three today', num(latest?.all ?? 0), latest?.any ? `${pct(latest.all / latest.any)} of those who finished one` : undefined],
          ['Full sets', num(p.fullSetDays), 'Player-days with all three done'],
        ]} />
        <Bars label="Players finishing missions per day, last 14 days" labelEvery={2}
          series={[{ name: 'All three', cls: 'ins--returning' }, { name: 'Some, not all', cls: 'ins--new' }]}
          defaultReadout={`Players finishing missions per day · today ${num(latest?.any ?? 0)} (${num(latest?.all ?? 0)} all three)`}
          items={p.missionDays.map(d => ({
            key: String(d.day), label: dayLabel(d.day), value: d.any, parts: [d.all, d.any - d.all],
            readout: `${weekday(d.day)} ${dayLabel(d.day)}: ${num(d.any)} finished at least one, ${num(d.all)} all three`,
          }))} />
        <p className="small">Finished, of players who made progress on it</p>
        <Meter max={1} rows={p.missions.map(m => ({
          id: m.id, label: m.title, value: m.tried ? m.done / m.tried : 0,
          note: `${pct(m.tried ? m.done / m.tried : 0)} of ${num(m.tried)} · set on ${m.days} ${m.days === 1 ? 'day' : 'days'}`,
        }))} />
      </Section>

      <Section title="Weekly leagues" sub={`${num(inLeague)} players in ${num(p.leagueGroups)} ${p.leagueGroups === 1 ? 'group' : 'groups'} this week`}>
        <Meter rows={p.tiers.map(t => ({ id: t.tier, label: t.tier, value: t.players, note: `${num(t.players)} players · ${num(t.thisWeek)} playing this week` }))} />
        <p className="small muted">
          {moved ? <>Last week: <b>{num(p.lastWeek.up)}</b> moved up, <b>{num(p.lastWeek.stay)}</b> stayed, <b>{num(p.lastWeek.down)}</b> moved down.</> : 'No finished week yet.'}
          {' '}Weeks close on Monday 00:00 GMT.
        </p>
      </Section>
    </>
  )
}

export function Section({ title, sub, children }: { title: string; sub?: string; children: ReactNode }) {
  return (
    <section className="glass panel ins__section">
      <h3>{title}</h3>
      {sub && <p className="muted small">{sub}</p>}
      {children}
    </section>
  )
}

export function Tiles({ tiles }: { tiles: [string, string, string?][] }) {
  return (
    <div className="ins__tiles">
      {tiles.map(([label, value, hint]) => (
        <div key={label} className="ins__tile">
          <div className="stat__value">{value}</div>
          <div className="small">{label}</div>
          {hint && <div className="muted small">{hint}</div>}
        </div>
      ))}
    </div>
  )
}

// ── Bars: one or more stacked series over a row of columns, with a hover/focus readout ──

type Item = { key: string; label: string; value: number; parts?: number[]; readout: string }

export function Bars({ label, items, series, labelEvery = 5, height = 120, defaultReadout }: {
  label: string; items: Item[]; series?: { name: string; cls: string }[]; labelEvery?: number; height?: number; defaultReadout?: string
}) {
  const [hover, setHover] = useState<number | null>(null)
  const max = Math.max(1, ...items.map(i => i.value))
  return (
    <figure className="ins__chart">
      <div className="ins__readout small" aria-live="polite">{hover !== null ? items[hover].readout : defaultReadout ?? label}</div>
      {series && (
        <div className="ins__legend small">
          {series.map(s => <span key={s.name}><i className={`ins__swatch ${s.cls}`} />{s.name}</span>)}
        </div>
      )}
      <div className="ins__bars" style={{ height }} role="list" aria-label={label} onMouseLeave={() => setHover(null)}>
        {items.map((it, i) => (
          <div key={it.key} className={`ins__col ${hover === i ? 'on' : ''}`} role="listitem" tabIndex={0} aria-label={it.readout}
            onMouseEnter={() => setHover(i)} onFocus={() => setHover(i)} onBlur={() => setHover(null)}>
            <div className="ins__stack" style={{ height: `${(it.value / max) * 100}%` }}>
              {(it.parts ?? [it.value]).map((p, j) => p > 0 && (
                <span key={j} className={series?.[j]?.cls ?? 'ins--one'} style={{ flexGrow: p }} />
              ))}
            </div>
          </div>
        ))}
      </div>
      <div className="ins__axis small muted" aria-hidden="true">
        {items.map((it, i) => <span key={it.key}>{i % labelEvery === 0 || i === items.length - 1 ? it.label : ''}</span>)}
      </div>
    </figure>
  )
}

function DailyChart({ daily }: { daily: AdminInsights['daily'] }) {
  const latest = daily[daily.length - 1]
  return (
    <>
      <Bars label="Active players per day, last 30 days" series={[{ name: 'Returning', cls: 'ins--returning' }, { name: 'New that day', cls: 'ins--new' }]}
        defaultReadout={`Active players per day · today ${num(latest.active)} (${num(latest.new)} new)`}
        items={daily.map(d => ({
          key: String(d.day), label: dayLabel(d.day), value: d.active, parts: [d.active - d.new, d.new],
          readout: `${weekday(d.day)} ${dayLabel(d.day)}: ${num(d.active)} active, ${num(d.new)} new · ${num(d.rounds)} picks · ${d.active ? mins(d.appMinutes / d.active) : '0 min'} each`,
        }))} />
      <details className="ins__table">
        <summary className="small">Show as a table</summary>
        <table>
          <thead><tr><th>Day</th><th>Active</th><th>New</th><th>Picks</th><th>App time each</th></tr></thead>
          <tbody>
            {[...daily].reverse().map(d => (
              <tr key={d.day}><td>{weekday(d.day)} {dayLabel(d.day)}</td><td>{num(d.active)}</td><td>{num(d.new)}</td><td>{num(d.rounds)}</td>
                <td>{d.active ? mins(d.appMinutes / d.active) : '–'}</td></tr>
            ))}
          </tbody>
        </table>
      </details>
    </>
  )
}

/** Lime at an opacity that grows with the value: one hue, light→strong, receding to the surface at zero. */
const shade = (x: number) => ({ background: `rgba(193, 241, 98, ${x <= 0 ? 0.04 : 0.1 + 0.85 * Math.min(1, x)})`, color: x > 0.5 ? '#10132a' : undefined })

function Cohorts({ cohorts }: { cohorts: AdminInsights['retention']['cohorts'] }) {
  const top = Math.max(0.01, ...cohorts.flatMap(c => c.weeks.map(w => w ?? 0)))
  return (
    <div className="ins__scroll">
      <table className="ins__cohorts">
        <caption className="small muted">Share of each sign-up week still playing in week 1, 2, 3… after joining</caption>
        <thead><tr><th>Joined week of</th><th>Players</th>{[1, 2, 3, 4, 5, 6, 7].map(k => <th key={k}>Wk {k}</th>)}</tr></thead>
        <tbody>
          {cohorts.map(c => (
            <tr key={c.weekStart}>
              <td>{dayLabel(c.weekStart)}</td><td>{num(c.size)}</td>
              {c.weeks.map((w, k) => (
                <td key={k} className="ins__cell" style={w === null ? undefined : shade(w / top)}>{w === null ? '' : pct(w)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function Funnel({ steps }: { steps: AdminInsights['funnel'] }) {
  const first = Math.max(1, steps[0]?.count ?? 1)
  return (
    <div className="ins__funnel">
      <p className="small muted">Players who joined in the last 30 days</p>
      {steps.map((s, i) => (
        <div key={s.step} className="ins__fstep">
          <span className="small">{s.step}</span>
          <span className="ins__track"><span className="ins--one" style={{ width: `${(s.count / first) * 100}%` }} /></span>
          <span className="small num">{num(s.count)} · {pct(s.count / first)}
            {i > 0 && steps[i - 1].count > 0 && <span className="muted"> ({pct(s.count / steps[i - 1].count)} of previous)</span>}
          </span>
        </div>
      ))}
    </div>
  )
}

function Heatmap({ hours }: { hours: number[][] }) {
  const [hover, setHover] = useState<[number, number] | null>(null)
  const max = Math.max(1, ...hours.flat())
  const total = hours.flat().reduce((a, b) => a + b, 0)
  const busiest = hours.flatMap((row, d) => row.map((n, h) => ({ d, h, n }))).sort((a, b) => b.n - a.n)[0]
  const at = (h: number) => `${String(h).padStart(2, '0')}:00`
  return (
    <figure className="ins__chart">
      <div className="ins__readout small" aria-live="polite">
        {hover ? `${DAYS[hover[0]]} ${at(hover[1])}–${at((hover[1] + 1) % 24)}: ${num(hours[hover[0]][hover[1]])} picks`
          : total ? `Picks by hour, last 4 weeks · busiest: ${DAYS[busiest.d]} ${at(busiest.h)}` : 'No picks in the last 4 weeks'}
      </div>
      <div className="ins__heat" role="table" aria-label="Picks by weekday and hour (GMT), last 4 weeks" onMouseLeave={() => setHover(null)}>
        {hours.map((row, d) => (
          <div key={d} className="ins__hrow" role="row">
            <span className="small muted" role="rowheader">{DAYS[d]}</span>
            {row.map((n, h) => (
              <span key={h} role="cell" tabIndex={0} className={`ins__hcell ${hover?.[0] === d && hover?.[1] === h ? 'on' : ''}`}
                style={shade(n / max)} aria-label={`${DAYS[d]} ${at(h)}: ${n} picks`}
                onMouseEnter={() => setHover([d, h])} onFocus={() => setHover([d, h])} onBlur={() => setHover(null)} />
            ))}
          </div>
        ))}
        <div className="ins__hrow ins__hours small muted" aria-hidden="true">
          <span />{Array.from({ length: 24 }, (_, h) => <span key={h}>{h % 3 === 0 ? h : ''}</span>)}
        </div>
      </div>
      <div className="ins__scale small muted" aria-hidden="true">Fewer <i /> More</div>
    </figure>
  )
}

function PickMix({ b }: { b: AdminInsights['behaviour'] }) {
  const all = Math.max(1, b.up + b.down + b.pass)
  const parts = [{ n: b.up, name: 'Up', cls: 'ins--up' }, { n: b.down, name: 'Down', cls: 'ins--down' }, { n: b.pass, name: 'Pass', cls: 'ins--pass' }]
  return (
    <div className="ins__mix" role="img" aria-label={parts.map(p => `${p.name} ${pct(p.n / all)}`).join(', ')}>
      {parts.map(p => p.n > 0 && (
        <span key={p.name} className={p.cls} style={{ flexGrow: p.n }}><b>{p.name}</b> {pct(p.n / all)}</span>
      ))}
    </div>
  )
}

function PlayAgain({ b }: { b: AdminInsights['behaviour'] }) {
  const chasing = b.againAfterLoss > b.againAfterWin + 0.05
  return (
    <div className="ins__again">
      <p className="small">Played the next round after…</p>
      <Meter rows={[
        { id: 'win', label: 'a win', value: b.againAfterWin, note: pct(b.againAfterWin) },
        { id: 'loss', label: 'a loss', value: b.againAfterLoss, note: pct(b.againAfterLoss) },
        { id: 'pass', label: 'a pass', value: b.againAfterPass, note: pct(b.againAfterPass) },
      ]} max={1} />
      {chasing && <p className="small ins__flag">Players keep going more after losing than after winning. That can be chasing losses: worth watching, and a reason to keep the daily points cap.</p>}
    </div>
  )
}

function Meter({ rows, max }: { rows: { id: string; label: string; value: number; note: string }[]; max?: number }) {
  const top = max ?? Math.max(1, ...rows.map(r => r.value))
  return (
    <ul className="ins__meter">
      {rows.map(r => (
        <li key={r.id}>
          <span className="small">{r.label}</span>
          <span className="ins__track"><span className="ins--one" style={{ width: `${(r.value / top) * 100}%` }} /></span>
          <span className="small muted">{r.note}</span>
        </li>
      ))}
    </ul>
  )
}

function PlayerList({ title, hint, empty, rows, onOpen }: {
  title: string; hint: string; empty: string; rows: { id: string; name: string; note: string }[]; onOpen: (id: string) => void
}) {
  return (
    <div>
      <h4>{title}</h4>
      <p className="muted small">{hint}</p>
      <ul className="rows ins__people">
        {rows.length === 0 && <li className="row muted small">{empty}</li>}
        {rows.map(p => (
          <li key={p.id} className="row">
            <button className="ins__person" onClick={() => onOpen(p.id)}>
              <Avatar id={p.id} size={28} />
              <span className="row__main"><b>{p.name}</b><span className="muted small">{p.note}</span></span>
              <span className="feature-row__go">→</span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}

// ── One player ──────────────────────────────────────────────────────────

export function PlayerSheet({ id, onClose }: { id: string | null; onClose: () => void }) {
  return (
    <Sheet open={!!id} onClose={onClose} title="Player activity">
      {id && <PlayerDetail id={id} />}
    </Sheet>
  )
}

function PlayerDetail({ id }: { id: string }) {
  const { data: p, error } = useAsync<PlayerActivity>(() => api.getPlayerActivity(id), [id])
  if (error) return <p className="error">{error}</p>
  if (!p) return <p className="muted">Loading…</p>
  const picks = p.picks.up + p.picks.down + p.picks.pass
  return (
    <div className="ins ins--sheet">
      <div className="row">
        <Avatar id={p.id} size={40} />
        <span className="row__main">
          <b>{p.name} {p.status === 'suspended' && <span className="tag">suspended</span>}</b>
          <span className="muted small">{p.email} · joined {dayLabel(p.joinedAt)} · {p.lastActiveAt ? `last active ${timeAgo(p.lastActiveAt)}` : 'never played'}</span>
        </span>
        <span className="num">{fmt(p.points)}</span>
      </div>
      <Tiles tiles={[
        ['Active days', `${p.activeDays} of 30`],
        ['Visits', num(p.visits), p.visits ? `about ${mins(p.avgVisitMinutes)} each` : 'last 30 days'],
        ['Rounds played', num(p.rounds), `${pct(p.winRate)} won · net ${signed(p.net)}`],
      ]} />
      <Bars label="Picks per day, last 30 days" defaultReadout="Picks per day, last 30 days"
        items={p.days.map(d => ({ key: String(d.day), label: dayLabel(d.day), value: d.rounds, readout: `${weekday(d.day)} ${dayLabel(d.day)}: ${num(d.rounds)} picks, net ${signed(d.net)}` }))} height={80} />
      <Bars label="App time per day, last 30 days" defaultReadout="App time per day, last 30 days"
        items={p.days.map(d => ({ key: String(d.day), label: dayLabel(d.day), value: d.appMinutes, readout: `${weekday(d.day)} ${dayLabel(d.day)}: ${mins(d.appMinutes)}` }))} height={80} />
      <dl className="ins__facts small">
        <dt>Level</dt><dd>{p.progress.level} · {num(p.progress.xp)} XP{p.progress.xpToday > 0 && ` · ${num(p.progress.xpToday)} today`}{p.progress.xpToday >= 1500 && ' (at the daily cap)'}</dd>
        <dt>Right in a row</dt><dd>{p.progress.streak} now · best {p.progress.bestStreak}</dd>
        <dt>League</dt><dd>{p.progress.tier}{p.progress.leagueRank ? ` · #${p.progress.leagueRank} of ${p.progress.leagueSize} this week, score ${p.progress.leagueScore.toFixed(1)}` : ' · not playing this week'}</dd>
        <dt>Missions</dt><dd>{p.progress.missionsDone7} done in 7 days · {p.progress.fullSetDays} full {p.progress.fullSetDays === 1 ? 'set' : 'sets'} in all</dd>
        <dt>Picks</dt><dd>{picks ? `${pct(p.picks.up / picks)} up · ${pct(p.picks.down / picks)} down · ${pct(p.picks.pass / picks)} pass` : 'None yet'}</dd>
        <dt>Last-second picks</dt><dd>{pct(p.lastSecond)}</dd>
        <dt>Favourite room</dt><dd>{p.favouriteRoom || '–'}</dd>
        <dt>Daily points</dt><dd>claimed {p.dailyClaims} times in 30 days</dd>
        <dt>Invites</dt><dd>{p.invited} friends invited, {p.invitedPlayed} played 4+ rounds{p.invitedBy && ` · invited by ${p.invitedBy}`}</dd>
      </dl>
    </div>
  )
}
