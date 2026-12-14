import { ArrowRight, Eye, EyeOff, Gift, Mail, Sparkles } from 'lucide-react'
import { useEffect, useState } from 'react'
import { TryChart } from '../components/TryChart'
import { api, usingMock, type User } from '../api'
import { SkyvultLogo } from '../components/Mascot'
import { navigate } from '../hooks'

type Mode = 'signin' | 'signup' | 'reset'

/** Sign in, create an account (with an optional invite code), or reset a password. */
export function Auth({ initial = 'signin', referral, onSignedIn }: {
  initial?: Mode; referral?: string; onSignedIn: (u: User) => void
}) {
  const [mode, setMode] = useState<Mode>(referral ? 'signup' : initial)
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState(referral ?? '')
  const [show, setShow] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [sent, setSent] = useState(false)

  // Skyvult navy behind the whole page (overscroll included) and in the phone's status bar.
  useEffect(() => {
    const root = document.documentElement, meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
    const before = meta?.content
    root.classList.add('is-auth')
    meta?.setAttribute('content', '#10132a')
    return () => { root.classList.remove('is-auth'); if (meta && before) meta.content = before }
  }, [])

  const switchTo = (m: Mode) => { setMode(m); setError(null); setSent(false) }

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      if (mode === 'reset') {
        await api.requestPasswordReset(email)
        setSent(true)
      } else {
        const user = mode === 'signup'
          ? await api.signUp({ name, email, password, referralCode: code || undefined })
          : await api.signIn({ email, password })
        setPassword('') // never keep it around
        onSignedIn(user)
      }
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  async function demo() {
    setBusy(true)
    try {
      const id = Math.random().toString(36).slice(2, 6)
      onSignedIn(await api.signUp({ name: `Guest ${id}`, email: `guest-${id}@example.com`, password: randomSecret() }))
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }

  return (
    <div className="auth">
      <section className="auth__intro auth__hero">
        <SkyvultLogo height={44} />
        <h1>Read the line.<br />Call the <span className="auth__lime">next move.</span></h1>
        <p className="auth__lede">Six points on a fictional chart. One question: up or down? Make the call, climb today's ranks, earn badges.</p>
      </section>

      <section className="auth__card">
        {mode !== 'reset' && (
          <div className="segmented" role="tablist" style={{ ['--n' as string]: 2 }}>
            <span className="segmented__pill" style={{ ['--i' as string]: mode === 'signin' ? 0 : 1 }} aria-hidden="true" />
            <button role="tab" aria-selected={mode === 'signin'} className={mode === 'signin' ? 'on' : ''} onClick={() => switchTo('signin')}>Sign in</button>
            <button role="tab" aria-selected={mode === 'signup'} className={mode === 'signup' ? 'on' : ''} onClick={() => switchTo('signup')}>Create account</button>
          </div>
        )}

        {mode === 'reset' ? <h2>Reset your password</h2> : <h2 className="auth__card-title">{mode === 'signin' ? 'Welcome back' : 'Join Skyvult'}</h2>}

        {sent ? (
          <div className="auth__sent">
            <Mail size={28} />
            <p>If an account uses <b>{email.trim()}</b>, a reset link is on its way. It expires in 30 minutes.</p>
            <button className="link" onClick={() => switchTo('signin')}>Back to sign in</button>
          </div>
        ) : (
          <form className="form" onSubmit={submit} noValidate>
            {mode === 'signup' && (
              <label className="field">
                <span>Display name</span>
                <input value={name} onChange={e => setName(e.target.value)} autoComplete="nickname" maxLength={24} required />
                <small className="muted">Shown on leaderboards. Don't use your real full name.</small>
              </label>
            )}
            <label className="field">
              <span>Email</span>
              <input type="email" value={email} onChange={e => setEmail(e.target.value)} autoComplete="email" inputMode="email" required />
            </label>
            {mode !== 'reset' && (
              <label className="field">
                <span>Password</span>
                <span className="field__row">
                  <input type={show ? 'text' : 'password'} value={password} onChange={e => setPassword(e.target.value)}
                    autoComplete={mode === 'signup' ? 'new-password' : 'current-password'} minLength={8} required />
                  <button type="button" className="icon-btn" onClick={() => setShow(s => !s)} aria-label={show ? 'Hide password' : 'Show password'}>
                    {show ? <EyeOff size={16} /> : <Eye size={16} />}
                  </button>
                </span>
                {mode === 'signup' && <small className="muted">At least 8 characters.</small>}
              </label>
            )}
            {mode === 'signup' && (
              <label className="field">
                <span><Gift size={13} /> Invite code <span className="muted">(optional)</span></span>
                <input value={code} onChange={e => setCode(e.target.value.toUpperCase())} placeholder="ABCD-1234" maxLength={9} autoCapitalize="characters" />
                {code && <small className="accent-text">+10 bonus points when you join with a code</small>}
              </label>
            )}

            {error && <p className="error" role="alert">{error}</p>}

            <button className="cta cta--block" disabled={busy}>
              {busy ? 'One moment…' : mode === 'signin' ? 'Sign in' : mode === 'signup' ? 'Create account' : 'Send reset link'}
              {!busy && <ArrowRight size={16} />}
            </button>

            {mode === 'signin' && <button type="button" className="link" onClick={() => switchTo('reset')}>Forgot password?</button>}
            {mode === 'reset' && <button type="button" className="link" onClick={() => switchTo('signin')}>Back to sign in</button>}
            {mode === 'signup' && <p className="muted small">By creating an account you confirm you're 18 or older. Points have no cash value.</p>}
          </form>
        )}

        {usingMock && mode !== 'reset' && (
          <button className="btn-ghost" onClick={demo} disabled={busy}><Sparkles size={15} /> Try the demo without an account</button>
        )}
      </section>

      <section className="auth__try" aria-label="Try a practice round">
        <TryChart />
        <ul className="auth__stats">
          <li><b className="num">100</b><span>points to start</span></li>
          <li><b>Daily</b><span>free top-ups</span></li>
          <li><b>Free</b><span>tournaments</span></li>
        </ul>
      </section>

      <footer className="auth__foot">
        <span>Fictional charts · Virtual points only · No cash value, nothing to buy</span>
        <button className="link" onClick={() => navigate('investors')}>For investors →</button>
      </footer>
    </div>
  )
}

/** crypto.randomUUID only exists on https pages; getRandomValues works everywhere. */
function randomSecret() {
  const b = crypto.getRandomValues(new Uint8Array(18))
  return Array.from(b, x => x.toString(16).padStart(2, '0')).join('')
}
