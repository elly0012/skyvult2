import { Smile } from 'lucide-react'
import { memo, useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react'
import { api, type RoomReaction } from '../api'
import { Sheet } from '../components/Sheet'
import { WaitRing } from '../components/Wait'
import { AnimatedSticker } from './AnimatedSticker'
import { CATEGORIES, inCategory, isStickerId, STICKERS, stickerSrc, type StickerCategory, type StickerId } from './catalog'
import { stickers, useStickerEnv } from './manager'

const SHOW_MS = 2800

/**
 * The reaction row under the stats: a React button and a lane where everyone's stickers pop in
 * and fade out. It reserves its own fixed-height space, so reactions never cover the chart,
 * the pick buttons or the numbers. It owns its state, so the Play screen doesn't re-render.
 */
export const ReactionBar = memo(function ReactionBar({ roomId }: { roomId: string }) {
  const [open, setOpen] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [coolUntil, setCoolUntil] = useState(0)
  const lane = useRef<LaneHandle>(null)

  useEffect(() => api.subscribeReactions(roomId, r => lane.current?.add(r)), [roomId])

  // Re-enable the button when the cooldown ends.
  useEffect(() => {
    if (!coolUntil) return
    const t = setTimeout(() => setCoolUntil(0), coolUntil - Date.now())
    return () => clearTimeout(t)
  }, [coolUntil])

  const send = useCallback(async (id: StickerId) => {
    const wait = stickers.cooldownLeft()
    if (wait > 0) { setError(`Next sticker in ${Math.ceil(wait / 1000)}s`); return }
    setOpen(false)
    setError(null)
    stickers.markSent(id)
    setCoolUntil(Date.now() + stickers.cooldownLeft())
    try {
      lane.current?.add(await api.sendReaction(roomId, id))
    } catch (e) {
      setError((e as Error).message)
    }
  }, [roomId])

  const cooling = coolUntil > Date.now()

  return (
    <div className="react-row">
      <button className="react-btn" onClick={() => setOpen(true)} disabled={cooling} aria-haspopup="dialog"
        aria-label={cooling ? 'Sticker cooldown' : 'Send a sticker'}>
        {cooling
          ? <WaitRing endsAt={coolUntil} totalMs={stickers.cooldown.gapMs} size={22} />
          : <Smile size={18} />}
        <span>React</span>
      </button>
      <Lane ref={lane} />
      {error && <span className="react-row__error small" role="status">{error}</span>}
      <Sheet open={open} onClose={() => setOpen(false)} title="Send a sticker">
        <StickerPicker onPick={send} />
      </Sheet>
    </div>
  )
})

interface LaneHandle { add: (r: RoomReaction) => void }

/** Up to 3 (2 on low-end phones) reactions at once; extras are dropped, never queued. */
const Lane = memo(function Lane({ ref }: { ref: React.Ref<LaneHandle> }) {
  const [items, setItems] = useState<RoomReaction[]>([])
  const timers = useRef(new Map<string, number>())
  const { lite } = useStickerEnv()
  const max = lite ? 2 : 3

  useImperativeHandle(ref, () => ({
      add(r: RoomReaction) {
        if (document.hidden || !isStickerId(r.stickerId)) return
        setItems(prev => {
          if (prev.some(p => p.id === r.id)) return prev
          // Your own sticker always shows: it replaces the oldest if the lane is full.
          if (prev.length >= max && !r.mine) return prev
          return [...prev, r].slice(-max)
        })
        if (!timers.current.has(r.id)) {
          timers.current.set(r.id, window.setTimeout(() => {
            timers.current.delete(r.id)
            setItems(prev => prev.filter(p => p.id !== r.id))
          }, SHOW_MS))
        }
      },
  }), [max])

  useEffect(() => () => { timers.current.forEach(t => clearTimeout(t)); timers.current.clear() }, [])

  return (
    <div className="react-lane" aria-live="polite" aria-label="Reactions">
      {items.map(r => (
        <span key={r.id} className={`react-chip ${r.mine ? 'react-chip--mine' : ''}`}>
          <AnimatedSticker id={r.stickerId as StickerId} size={40} mode="once" sound alt={STICKERS[r.stickerId as StickerId].title} />
          <span className="react-chip__name">{r.mine ? 'You' : r.from.name}</span>
        </span>
      ))}
    </div>
  )
})

type Tab = 'recent' | StickerCategory

/** Mobile-friendly picker: tabs, a grid of posters, a live preview on hover/focus. */
export function StickerPicker({ onPick }: { onPick: (id: StickerId) => void }) {
  const recent = stickers.recent().filter(isStickerId)
  const [tab, setTab] = useState<Tab>(recent.length ? 'recent' : 'reactions')
  const [preview, setPreview] = useState<StickerId | null>(null)
  const ids = tab === 'recent' ? recent : inCategory(tab)

  // Warm the files for the tab being looked at.
  useEffect(() => { stickers.prefetch(ids.slice(0, 6).map(id => stickerSrc(id, 64).animated)) }, [tab]) // eslint-disable-line react-hooks/exhaustive-deps

  const tabs: { id: Tab; label: string }[] = [{ id: 'recent', label: 'Recent' }, ...CATEGORIES]
  return (
    <div className="picker">
      <nav className="chips picker__tabs" role="tablist" aria-label="Sticker groups">
        {tabs.map(t => (
          <button key={t.id} role="tab" aria-selected={tab === t.id} className={`chip ${tab === t.id ? 'on' : ''}`} onClick={() => setTab(t.id)}>
            {t.label}
          </button>
        ))}
      </nav>
      {ids.length === 0
        ? <p className="muted small picker__empty">Stickers you send show up here.</p>
        : (
          <div className="picker__grid" role="tabpanel">
            {ids.map(id => (
              <button key={id} className="picker__item" onClick={() => onPick(id)}
                onPointerEnter={e => e.pointerType === 'mouse' && setPreview(id)} onPointerLeave={() => setPreview(p => (p === id ? null : p))}
                onFocus={() => setPreview(id)} onBlur={() => setPreview(p => (p === id ? null : p))}>
                <AnimatedSticker id={id} size={64} mode={preview === id ? 'loop' : 'static'} />
                <span className="small">{STICKERS[id].title}</span>
              </button>
            ))}
          </div>
        )}
      <p className="muted small picker__note">Everyone in this room sees your sticker for a few seconds. One every 3 seconds.</p>
    </div>
  )
}
