import { memo, useEffect, useRef, useState } from 'react'
import { badgeFor } from '../components/Art'
import { AnimatedSticker } from './AnimatedSticker'
import { BadgeSticker } from './Badges'
import { stickers } from './manager'
import { sound } from '../sound/manager'

/**
 * Celebrates a badge the moment the server confirms it (it appears in `badges`), once per badge
 * per device. Badges the player already had when the app opened are never celebrated.
 */
export const AchievementToast = memo(function AchievementToast({ badges }: { badges: string[] }) {
  const known = useRef<Set<string> | null>(null)
  const [show, setShow] = useState<string | null>(null)

  useEffect(() => {
    if (!known.current) { // first render: remember what we already had
      known.current = new Set(badges)
      badges.forEach(b => stickers.markSeen(`toast:${b}`))
      return
    }
    const fresh = badges.find(b => !known.current!.has(b))
    badges.forEach(b => known.current!.add(b))
    if (fresh && !stickers.hasSeen(`toast:${fresh}`)) {
      stickers.markSeen(`toast:${fresh}`)
      setShow(fresh)
      sound.play('achievement')
    }
  }, [badges])

  useEffect(() => {
    if (!show) return
    const t = setTimeout(() => setShow(null), 3600)
    return () => clearTimeout(t)
  }, [show])

  if (!show) return null
  return (
    <div className="achievement glass" role="status" key={show}>
      <span className="achievement__art">
        <AnimatedSticker id="first-pick" size={56} mode="once" />
      </span>
      <span className="achievement__text">
        <span className="muted small">Badge earned</span>
        <b>{show}</b>
      </span>
      <BadgeSticker art={badgeFor(show)} size={32} seenKey={`badge:${show}`} />
    </div>
  )
})

/** Celebrates reaching a new level, the moment the server's update shows it (never on app open). */
export const LevelUpToast = memo(function LevelUpToast({ level }: { level: number }) {
  const prev = useRef(level)
  const [show, setShow] = useState<number | null>(null)
  useEffect(() => {
    if (level > prev.current && !stickers.hasSeen(`level:${level}`)) {
      stickers.markSeen(`level:${level}`)
      setShow(level)
      sound.play('achievement')
    }
    prev.current = level
  }, [level])
  useEffect(() => {
    if (show == null) return
    const t = setTimeout(() => setShow(null), 3600)
    return () => clearTimeout(t)
  }, [show])
  if (show == null) return null
  return (
    <div className="achievement glass" role="status" key={`level-${show}`}>
      <span className="achievement__art"><AnimatedSticker id="spark-spin" size={56} mode="once" /></span>
      <span className="achievement__text">
        <span className="muted small">Level up</span>
        <b>Level {show}</b>
      </span>
      <span className="level-pip level-pip--big">{show}</span>
    </div>
  )
})
