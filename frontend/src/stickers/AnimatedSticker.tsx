import { memo, useEffect, useMemo, useRef, useState } from 'react'
import { STICKERS, stickerSrc, type StickerId } from './catalog'
import { stickers, useStickerEnv } from './manager'
import { sound as audio } from '../sound/manager'

interface Props {
  id: StickerId
  size?: number
  /**
   * once:   play one cycle, then rest on the poster (results, toasts, reactions).
   * loop:   keep playing while on screen and the page is visible (previews).
   * static: poster only.
   */
  mode?: 'once' | 'loop' | 'static'
  /** Change to replay a `once` sticker. */
  playKey?: string | number
  onDone?: () => void
  /** Play the sticker's own sound once with each `once` play (never for loops or posters). */
  sound?: boolean
  alt?: string
  className?: string
}

/**
 * One sticker. The <img> always starts on the PNG poster (lazy-loaded), and the animated file is
 * swapped in by the StickerManager only when it may play. Reduced motion, a hidden page or a decode
 * error all leave the poster in place. React renders once per play, never per frame.
 */
export const AnimatedSticker = memo(function AnimatedSticker({
  id, size = 64, mode = 'once', playKey, onDone, sound = false, alt = '', className,
}: Props) {
  const def = STICKERS[id]
  const { reduced, hidden, slow, lite } = useStickerEnv()
  // Full-size animations are 200–450 KB: on Data Saver, 2G/3G or a modest phone, play the 160 px tier scaled up.
  const src = useMemo(() => stickerSrc(id, size, slow || lite), [id, size, slow, lite])
  const img = useRef<HTMLImageElement>(null)
  const done = useRef(onDone)
  done.current = onDone
  const still = false
  const [finished, setFinished] = useState(false)
  const [inView, setInView] = useState(mode !== 'loop')

  // A new playKey means "play again".
  useEffect(() => setFinished(false), [playKey])

  // A one-shot interrupted by hiding the page does not replay when it comes back.
  useEffect(() => { if (hidden && mode === 'once') setFinished(true) }, [hidden, mode])

  // Loops only run while visible on screen.
  useEffect(() => {
    if (mode !== 'loop') return
    const io = new IntersectionObserver(([e]) => setInView(e.isIntersecting))
    io.observe(img.current!)
    return () => io.disconnect()
  }, [mode])

  useEffect(() => {
    const el = img.current!
    if (mode === 'static' || still || reduced || hidden || !inView || finished) {
      if (mode === 'once' && !finished && (reduced || still)) {
        if (sound && !hidden) audio.playStickerSound(id)
        // No motion: still tell the caller when the moment would have ended.
        const t = setTimeout(() => done.current?.(), def.durationMs)
        return () => clearTimeout(t)
      }
      return
    }
    let live = true
    let url: string | null = null
    let timer = 0
    stickers.acquire(src.animated).then(u => {
      if (!live) { stickers.release(u); return }
      url = u
      el.src = u
      if (mode === 'once') {
        if (sound) audio.playStickerSound(id) // starts with frame 0
        timer = window.setTimeout(() => { setFinished(true); done.current?.() }, def.durationMs)
      }
    }, () => { if (mode === 'once') done.current?.() })
    return () => {
      live = false
      clearTimeout(timer)
      el.src = src.poster
      if (url) stickers.release(url)
    }
  }, [def, src, still, mode, reduced, hidden, inView, finished, playKey]) // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <img
      ref={img}
      src={src.poster}
      width={size}
      height={size}
      alt={alt}
      className={`sticker ${className ?? ''}`}
      loading="lazy"
      decoding="async"
      draggable={false}
      onError={e => { if (e.currentTarget.src !== new URL(src.poster, location.href).href) e.currentTarget.src = src.poster }}
    />
  )
})
