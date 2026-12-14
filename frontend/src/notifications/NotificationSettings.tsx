import { BellRing, Mail, MessageSquareText, Phone, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, usingMock, type NotificationPrefs, type NotifyChannel, type NotifyTopic } from '../api'
import { Toggle } from '../sound/SoundSettings'
import './notifications.css'

const TOPICS: { id: NotifyTopic; label: string; hint: string }[] = [
  { id: 'team', label: 'Team replies', hint: 'When the Skyvult team answers you' },
  { id: 'tournaments', label: 'Tournaments', hint: 'Before one you joined starts' },
  { id: 'daily', label: 'Daily points', hint: 'When your free points are ready' },
  { id: 'invites', label: 'Invites', hint: 'When a friend you invited plays' },
  { id: 'news', label: 'News', hint: 'New rooms and features, a few times a month' },
]

/** Profile section: which messages arrive by email or text, and the phone number for texts. */
export function NotificationSettings() {
  const [prefs, setPrefs] = useState<NotificationPrefs | null>(null)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => { api.getNotificationPrefs().then(setPrefs, (e: Error) => setError(String(e.message ?? e))) }, [])

  async function flip(topic: NotifyTopic, ch: NotifyChannel, on: boolean) {
    if (!prefs) return
    const next = { ...prefs.topics[topic], [ch]: on }
    setPrefs({ ...prefs, topics: { ...prefs.topics, [topic]: next } }) // optimistic
    try { setPrefs(await api.updateNotificationPrefs({ [topic]: next })) } catch (e) { setError((e as Error).message) }
  }

  return (
    <section className="glass panel notify" aria-labelledby="notify-title">
      <h3 id="notify-title"><BellRing size={16} /> Notifications</h3>
      {error && <p className="error" role="alert">{error}</p>}
      {!prefs ? <p className="muted small">Loading…</p> : (
        <>
          <div className="notify__contact">
            <span className="notify__contact-row"><Mail size={15} /> <span className="notify__value">{prefs.email}</span></span>
            <PhoneRow prefs={prefs} onChange={p => { setPrefs(p); setError(null) }} />
          </div>
          <table className="notify__grid">
            <thead><tr><th scope="col"><span className="sr-only">Topic</span></th><th scope="col">Email</th><th scope="col">Text</th></tr></thead>
            <tbody>
              {TOPICS.map(t => (
                <tr key={t.id}>
                  <th scope="row"><span>{t.label}</span><span className="muted small">{t.hint}</span></th>
                  <td><Toggle label={`${t.label} by email`} checked={prefs.topics[t.id].email} onChange={on => flip(t.id, 'email', on)} /></td>
                  <td><Toggle label={`${t.label} by text`} checked={prefs.topics[t.id].sms} disabled={!prefs.phone} onChange={on => flip(t.id, 'sms', on)} /></td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="muted small">
            {prefs.phone ? 'Switch texts off here any time.' : 'Add your phone number to get texts (Ghana, Senegal and Côte d\'Ivoire for now).'}
            {' '}Account emails (sign-in help, password reset) always arrive. We never send points offers, prizes or links in texts.
          </p>
        </>
      )}
    </section>
  )
}

function PhoneRow({ prefs, onChange }: { prefs: NotificationPrefs; onChange: (p: NotificationPrefs) => void }) {
  const [editing, setEditing] = useState(false)
  const [phone, setPhone] = useState('')
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<{ text: string; bad?: boolean } | null>(null)

  async function run(fn: () => Promise<void>) {
    setBusy(true); setMsg(null)
    try { await fn() } catch (e) { setMsg({ text: (e as Error).message, bad: true }) } finally { setBusy(false) }
  }
  const send = (e?: React.FormEvent) => { e?.preventDefault(); return run(async () => {
    const r = await api.startPhoneCheck(phone || prefs.phonePending || '')
    onChange(await api.getNotificationPrefs())
    setMsg({ text: usingMock && r.devCode ? `Demo: no text is really sent. Your code is ${r.devCode}.` : 'We texted you a 6-digit code.' })
  }) }
  const confirm = (e: React.FormEvent) => { e.preventDefault(); return run(async () => {
    onChange(await api.confirmPhone(code)); setEditing(false); setCode(''); setPhone('')
  }) }
  const remove = () => run(async () => { onChange(await api.removePhone()); setEditing(false) })

  if (prefs.phonePending) {
    return (
      <form className="notify__phone" onSubmit={confirm}>
        <span className="notify__contact-row"><Phone size={15} /> <span>Code sent to <b>{prefs.phonePending}</b></span></span>
        <span className="notify__inline">
          <input className="notify__input" inputMode="numeric" autoComplete="one-time-code" maxLength={6} placeholder="6-digit code"
            aria-label="Code from the text" value={code} onChange={e => setCode(e.target.value.replace(/\D/g, ''))} />
          <button className="cta cta--sm" disabled={busy || code.length !== 6}>Confirm</button>
          <button type="button" className="link small" disabled={busy} onClick={() => send()}>Send again</button>
          <button type="button" className="link small" disabled={busy} onClick={remove}>Cancel</button>
        </span>
        {msg && <span className={`small ${msg.bad ? 'error' : 'muted'}`} role="status">{msg.text}</span>}
      </form>
    )
  }
  if (prefs.phone && !editing) {
    return (
      <span className="notify__contact-row">
        <Phone size={15} /> <span className="notify__value">{prefs.phone}</span>
        <button className="link small" onClick={() => setEditing(true)}>Change</button>
        <button className="link small" disabled={busy} onClick={remove} aria-label="Remove phone number"><Trash2 size={13} /></button>
      </span>
    )
  }
  if (!editing) {
    return <button className="link notify__add" onClick={() => setEditing(true)}><MessageSquareText size={15} /> Add a phone number for texts</button>
  }
  return (
    <form className="notify__phone" onSubmit={send}>
      <span className="notify__inline">
        <input className="notify__input" type="tel" inputMode="tel" autoComplete="tel" placeholder="+233 20 123 4567" aria-label="Phone number with country code"
          value={phone} onChange={e => setPhone(e.target.value)} />
        <button className="cta cta--sm" disabled={busy || phone.trim().length < 8}>Send code</button>
        <button type="button" className="link small" onClick={() => { setEditing(false); setMsg(null) }}>Cancel</button>
      </span>
      {msg && <span className={`small ${msg.bad ? 'error' : 'muted'}`} role="status">{msg.text}</span>}
    </form>
  )
}
