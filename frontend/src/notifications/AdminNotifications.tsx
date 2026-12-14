import { Mail, Megaphone, MessageSquareText, Send } from 'lucide-react'
import { useMemo, useState } from 'react'
import { api, type NotifyChannel, type OutboxItem } from '../api'
import { timeAgo, useAsync } from '../hooks'
import { renderEmail, renderSms, SAMPLE, TEMPLATES, type TemplateId } from './templates'
import './notifications.css'

/** Admin: preview every template, send yourself a test, send an announcement, read the outbox. */
export function AdminNotifications() {
  const [refresh, setRefresh] = useState(0)
  return (
    <div className="anotify">
      <Preview onSent={() => setRefresh(r => r + 1)} />
      <Announce onSent={() => setRefresh(r => r + 1)} />
      <Outbox refresh={refresh} />
    </div>
  )
}

function Preview({ onSent }: { onSent: () => void }) {
  const [id, setId] = useState<TemplateId>('welcome')
  const [channel, setChannel] = useState<NotifyChannel>('email')
  const [msg, setMsg] = useState<{ text: string; bad?: boolean } | null>(null)
  const meta = TEMPLATES.find(t => t.id === id)!
  const ch: NotifyChannel = meta.sms ? channel : 'email'
  const email = useMemo(() => renderEmail(id, SAMPLE), [id])
  const sms = useMemo(() => (meta.sms ? renderSms(id, SAMPLE) : null), [id, meta.sms])

  async function test() {
    setMsg(null)
    try {
      const item = await api.sendTestNotification(id, ch)
      setMsg({ text: `Sent to ${item.to}.` }); onSent()
    } catch (e) { setMsg({ text: (e as Error).message, bad: true }) }
  }

  return (
    <section className="glass panel" aria-labelledby="tpl-title">
      <h3 id="tpl-title"><Mail size={16} /> Messages</h3>
      <div className="anotify__bar">
        <select className="anotify__select" aria-label="Message" value={id} onChange={e => { setId(e.target.value as TemplateId); setMsg(null) }}>
          {TEMPLATES.map(t => <option key={t.id} value={t.id}>{t.label}</option>)}
        </select>
        <div className="segmented glass" role="tablist" aria-label="Channel" style={{ ['--n' as string]: 2 }}>
          <span className="segmented__pill" style={{ ['--i' as string]: ch === 'email' ? 0 : 1 }} />
          <button role="tab" aria-selected={ch === 'email'} className={ch === 'email' ? 'on' : ''} onClick={() => setChannel('email')}><Mail size={14} /> Email</button>
          <button role="tab" aria-selected={ch === 'sms'} className={ch === 'sms' ? 'on' : ''} disabled={!meta.sms} onClick={() => setChannel('sms')}><MessageSquareText size={14} /> Text</button>
        </div>
        <button className="cta cta--sm" onClick={test}><Send size={14} /> Send me a test</button>
      </div>
      {msg && <p className={`small ${msg.bad ? 'error' : 'muted'}`} role="status">{msg.text}</p>}
      {ch === 'email' ? (
        <div className="anotify__email">
          <p className="small"><span className="muted">Subject</span> <b>{email.subject}</b></p>
          {/* Sandboxed: no scripts, no navigation from the preview. */}
          <iframe title={`${meta.label} email preview`} sandbox="" srcDoc={email.html} className="anotify__frame" loading="lazy" />
        </div>
      ) : sms && (
        <div className="anotify__sms">
          <div className="anotify__bubble">{sms.text}</div>
          <p className={`small ${sms.segments > 1 ? 'warn' : 'muted'}`}>{sms.text.length} characters · {sms.segments} {sms.segments > 1 ? 'texts (costs more)' : 'text'}</p>
        </div>
      )}
      <p className="muted small">Preview uses sample data. Topic: {meta.topic}{meta.topic === 'account' ? ' (always sent)' : ' (players choose)'}.</p>
    </section>
  )
}

function Announce({ onSent }: { onSent: () => void }) {
  const [subject, setSubject] = useState('')
  const [text, setText] = useState('')
  const [channels, setChannels] = useState<NotifyChannel[]>(['email'])
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<{ text: string; bad?: boolean } | null>(null)
  const sms = renderSms('announcement', { text })
  const toggle = (c: NotifyChannel) => setChannels(cs => (cs.includes(c) ? cs.filter(x => x !== c) : [...cs, c]))

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setBusy(true); setMsg(null)
    try {
      const r = await api.sendAnnouncement({ subject, text, channels })
      setMsg({ text: `Sent ${r.sent}${r.skipped ? `, skipped ${r.skipped} (not opted in or no phone)` : ''}.` })
      setSubject(''); setText(''); onSent()
    } catch (err) { setMsg({ text: (err as Error).message, bad: true }) } finally { setBusy(false) }
  }

  return (
    <form className="glass panel form" onSubmit={submit} aria-labelledby="ann-title">
      <h3 id="ann-title"><Megaphone size={16} /> Announcement</h3>
      <p className="muted small">Goes only to players who turned on News for that channel. No links, no prizes or points offers.</p>
      <label className="field"><span>Subject (email)</span>
        <input value={subject} maxLength={80} onChange={e => setSubject(e.target.value)} placeholder="New room: Calm Waters" />
      </label>
      <label className="field"><span>Message</span>
        <textarea rows={3} value={text} maxLength={600} onChange={e => setText(e.target.value)} placeholder="A slower chart for warming up is live now." />
      </label>
      <div className="anotify__bar">
        <label className="check"><input type="checkbox" checked={channels.includes('email')} onChange={() => toggle('email')} /> Email</label>
        <label className="check"><input type="checkbox" checked={channels.includes('sms')} onChange={() => toggle('sms')} /> Text</label>
        {channels.includes('sms') && (
          <span className={`small ${text.length > 120 ? 'error' : 'muted'}`}>Text: {sms.text.length}/160 · {text.length}/120 message</span>
        )}
      </div>
      <button className="cta" disabled={busy}><Send size={15} /> Send announcement</button>
      {msg && <p className={`small ${msg.bad ? 'error' : 'muted'}`} role="status">{msg.text}</p>}
    </form>
  )
}

function Outbox({ refresh }: { refresh: number }) {
  const { data, error } = useAsync(() => api.listOutbox(30), [refresh])
  return (
    <section className="glass panel" aria-labelledby="out-title">
      <h3 id="out-title">Outbox</h3>
      {error && <p className="error">{error}</p>}
      {data?.length === 0 && <p className="muted small">Nothing sent yet.</p>}
      <ul className="rows anotify__out">
        {data?.map((m: OutboxItem) => (
          <li key={m.id} className="row row--top">
            <span className="row__main">
              <b>{m.channel === 'email' ? <Mail size={13} /> : <MessageSquareText size={13} />} {m.subject ?? TEMPLATES.find(t => t.id === m.template)?.label ?? m.template}</b>
              <span className="muted small">{m.to}{m.reason ? ` · ${m.reason}` : ''}</span>
              <span className="anotify__text small">{m.channel === 'sms' ? m.text : m.text.split('\n\n').slice(0, 2).join(' ')}</span>
            </span>
            <span className="anotify__meta">
              <span className={`pill pill--${m.status}`}>{m.status}</span>
              <span className="muted small">{timeAgo(m.at)}</span>
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}

