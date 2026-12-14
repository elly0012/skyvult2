import type { RoundState } from '../api'
import { sound } from './manager'

/**
 * Game sounds tied to confirmed round state, each played once per round even if
 * the screen re-mounts (navigating away and back never replays a result).
 */
const played = new Set<string>()
function once(key: string, fn: () => void) {
  if (played.has(key)) return
  played.add(key)
  if (played.size > 60) played.delete(played.values().next().value!)
  fn()
}

/** Result mark animations start ~0.35 s into the reveal; the chord / tone lands with them. */
const RESULT_DELAY_MS = 380

export function roundSounds(r: RoundState) {
  const pick = r.myPick
  if (!pick) return
  // The pick itself: confirmed by the server (myPick is set from the server state).
  once(`${r.roundId}:pick`, () => sound.play(pick === 'up' ? 'soro' : pick === 'down' ? 'fam' : 'pass'))
  if (pick === 'pass') return
  if (r.phase === 'locked') once(`${r.roundId}:lock`, () => sound.play('lock'))
  if (r.phase === 'settled' && r.result) {
    const res = r.result
    once(`${r.roundId}:result`, () => {
      sound.play('reveal')
      setTimeout(() => {
        sound.play(res.outcome === 'flat' ? 'cancelled' : res.myDelta > 0 ? 'correct' : 'incorrect')
      }, RESULT_DELAY_MS)
    })
  }
}

/**
 * Short tap for the main buttons only: primary actions (.cta), the main navigation
 * (tab bar, sidebar, More menu) and anything marked data-sound="tap". Everything else
 * is silent; Soro / Fam / Pass, invites and room joins have their own sounds.
 */
const MAIN = '.cta, .tab, .side-link, .more__item, [data-sound="tap"]'
export function installTapSounds() {
  const onClick = (e: MouseEvent) => {
    const el = (e.target as Element | null)?.closest?.(MAIN)
    if (!el || el.closest('[data-sound="none"]') || (el as HTMLButtonElement).disabled) return
    sound.play('tap')
  }
  document.addEventListener('click', onClick, { capture: true, passive: true })
  return () => document.removeEventListener('click', onClick, { capture: true })
}
