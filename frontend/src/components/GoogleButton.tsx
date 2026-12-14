import { useEffect, useRef, useState } from 'react'
import { usingMock } from '../api'

/** The OAuth web client ID; Google sign-in is hidden when it isn't set (and in the demo, which has no server). */
export const googleClientId = usingMock ? undefined : (import.meta.env.VITE_GOOGLE_CLIENT_ID as string | undefined) || undefined

interface GoogleId {
  initialize(o: { client_id: string; callback: (r: { credential: string }) => void; ux_mode?: string; itp_support?: boolean }): void
  renderButton(el: HTMLElement, o: Record<string, unknown>): void
}
declare global { interface Window { google?: { accounts: { id: GoogleId } } } }

let script: Promise<void> | null = null
function loadGoogle() {
  script ??= new Promise((resolve, reject) => {
    const s = document.createElement('script')
    s.src = 'https://accounts.google.com/gsi/client'
    s.async = true
    s.onload = () => resolve()
    s.onerror = () => { script = null; reject(new Error('Google sign-in could not load')) }
    document.head.appendChild(s)
  })
  return script
}

/**
 * Google's own "Continue with Google" button (Google Identity Services). On success it hands
 * the ID token to `onCredential`; the server checks it and signs the player in.
 */
export function GoogleButton({ text, onCredential }: { text: 'continue_with' | 'signup_with'; onCredential: (credential: string) => void }) {
  const box = useRef<HTMLDivElement>(null)
  const latest = useRef(onCredential)
  latest.current = onCredential
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (!googleClientId) return
    let live = true
    loadGoogle().then(() => {
      const id = window.google?.accounts.id
      if (!live || !id || !box.current) return
      id.initialize({ client_id: googleClientId, callback: r => latest.current(r.credential), itp_support: true })
      id.renderButton(box.current, {
        type: 'standard', theme: 'filled_black', size: 'large', shape: 'pill', text, logo_alignment: 'center',
        width: Math.min(400, Math.max(200, box.current.clientWidth)),
      })
    }, () => live && setFailed(true))
    return () => { live = false }
  }, [text])

  if (!googleClientId) return null
  if (failed) return <p className="muted small">Google sign-in couldn't load. Check your connection, or use your email.</p>
  return (
    <>
      <div className="google-btn" ref={box} />
      <div className="auth__or" aria-hidden="true"><span>or with email</span></div>
    </>
  )
}
