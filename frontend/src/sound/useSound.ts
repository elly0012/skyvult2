import { useEffect, useRef, useSyncExternalStore } from 'react'
import { sound, type SoundId } from './manager'

/** Sound settings + controls; re-renders only when settings or readiness change. */
export function useSound() {
  const state = useSyncExternalStore(sound.subscribe, sound.getState)
  return {
    ...state,
    play: sound.play,
    stop: sound.stop,
    playStickerSound: sound.playStickerSound,
    setEnabled: (on: boolean) => sound.setEnabled(on),
    mute: () => sound.mute(),
    unmute: () => sound.unmute(),
    setBus: sound.setBus.bind(sound),
    setVolume: sound.setVolume.bind(sound),
    playMusic: () => sound.playMusic(),
    stopMusic: () => sound.stopMusic(),
  }
}

/**
 * Play `id` when `key` changes to a new non-null value (not on first mount unless `onMount`).
 * For syncing a sound with an animation that starts on the same render.
 */
export function useSoundOn(id: SoundId | null, key: unknown, { onMount = true, delayMs = 0 } = {}) {
  const first = useRef(true)
  useEffect(() => {
    const isFirst = first.current
    first.current = false
    if (!id || key == null || (isFirst && !onMount)) return
    if (!delayMs) { sound.play(id); return }
    const t = setTimeout(() => sound.play(id), delayMs)
    return () => clearTimeout(t)
  }, [key]) // eslint-disable-line react-hooks/exhaustive-deps
}
