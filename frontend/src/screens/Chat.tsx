import { ChevronLeft, RotateCcw, ShieldCheck, Users } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { api, type ChatMessage, type User } from '../api'
import { Avatar } from '../components/Art'
import { CommunityChat, Conversation, fromThread, mergeMessage, PlayerChat } from '../components/ChatPanel'
import { Empty } from '../components/Mascot'
import { timeAgo, useAsync } from '../hooks'

export function Chat({ me, tab }: { me: User | null; tab?: string }) {
  const isAdmin = me?.role === 'admin'
  const current = tab === 'team' ? 'team' : 'community'
  return (
    <div className="screen screen--fill">
      <div className="chat-head">
        <h2 className="screen__title">Chat</h2>
        <nav className="segmented chat-tabs" aria-label="Chats">
          <a href="#/chat" className={current === 'community' ? 'is-on' : ''} aria-current={current === 'community' ? 'page' : undefined}>
            <Users size={14} /> Community
          </a>
          <a href="#/chat/team" className={current === 'team' ? 'is-on' : ''} aria-current={current === 'team' ? 'page' : undefined}>
            <ShieldCheck size={14} /> {isAdmin ? 'Inbox' : 'Team'}
          </a>
        </nav>
      </div>
      {current === 'community' ? (
        <>
          <p className="muted small chat-note">Everyone signed in can read this. Be kind, no links, never share passwords or personal info.</p>
          <div className="glass chat-box"><CommunityChat isAdmin={isAdmin} /></div>
        </>
      ) : isAdmin ? (
        <>
          <p className="muted small chat-note">Your replies are shown to players as “Skyvult team”, never with your name.</p>
          <AdminInbox />
        </>
      ) : (
        <>
          <p className="muted small chat-note">Private: only the Skyvult team sees these. Replies come from “the team”.</p>
          <div className="glass chat-box"><PlayerChat /></div>
        </>
      )}
    </div>
  )
}

/** Every player thread, those awaiting a reply first. Used here and in the Admin area. */
export function AdminInbox() {
  const { data: threads, error, reload } = useAsync(() => api.listThreads(), [])
  const [openId, setOpenId] = useState<string | null>(null)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [loading, setLoading] = useState(false)
  const [threadError, setThreadError] = useState<string | null>(null)

  // Live: refresh the list on any message, and append to the open thread.
  useEffect(() => api.subscribeChat(m => {
    reload()
    if (m.threadId === openId) setMessages(prev => mergeMessage(prev, m))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }), [openId])

  // Load the open thread; ignore a late answer if the admin has already switched threads.
  useEffect(() => {
    if (!openId) return
    let live = true
    setMessages([])
    setLoading(true)
    setThreadError(null)
    api.getThread(openId).then(
      m => { if (live) { setMessages(m); setLoading(false) } },
      e => { if (live) { setThreadError((e as Error).message); setLoading(false) } },
    )
    return () => { live = false }
  }, [openId])

  const open = threads?.find(t => t.id === openId)
  const bubbles = useMemo(() => messages.map(m => fromThread(m, 'team')), [messages])

  return (
    <>
      {error && <p className="error">{error} <button className="link" onClick={reload}><RotateCcw size={14} /> Retry</button></p>}
      <div className={`inbox ${openId ? 'inbox--open' : ''}`}>
        <ul className="glass inbox__list">
          {threads?.length === 0 && <li><Empty text="No messages yet" /></li>}
          {threads?.map(t => (
            <li key={t.id}>
              <button className={`thread ${t.id === openId ? 'thread--on' : ''}`} onClick={() => setOpenId(t.id)}
                aria-current={t.id === openId}>
                <Avatar id={t.id === 'me' ? 'me' : t.playerName.toLowerCase()} size={34} />
                <span className="thread__body">
                  <b>{t.playerName}</b>
                  <span className="muted small thread__text">{t.lastText}</span>
                </span>
                <span className="thread__meta small muted">
                  {timeAgo(t.updatedAt)}
                  {t.awaitingReply && <span className="dot" aria-label="Awaiting reply" />}
                </span>
              </button>
            </li>
          ))}
        </ul>
        <div className="glass chat-box inbox__thread">
          {open ? (
            <>
              <header className="inbox__head">
                <button className="icon-btn inbox__back" onClick={() => setOpenId(null)} aria-label="Back to all threads"><ChevronLeft size={18} /></button>
                <Avatar id={open.id === 'me' ? 'me' : open.playerName.toLowerCase()} size={28} />
                <b>{open.playerName}</b>
              </header>
              {threadError
                ? <p className="error">{threadError}</p>
                : <Conversation
                    messages={bubbles}
                    loading={loading}
                    onSend={async text => { const m = await api.reply(open.id, text); setMessages(prev => mergeMessage(prev, m)); reload() }}
                    placeholder="Reply as the Skyvult team…"
                  />}
            </>
          ) : <Empty text="Pick a conversation" />}
        </div>
      </div>
    </>
  )
}
