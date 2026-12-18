import { AudioLines, ChevronRight, Clock, LogOut, Pencil, RotateCcw, ShieldCheck, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { Art, Avatar, badgeFor, artSrcSet } from '../components/Art'
import { api, usingMock, type User } from '../api'
import { fmt, navigate, useAsync } from '../hooks'
import { History } from './History'
import { BadgeSticker } from '../stickers/Badges'
import { LevelCard } from '../components/Level'
import { SoundSettings } from '../sound/SoundSettings'
import { NotificationSettings } from '../notifications/NotificationSettings'

export function Profile({ me, onHistory, onSignOut }: { me: User; onHistory: () => void; onSignOut: () => void }) {
  const { data: history } = useAsync(() => api.getHistory(), [])
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(me.name)
  const [nameError, setNameError] = useState<string | null>(null)

  async function saveName(e: React.FormEvent) {
    e.preventDefault()
    try { await api.updateProfile({ name }); setEditing(false); setNameError(null) }
    catch (err) { setNameError((err as Error).message) }
  }

  async function readyDaily() {
    const { readyDailyNow } = await import('../api/mock')
    readyDailyNow()
    navigate('wallet')
  }
  const played = history?.filter(h => h.pick !== 'pass') ?? []
  const wins = played.filter(h => h.delta > 0).length
  const net = played.reduce((sum, h) => sum + h.delta, 0)

  async function reset() {
    const { resetMock } = await import('../api/mock')
    resetMock()
    location.reload()
  }

  async function toggleAdmin() {
    const { setMockRole } = await import('../api/mock')
    setMockRole(me.role === 'admin' ? 'player' : 'admin')
  }

  return (
    <div className="screen">
      <section className="glass profile">
        <a href="#/wallet/spend" className="profile__avatar" aria-label="Change avatar">
          <Avatar id={me.id} asset={me.avatar} size={64} />
          <span className="profile__edit"><Pencil size={12} /></span>
        </a>
        <div className="profile__who">
          {editing ? (
            <form className="inline-form" onSubmit={saveName}>
              <input value={name} onChange={e => setName(e.target.value)} maxLength={24} autoFocus aria-label="Display name" />
              <button className="cta cta--small">Save</button>
              <button type="button" className="link" onClick={() => { setEditing(false); setName(me.name) }}>Cancel</button>
            </form>
          ) : (
            <h2>{me.name} {me.role === 'admin' && <span className="tag">admin</span>}
              <button className="icon-btn icon-btn--small" onClick={() => setEditing(true)} aria-label="Edit name"><Pencil size={13} /></button>
            </h2>
          )}
          {nameError && <span className="error small">{nameError}</span>}
          <span className="muted small">{me.email}</span>
          <a href="#/wallet" className="balance"><Art name="currency-spark-mini" size={20} /> <span className="num">{fmt(me.points)}</span> <small>PTS</small></a>
        </div>
        <img src="/sorofam/art/points-treasure.webp" srcSet={artSrcSet('/sorofam/art/points-treasure.webp')} sizes="96px" width={96} height={96} alt="" className="profile__art" />
      </section>

      <LevelCard xp={me.xp} />

      <div className="grid">
        <Stat label="Rounds played" value={String(played.length)} />
        <Stat label="Win rate" value={played.length ? `${Math.round((wins / played.length) * 100)}%` : '—'} />
        <Stat label="Net points" value={(net >= 0 ? '+' : '') + fmt(net)} />
        <Stat label="Passed" value={String((history?.length ?? 0) - played.length)} />
      </div>

      {!!me.badges.length && (
        <section>
          <h3>Badges</h3>
          <div className="prizes">
            {me.badges.map(b => <span key={b} className="prize"><BadgeSticker art={badgeFor(b)} size={22} seenKey={`badge:${b}`} /> {b}</span>)}
          </div>
        </section>
      )}

      <section>
        <div className="screen__head">
          <h3>Recent rounds</h3>
          <button className="link" onClick={onHistory}>See all <ChevronRight size={14} /></button>
        </div>
        <History limit={3} embedded />
      </section>

      <NotificationSettings />

      <SoundSettings />

      <p className="muted small note">
        Skyvult uses fictional charts and free play points only. Points can't be bought, sold or cashed out.
      </p>

      <button className="btn-ghost" onClick={onSignOut}><LogOut size={15} /> Sign out</button>

      {usingMock && (
        <div className="dev glass">
          <span className="small muted">Demo tools</span>
          <button className="link" onClick={toggleAdmin}>
            <ShieldCheck size={14} /> {me.role === 'admin' ? 'Back to player view' : 'Make me an admin'}
          </button>
          <button className="link" onClick={readyDaily}><Clock size={14} /> Make daily points ready</button>
          <a className="link" href="#/lab"><Sparkles size={14} /> Sticker lab</a>
          {import.meta.env.DEV && <a className="link" href="#/sounds"><AudioLines size={14} /> Sound lab</a>}
          <button className="link" onClick={reset}><RotateCcw size={14} /> Reset demo data</button>
        </div>
      )}
    </div>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="glass stat">
      <div className="stat__value">{value}</div>
      <div className="muted small">{label}</div>
    </div>
  )
}
