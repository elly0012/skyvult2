import { useEffect, useRef, useState } from 'react'
import { api, type RoundState, type User } from './api'

/**
 * The signed-in player. `undefined` while the session is checked, `null` when signed out.
 * Sign-in / sign-out call `setSession` so the whole app switches at once.
 */
export function useSession() {
  const [me, setMe] = useState<User | null | undefined>(undefined)
  useEffect(() => {
    let live = true
    api.getSession().then(u => live && setMe(u), () => live && setMe(null))
    return () => { live = false }
  }, [])
  useEffect(() => (me ? api.subscribeMe(u => setMe(u)) : undefined), [me?.id]) // eslint-disable-line react-hooks/exhaustive-deps
  return [me, setMe] as const
}

/** Tiny hash router: "#/wallet" → ["wallet"], "#/join?ref=AB-1234" → path ["join"], query { ref }. */
export function useHashRoute() {
  const read = () => {
    const [path, q = ''] = location.hash.replace(/^#\/?/, '').split('?')
    return { parts: path.split('/').filter(Boolean), query: Object.fromEntries(new URLSearchParams(q)) }
  }
  const [route, setRoute] = useState(read)
  useEffect(() => {
    const on = () => { setRoute(read()); window.scrollTo({ top: 0 }) }
    addEventListener('hashchange', on)
    return () => removeEventListener('hashchange', on)
  }, [])
  return route
}
export const navigate = (path: string) => { location.hash = `#/${path.replace(/^\//, '')}` }

/** Live round plus the offset between the server clock and ours (ms). */
export function useRound(roomId: string) {
  const [state, setState] = useState<RoundState | null>(null)
  const skew = useRef(0)
  useEffect(() => {
    setState(null)
    return api.subscribeRoom(roomId, s => {
      skew.current = s.serverNow - Date.now()
      setState(s)
    })
  }, [roomId])
  return { round: state, skew: skew.current }
}

/** Whole seconds left until `until` (server time), re-rendering ~4×/s. */
export function useCountdown(until: number | undefined, skew = 0) {
  const [now, setNow] = useState(Date.now())
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 250)
    return () => clearInterval(id)
  }, [])
  return until ? Math.max(0, Math.ceil((until - (now + skew)) / 1000)) : 0
}

export function useAsync<T>(load: () => Promise<T>, deps: unknown[]) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [version, setVersion] = useState(0)
  useEffect(() => {
    let live = true
    setError(null)
    load().then(d => live && setData(d), (e: Error) => live && setError(String(e.message ?? e)))
    return () => { live = false }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, version])
  return { data, error, reload: () => setVersion(v => v + 1) }
}

export function useMediaQuery(query: string) {
  const [match, setMatch] = useState(() => matchMedia(query).matches)
  useEffect(() => {
    const mq = matchMedia(query)
    const on = () => setMatch(mq.matches)
    mq.addEventListener('change', on)
    return () => mq.removeEventListener('change', on)
  }, [query])
  return match
}

/** Ticks once a second while mounted (for countdowns that aren't round-synced). */
export function useNow(ms = 1000) {
  const [now, setNow] = useState(Date.now())
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), ms)
    return () => clearInterval(id)
  }, [ms])
  return now
}

export const duration = (ms: number) => {
  const s = Math.max(0, Math.ceil(ms / 1000))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  return h ? `${h}h ${String(m).padStart(2, '0')}m` : `${m}m ${String(s % 60).padStart(2, '0')}s`
}

export const fmt = (n: number) => n.toFixed(2)
export const signed = (n: number) => (n > 0 ? '+' : n < 0 ? '−' : '±') + Math.abs(n).toFixed(2)
export const timeAgo = (at: number) => {
  const m = Math.round((Date.now() - at) / 60_000)
  return m < 1 ? 'just now' : m < 60 ? `${m}m ago` : m < 1440 ? `${Math.round(m / 60)}h ago` : new Date(at).toLocaleDateString()
}
