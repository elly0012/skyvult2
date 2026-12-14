import { ArrowDown, Flag, RotateCcw, Send, Trash2 } from 'lucide-react'
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { api, type ChatMessage, type CommunityMessage } from '../api'
import { timeAgo } from '../hooks'
import { sound } from '../sound/manager'
import { Art, Avatar } from './Art'

const MAX = 500

/** Append without duplicates (a message can arrive both from the send result and the live socket). */
export function mergeMessage<T extends { id: string; at: number }>(list: T[], m: T) {
  return list.some(p => p.id === m.id) ? list : [...list, m].sort((a, b) => a.at - b.at)
}

/** What a bubble needs, whatever chat it comes from. */
export interface BubbleMsg {
  id: string
  text: string
  at: number
  mine: boolean
  /** Shown above the first bubble of a run from the same sender (group chats). */
  who?: { id: string; name: string; avatar?: string; team?: boolean }
}

export interface BubbleAction { label: string; icon: 'report' | 'remove'; run: (m: BubbleMsg) => Promise<void> | void; when?: (m: BubbleMsg) => boolean }

interface Props {
  messages: BubbleMsg[]
  onSend: (text: string) => Promise<void>
  placeholder?: string
  loading?: boolean
  maxLength?: number
  /** Group chats show names and avatars. */
  group?: boolean
  actions?: BubbleAction[]
}

const NONE: BubbleAction[] = []
const time = (at: number) => new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false })

export function Conversation({ messages, onSend, placeholder, loading, maxLength = MAX, group, actions }: Props) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [menu, setMenu] = useState<string | null>(null)
  const setMenuFor = useCallback((id: string | null) => setMenu(id), [])
  const list = useRef<HTMLDivElement>(null)
  const input = useRef<HTMLTextAreaElement>(null)

  // Follow new messages only while the reader is at the bottom; otherwise offer a pill.
  // Scrolls the list itself, never the page. Scroll state lives in refs/classes: no re-render per scroll.
  const atBottom = useRef(true)
  const lastId = useRef<string | undefined>(undefined)
  const [unseen, setUnseen] = useState(0)
  const toBottom = useCallback((smooth = false) => {
    const el = list.current
    if (!el) return
    el.scrollTo({ top: el.scrollHeight, behavior: smooth && !matchMedia('(prefers-reduced-motion: reduce)').matches ? 'smooth' : 'auto' })
    atBottom.current = true
    setUnseen(0)
  }, [])

  useLayoutEffect(() => {
    const last = messages[messages.length - 1]
    const isNew = !!last && last.id !== lastId.current
    const hadOne = lastId.current !== undefined
    lastId.current = last?.id
    if (!isNew && !loading) return
    if (atBottom.current || last?.mine || loading) toBottom()
    else setUnseen(n => n + 1)
    // A subtle pop for messages from others that arrive while the chat is open.
    if (isNew && hadOne && !last.mine && !loading) sound.play('message')
  }, [messages, loading]) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    sound.preload(['message']) // ready before the first message arrives
    const el = list.current!
    let idle = 0
    const onScroll = () => {
      atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40
      if (atBottom.current) setUnseen(0)
      el.classList.add('is-scrolling')
      el.classList.toggle('has-above', el.scrollTop > 4)
      el.classList.toggle('has-below', !atBottom.current)
      clearTimeout(idle)
      idle = window.setTimeout(() => el.classList.remove('is-scrolling'), 1000)
    }
    el.addEventListener('scroll', onScroll, { passive: true })
    return () => { el.removeEventListener('scroll', onScroll); clearTimeout(idle) }
  }, [])

  // Grow the box with its content, up to a few lines (no scrollbar on the input).
  useLayoutEffect(() => {
    const el = input.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${Math.min(el.scrollHeight, 112)}px`
  }, [text])

  async function submit(e?: React.FormEvent) {
    e?.preventDefault()
    const clean = text.trim()
    if (!clean || busy) return
    setBusy(true)
    setError(null)
    try {
      await onSend(clean)
      setText(t => (t.trim() === clean ? '' : t)) // keep anything typed while it was sending
      input.current?.focus()
    } catch (err) {
      setError((err as Error).message) // keep the text so nothing typed is lost
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className={`convo ${group ? 'convo--group' : ''}`}>
      <div className="convo__wrap">
        <div className="convo__list" ref={list} role="log" aria-live="polite" aria-label="Messages" tabIndex={0}>
          {loading && <p className="muted small convo__hint">Loading messages…</p>}
          {!loading && messages.length === 0 && <p className="muted small convo__hint">No messages yet. Say hi!</p>}
          {messages.map((m, i) => {
            const prev = messages[i - 1]
            const first = !prev || prev.mine !== m.mine || prev.who?.id !== m.who?.id || m.at - prev.at > 5 * 60_000
            return (
              <Bubble key={m.id} m={m} first={first} group={!!group} actions={actions ?? NONE}
                menuOpen={menu === m.id} onMenu={setMenuFor} />
            )
          })}
        </div>
        {unseen > 0 && (
          <button className="convo__new" onClick={() => toBottom(true)}>
            <ArrowDown size={14} /> {unseen} new message{unseen > 1 ? 's' : ''}
          </button>
        )}
      </div>
      {error && <p className="error convo__error" role="alert">{error}</p>}
      <form className="composer" onSubmit={submit}>
        <textarea
          ref={input}
          rows={1}
          value={text}
          onChange={e => setText(e.target.value.slice(0, maxLength))}
          onKeyDown={e => {
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); void submit() }
          }}
          placeholder={placeholder ?? 'Message'}
          aria-label="Message"
          maxLength={maxLength}
        />
        <button className="icon-btn icon-btn--accent composer__send" disabled={busy || !text.trim()} aria-label="Send" data-sound="none">
          <Send size={16} />
        </button>
      </form>
      {text.length > maxLength - 60 && <span className="muted small convo__count">{maxLength - text.length} left</span>}
    </div>
  )
}

const Bubble = memo(function Bubble({ m, first, group, actions, menuOpen, onMenu }: {
  m: BubbleMsg; first: boolean; group: boolean; actions: BubbleAction[]; menuOpen: boolean; onMenu: (id: string | null) => void
}) {
  const [done, setDone] = useState<string | null>(null)
  const [up, setUp] = useState(false)
  const body = useRef<HTMLDivElement>(null)
  // Open the menu upward when the message sits in the lower half of the list (never clipped).
  const toggle = () => {
    if (!menuOpen) {
      const list = body.current?.closest('.convo__list')
      if (list && body.current) {
        const l = list.getBoundingClientRect(), b = body.current.getBoundingClientRect()
        setUp(b.bottom > l.top + l.height / 2)
      }
    }
    onMenu(menuOpen ? null : m.id)
  }
  actions = actions.filter(a => !a.when || a.when(m))
  const showWho = first && !m.mine && m.who
  return (
    <div className={`bubble ${m.mine ? 'bubble--mine' : ''} ${first ? 'bubble--first' : ''} ${m.who?.team ? 'bubble--team' : ''} ${menuOpen ? 'has-menu' : ''}`}>
      {group && !m.mine && (
        <span className="bubble__avatar" aria-hidden="true">
          {first && (m.who?.team ? <Art name="brand-emblem" size={24} /> : <Avatar id={m.who?.id ?? ''} asset={m.who?.avatar} size={24} />)}
        </span>
      )}
      <div className="bubble__body" ref={body}
        onContextMenu={actions.length ? e => { e.preventDefault(); toggle() } : undefined}>
        {showWho && (
          <span className="bubble__who">
            {!group && m.who!.team && <Art name="brand-emblem" size={14} />}
            {m.who!.name}
          </span>
        )}
        <span className="bubble__text">{m.text}<span className="bubble__spacer" aria-hidden="true" /></span>
        <time className="bubble__time" dateTime={new Date(m.at).toISOString()} title={timeAgo(m.at)}>{time(m.at)}</time>
        {actions.length > 0 && (
          <button className="bubble__more" aria-label="Message options" aria-expanded={menuOpen} data-sound="none" onClick={toggle}>⋯</button>
        )}
        {menuOpen && (
          <div className={`bubble__menu ${up ? 'bubble__menu--up' : ''}`} role="menu">
            {done ? <span className="small muted">{done}</span> : actions.map(a => (
              <button key={a.label} role="menuitem" onClick={async () => {
                try { await a.run(m); setDone(a.icon === 'report' ? 'Reported. Thanks!' : 'Removed') } catch (e) { setDone((e as Error).message) }
                setTimeout(() => { onMenu(null); setDone(null) }, 1200)
              }}>
                {a.icon === 'report' ? <Flag size={13} /> : <Trash2 size={13} />} {a.label}
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  )
})

/** Team thread messages as bubbles: "mine" is the side the viewer writes on. */
export const fromThread = (m: ChatMessage, as: 'player' | 'team'): BubbleMsg => ({
  id: m.id, text: m.text, at: m.at, mine: m.author === as,
  who: m.author === 'team' ? { id: 'team', name: 'Skyvult team', team: true } : undefined,
})

/** The player's private thread with the team, live. */
export function PlayerChat() {
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(() => {
    let live = true
    setLoading(true)
    setError(null)
    api.getMyThread().then(
      m => { if (live) { setMessages(prev => m.reduce(mergeMessage, prev)); setLoading(false) } },
      e => { if (live) { setError((e as Error).message); setLoading(false) } },
    )
    return () => { live = false }
  }, [])

  useEffect(() => {
    // Subscribe first so nothing sent while the history loads is missed.
    const off = api.subscribeChat(m => setMessages(prev => mergeMessage(prev, m)))
    const cancel = load()
    return () => { off(); cancel() }
  }, [load])

  const bubbles = useMemo(() => messages.map(m => fromThread(m, 'player')), [messages])
  if (error) return <LoadError error={error} retry={load} />

  return (
    <Conversation
      messages={bubbles}
      loading={loading}
      onSend={async text => { const m = await api.sendMessage(text); setMessages(prev => mergeMessage(prev, m)) }}
      placeholder="Tell the team what you think…"
    />
  )
}

/** The public community chat, live. Admins can remove messages; everyone can report. */
export function CommunityChat({ isAdmin }: { isAdmin: boolean }) {
  const [messages, setMessages] = useState<CommunityMessage[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(() => {
    let live = true
    setLoading(true)
    setError(null)
    api.getCommunity().then(
      m => { if (live) { setMessages(prev => m.reduce(mergeMessage, prev)); setLoading(false) } },
      e => { if (live) { setError((e as Error).message); setLoading(false) } },
    )
    return () => { live = false }
  }, [])

  useEffect(() => {
    const off = api.subscribeCommunity(e => {
      if (e.type === 'removed') setMessages(prev => prev.filter(m => m.id !== e.id))
      else setMessages(prev => mergeMessage(prev, e.message).slice(-200))
    })
    const cancel = load()
    return () => { off(); cancel() }
  }, [load])

  const bubbles = useMemo(() => messages.map(m => ({ id: m.id, text: m.text, at: m.at, mine: m.mine, who: { ...m.from } })), [messages])
  const actions = useMemo<BubbleAction[]>(() => [
    { label: 'Report', icon: 'report', run: m => api.reportCommunity(m.id), when: m => !m.mine && !m.who?.team },
    ...(isAdmin ? [{ label: 'Remove for everyone', icon: 'remove' as const, run: (m: BubbleMsg) => api.removeCommunity(m.id) }] : []),
  ], [isAdmin])
  if (error) return <LoadError error={error} retry={load} />

  return (
    <Conversation
      group
      messages={bubbles}
      loading={loading}
      maxLength={280}
      actions={actions}
      onSend={async text => { const m = await api.postCommunity(text); setMessages(prev => mergeMessage(prev, m)) }}
      placeholder={isAdmin ? 'Post as the Skyvult team…' : 'Message the community'}
    />
  )
}

function LoadError({ error, retry }: { error: string; retry: () => void }) {
  return (
    <div className="convo convo--error">
      <p className="error">Couldn't load messages: {error}</p>
      <button className="link" onClick={retry}><RotateCcw size={14} /> Try again</button>
    </div>
  )
}
