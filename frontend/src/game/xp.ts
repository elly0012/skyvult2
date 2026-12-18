import type { XP } from '../api/types'

// Mirrors server/internal/store/xp.go. XP has no value: it's never spent and never becomes points.
export const XP_PER_CALL = 10
export const XP_PER_WIN = 5
export const XP_DAILY_CAP = 1500
export const STREAK_BADGES = [3, 5, 7, 10].map(n => ({ n, title: `${n} in a row` }))

/** XP to go from level n to n+1: 50·n^1.5. */
export const xpToNext = (n: number) => Math.round(50 * n ** 1.5)

export function levelOf(total: number): { level: number; into: number; need: number } {
  let level = 1
  let into = total
  while (into >= xpToNext(level)) { into -= xpToNext(level); level++ }
  return { level, into, need: xpToNext(level) }
}

export function xpState(total: number, streak: number, bestStreak: number): XP {
  return { total, ...levelOf(total), streak, bestStreak }
}
