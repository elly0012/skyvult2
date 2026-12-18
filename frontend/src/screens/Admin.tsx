import { Activity, Ban, CirclePause, CirclePlay, Minus, Plus, RotateCcw, Search, ShieldAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, type AdminPlayer, type User } from '../api'
import { Art, Avatar } from '../components/Art'
import { Empty } from '../components/Mascot'
import { Sheet } from '../components/Sheet'
import { fmt, navigate, timeAgo, useAsync } from '../hooks'
import { AdminInbox } from './Chat'
import { AdminNotifications } from '../notifications/AdminNotifications'
import { Insights, PlayerSheet } from './AdminInsights'
import { SystemDashboard } from './AdminSystem'

const sections = [
  { id: 'overview', label: 'Overview' },
  { id: 'insights', label: 'Insights' },
  { id: 'system', label: 'System' },
  { id: 'players', label: 'Players' },
  { id: 'rooms', label: 'Rooms' },
  { id: 'tournaments', label: 'Tournaments' },
  { id: 'inbox', label: 'Inbox' },
  { id: 'notify', label: 'Notifications' },
  { id: 'investors', label: 'Investor enquiries' },
] as const
type Section = typeof sections[number]['id']

/**
 * Team tools. The UI hides this from players, but the real protection is the server:
 * every /api/admin/* call must check the session's role (see API.md).
 */
export function Admin({ me, section = 'overview' }: { me: User; section?: string }) {
  const current = (sections.some(s => s.id === section) ? section : 'overview') as Section
  if (me.role !== 'admin') {
    return <div className="screen"><Empty text="This area is for the Skyvult team." art="art-sky-scout" /></div>
  }
  return (
    <div className="screen">
      <h2 className="screen__title"><ShieldAlert size={20} /> Admin</h2>
      <nav className="chips" aria-label="Admin sections">
        {sections.map(s => (
          <button key={s.id} className={`chip ${current === s.id ? 'on' : ''}`} aria-current={current === s.id}
            onClick={() => navigate(`admin/${s.id}`)}>{s.label}</button>
        ))}
      </nav>
      {current === 'overview' && <Overview />}
      {current === 'insights' && <Insights />}
      {current === 'system' && <SystemDashboard />}
      {current === 'players' && <Players />}
      {current === 'rooms' && <AdminRooms />}
      {current === 'tournaments' && <NewTournament />}
      {current === 'inbox' && <AdminInbox />}
      {current === 'notify' && <AdminNotifications />}
      {current === 'investors' && <Leads />}
    </div>
  )
}

function Overview() {
  const { data: o, error, reload } = useAsync(() => api.getAdminOverview(), [])
  if (error) return <p className="error">{error}</p>
  if (!o) return <p className="muted">Loading…</p>
  const tiles: [string, string, string?][] = [
    ['Players', String(o.players)],
    ['Playing now', String(o.activeNow)],
    ['Sign-ups today', String(o.signupsToday)],
    ['Rounds today', String(o.roundsToday)],
    ['Points in circulation', fmt(o.pointsInCirculation)],
    ['Referrals this week', String(o.referralsThisWeek)],
  ]
  return (
    <>
      <div className="grid grid--3">
        {tiles.map(([label, value]) => (
          <div key={label} className="glass stat"><div className="stat__value">{value}</div><div className="muted small">{label}</div></div>
        ))}
      </div>
      <button className={`glass feature-row ${o.openThreads ? 'feature-row--hot' : ''}`} onClick={() => navigate('admin/inbox')}>
        <Art name="ui-feedback" size={36} />
        <span><b>{o.openThreads} message{o.openThreads === 1 ? '' : 's'} waiting for a reply</b><span className="muted small">Players see replies from “Skyvult team”</span></span>
        <span className="feature-row__go">→</span>
      </button>
      <button className="link" onClick={reload}><RotateCcw size={14} /> Refresh</button>
    </>
  )
}

function Players() {
  const [q, setQ] = useState('')
  const [query, setQuery] = useState('')
  useEffect(() => { const id = setTimeout(() => setQuery(q), 250); return () => clearTimeout(id) }, [q])
  const { data: players, error, reload } = useAsync(() => api.listPlayers(query), [query])
  const [editing, setEditing] = useState<AdminPlayer | null>(null)
  const [viewing, setViewing] = useState<string | null>(null)
  const [msg, setMsg] = useState<string | null>(null)

  async function toggle(p: AdminPlayer) {
    setMsg(null)
    try {
      await api.setPlayerStatus(p.id, p.status === 'active' ? 'suspended' : 'active')
      reload()
    } catch (e) { setMsg((e as Error).message) }
  }

  return (
    <>
      <label className="search">
        <Search size={16} />
        <input value={q} onChange={e => setQ(e.target.value)} placeholder="Search by name or email" aria-label="Search players" />
      </label>
      {(error || msg) && <p className="error" role="alert">{error ?? msg}</p>}
      <ul className="glass rows">
        {players?.length === 0 && <li className="row muted">No players match “{query}”.</li>}
        {players?.map(p => (
          <li key={p.id} className={`row ${p.status === 'suspended' ? 'row--off' : ''}`}>
            <Avatar id={p.id} size={32} />
            <span className="row__main">
              <b>{p.name} {p.status === 'suspended' && <span className="tag">suspended</span>}</b>
              <span className="muted small">{p.email} · {p.rounds} rounds · joined {timeAgo(p.joinedAt)}</span>
            </span>
            <span className="num">{fmt(p.points)}</span>
            <span className="row__actions">
              <button className="chip" onClick={() => setViewing(p.id)} aria-label={`Activity of ${p.name}`}><Activity size={13} /> Activity</button>
              <button className="chip" onClick={() => setEditing(p)}>Points</button>
              <button className="chip" onClick={() => toggle(p)} aria-label={p.status === 'active' ? `Suspend ${p.name}` : `Restore ${p.name}`}>
                {p.status === 'active' ? <><Ban size={13} /> Suspend</> : 'Restore'}
              </button>
            </span>
          </li>
        ))}
      </ul>
      <Sheet open={!!editing} onClose={() => setEditing(null)} title={`Adjust points · ${editing?.name ?? ''}`}>
        {editing && <AdjustForm player={editing} onDone={() => { setEditing(null); reload() }} />}
      </Sheet>
      <PlayerSheet id={viewing} onClose={() => setViewing(null)} />
    </>
  )
}

function AdjustForm({ player, onDone }: { player: AdminPlayer; onDone: () => void }) {
  const [amount, setAmount] = useState('10')
  const [sign, setSign] = useState<1 | -1>(1)
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const value = sign * Number(amount)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError(null)
    try { await api.adjustPoints(player.id, value, reason); onDone() }
    catch (err) { setError((err as Error).message); setBusy(false) }
  }

  return (
    <form className="form" onSubmit={submit}>
      <p className="muted small">Balance now: <b className="num">{fmt(player.points)}</b>. Adjustments show in the player's wallet with your reason, signed “by the team”.</p>
      <div className="form__row">
        <div className="segmented segmented--tight" role="radiogroup" aria-label="Add or remove" style={{ ['--n' as string]: 2 }}>
          <span className="segmented__pill" style={{ ['--i' as string]: sign === 1 ? 0 : 1 }} aria-hidden="true" />
          <button type="button" role="radio" aria-checked={sign === 1} className={sign === 1 ? 'on' : ''} onClick={() => setSign(1)}><Plus size={14} /> Add</button>
          <button type="button" role="radio" aria-checked={sign === -1} className={sign === -1 ? 'on' : ''} onClick={() => setSign(-1)}><Minus size={14} /> Remove</button>
        </div>
        <label className="field"><span>Amount</span><input type="number" min={0.01} step={0.01} value={amount} onChange={e => setAmount(e.target.value)} required /></label>
      </div>
      <label className="field"><span>Reason</span><input value={reason} onChange={e => setReason(e.target.value)} placeholder="e.g. Round glitch refund" maxLength={80} required /></label>
      {error && <p className="error" role="alert">{error}</p>}
      <button className="cta" disabled={busy || !(Number(amount) > 0)}>{sign === 1 ? 'Add' : 'Remove'} {Number(amount) > 0 ? fmt(Number(amount)) : ''} points</button>
    </form>
  )
}

function AdminRooms() {
  const { data: rooms, error, reload } = useAsync(() => api.listAdminRooms(), [])
  const [msg, setMsg] = useState<string | null>(null)
  async function toggle(id: string, paused: boolean) {
    setMsg(null)
    try { await api.setRoomPaused(id, paused); reload() } catch (e) { setMsg((e as Error).message) }
  }
  return (
    <>
      {(error || msg) && <p className="error" role="alert">{error ?? msg}</p>}
      <p className="muted small">Pausing lets the current round finish, then stops new rounds and hides the room from players.</p>
      <ul className="glass rows">
        {rooms?.map(r => (
          <li key={r.id} className={`row ${r.paused ? 'row--off' : ''}`}>
            <span className="row__main"><b>{r.name} {r.paused && <span className="tag">paused</span>}</b><span className="muted small">{r.chartName} · {fmt(r.stake)} pts per pick</span></span>
            <button className="chip" onClick={() => toggle(r.id, !r.paused)}>
              {r.paused ? <><CirclePlay size={14} /> Resume</> : <><CirclePause size={14} /> Pause</>}
            </button>
          </li>
        ))}
      </ul>
    </>
  )
}

const local = (t: number) => {
  const d = new Date(t - new Date().getTimezoneOffset() * 60_000)
  return d.toISOString().slice(0, 16)
}

function NewTournament() {
  const { data: rooms } = useAsync(() => api.listAdminRooms(), [])
  const start = Math.ceil(Date.now() / 3_600_000) * 3_600_000
  const [f, setF] = useState({
    name: '', description: '', roomId: 'cup', startsAt: local(start), endsAt: local(start + 3_600_000),
    maxPlayers: '64', p1: '', p2: '', p3: '',
  })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [done, setDone] = useState<string | null>(null)
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>) => setF(v => ({ ...v, [k]: e.target.value }))

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      await api.createTournament({
        name: f.name.trim(), description: f.description.trim(), roomId: f.roomId,
        startsAt: new Date(f.startsAt).getTime(), endsAt: new Date(f.endsAt).getTime(),
        maxPlayers: Number(f.maxPlayers), prizes: [f.p1, f.p2, f.p3].map(p => p.trim()).filter(Boolean),
      })
      setDone(f.name.trim())
      setF(v => ({ ...v, name: '', description: '', p1: '', p2: '', p3: '' }))
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="glass form panel" onSubmit={submit}>
      <h3>New tournament</h3>
      <p className="muted small">Tournaments are always free to enter. Prizes are badges only — never cash or goods.</p>
      <label className="field"><span>Name</span><input value={f.name} onChange={set('name')} maxLength={40} required /></label>
      <label className="field"><span>Description</span><textarea rows={2} value={f.description} onChange={set('description')} maxLength={160} /></label>
      <div className="form__row">
        <label className="field"><span>Room</span>
          <select value={f.roomId} onChange={set('roomId')}>{rooms?.map(r => <option key={r.id} value={r.id}>{r.name}</option>)}</select>
        </label>
        <label className="field"><span>Max players</span><input type="number" min={2} value={f.maxPlayers} onChange={set('maxPlayers')} /></label>
      </div>
      <div className="form__row">
        <label className="field"><span>Starts</span><input type="datetime-local" value={f.startsAt} onChange={set('startsAt')} /></label>
        <label className="field"><span>Ends</span><input type="datetime-local" value={f.endsAt} onChange={set('endsAt')} /></label>
      </div>
      <div className="form__row form__row--3">
        <label className="field"><span><Art name="badges-gold" size={16} /> 1st badge</span><input value={f.p1} onChange={set('p1')} placeholder="Cup · 1st" /></label>
        <label className="field"><span><Art name="badges-silver" size={16} /> 2nd badge</span><input value={f.p2} onChange={set('p2')} placeholder="Cup · 2nd" /></label>
        <label className="field"><span><Art name="badges-bronze" size={16} /> 3rd badge</span><input value={f.p3} onChange={set('p3')} placeholder="Cup · 3rd" /></label>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {done && <p className="ok" role="status">“{done}” is live in Tournaments.</p>}
      <button className="cta" disabled={busy}>{busy ? 'Creating…' : 'Create tournament'}</button>
    </form>
  )
}

function Leads() {
  const { data: leads, error } = useAsync(() => api.listInvestorLeads(), [])
  if (error) return <p className="error">{error}</p>
  if (leads?.length === 0) return <Empty text="No enquiries yet. They arrive from the public investor page." art="art-room-champion" />
  return (
    <ul className="glass rows">
      {leads?.map(l => (
        <li key={l.id} className="row row--top">
          <span className="row__main">
            <b>{l.name}{l.firm ? ` · ${l.firm}` : ''}</b>
            <a className="muted small" href={`mailto:${l.email}`}>{l.email}</a>
            <span className="lead__msg">{l.message}</span>
          </span>
          <span className="muted small">{timeAgo(l.at)}</span>
        </li>
      ))}
    </ul>
  )
}
