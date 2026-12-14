import { ArrowLeft, Check, Send, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { api } from '../api'
import { Art, artSrcSet } from '../components/Art'
import { SkyvultLogo } from '../components/Mascot'
import { investors as c } from '../config/investors'
import { navigate } from '../hooks'

/** Public pitch page: what Skyvult is, traction, roadmap, team and a contact form. */
export function Investors({ signedIn }: { signedIn: boolean }) {
  return (
    <div className="investors">
      <header className="investors__bar">
        <SkyvultLogo height={30} />
        <button className="link" onClick={() => navigate(signedIn ? 'play' : '')}><ArrowLeft size={15} /> {signedIn ? 'Back to the game' : 'Play Skyvult'}</button>
      </header>

      {c.placeholder && (
        <p className="glass sample-banner" role="note">
          <TriangleAlert size={16} /> Sample page: the figures and names here are placeholders, not real results.
        </p>
      )}

      <section className="investors__hero">
        <div>
          <span className="eyebrow">For investors</span>
          <h1>{c.headline}</h1>
          <p className="muted">{c.pitch}</p>
          <a className="cta" href="#contact" onClick={e => { e.preventDefault(); document.getElementById('contact')?.scrollIntoView({ behavior: 'smooth' }) }}>
            Get in touch
          </a>
        </div>
        <img src="/sorofam/art/room-champion.webp" srcSet={artSrcSet('/sorofam/art/room-champion.webp')} sizes="300px" width={300} height={300} alt="" className="investors__art" />
      </section>

      <section>
        <h2>Traction</h2>
        <div className="grid grid--4">
          {c.traction.map(t => (
            <div key={t.label} className="glass stat">
              <div className="stat__value">{t.value}</div>
              <div className="muted small">{t.label}</div>
              {c.placeholder && <span className="tag">placeholder</span>}
            </div>
          ))}
        </div>
      </section>

      <section>
        <h2>Why Skyvult</h2>
        <div className="grid grid--3">
          {c.why.map((w, i) => (
            <div key={w.title} className="glass card">
              <Art name={(['play-lightning', 'rooms-group', 'ui-lock'] as const)[i]} size={36} />
              <h3>{w.title}</h3>
              <p className="muted">{w.text}</p>
            </div>
          ))}
        </div>
      </section>

      <section>
        <h2>Roadmap</h2>
        <ol className="roadmap">
          {c.roadmap.map(r => (
            <li key={r.when} className="glass">
              <span className="pill">{r.when}</span>
              <b>{r.title}</b>
              <span className="muted">{r.text}</span>
            </li>
          ))}
        </ol>
      </section>

      <section>
        <h2>Team</h2>
        <div className="grid grid--3">
          {c.team.map((m, i) => (
            <div key={i} className="glass card card--row">
              <Art name={m.avatar} size={48} />
              <span><b>{m.name}</b><span className="muted small">{m.role}</span></span>
            </div>
          ))}
        </div>
      </section>

      <section id="contact">
        <h2>Talk to the founders</h2>
        <Contact />
      </section>

      <p className="muted small note">Skyvult is a free game with fictional charts. It does not offer investment, trading or betting products.</p>
    </div>
  )
}

function Contact() {
  const [form, setForm] = useState({ name: '', email: '', firm: '', message: '' })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [done, setDone] = useState(false)
  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => setForm(f => ({ ...f, [k]: e.target.value }))

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      await api.submitInvestorInterest({ ...form, firm: form.firm || undefined })
      setDone(true)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  if (done) {
    return (
      <div className="glass contact contact--done">
        <Art name="play-correct" size={48} className="pop-in" />
        <b>Thanks, {form.name.split(' ')[0]}!</b>
        <span className="muted">We'll reply to {form.email} within a few days.</span>
      </div>
    )
  }

  return (
    <form className="glass contact form" onSubmit={submit} noValidate>
      <div className="form__row">
        <label className="field"><span>Name</span><input value={form.name} onChange={set('name')} autoComplete="name" required /></label>
        <label className="field"><span>Email</span><input type="email" value={form.email} onChange={set('email')} autoComplete="email" required /></label>
      </div>
      <label className="field"><span>Firm <span className="muted">(optional)</span></span><input value={form.firm} onChange={set('firm')} autoComplete="organization" /></label>
      <label className="field"><span>Message</span><textarea rows={4} value={form.message} onChange={set('message')} maxLength={2000} required /></label>
      {error && <p className="error" role="alert">{error}</p>}
      <button className="cta" disabled={busy}>{busy ? 'Sending…' : <><Send size={15} /> Send</>}</button>
      <small className="muted"><Check size={12} /> We only use your details to reply to you.</small>
    </form>
  )
}
