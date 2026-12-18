import type { Mission } from '../api/types'

// Mirrors server/internal/store/missions.go: three missions a day, the same for everyone,
// new at 00:00 GMT. XP only; nothing is lost by skipping a day.
export const MISSION_XP = 25
export const FULL_SET_BADGE = 'Daily set'
export const MISSIONS_BADGE = 'Mission regular'
export const MISSIONS_BADGE_DAYS = 10
export const FAR_FROM_MIDDLE = 4.1 // × a room's volatility

export interface CallInfo { choice: 'up' | 'down' | 'pass'; result: number; minority: boolean; towardFar: boolean; streak: number }

type Def = Omit<Mission, 'progress' | 'done' | 'xp'> & { count: (c: CallInfo) => boolean }
const POOL: Record<string, Def> = {
  calls: { id: 'calls', title: 'Make 10 calls', detail: 'Pick Up or Down in 10 rounds, in any room.', goal: 10, count: c => c.choice !== 'pass' },
  right: { id: 'right', title: 'Get 5 calls right', detail: 'Five right calls today, in any room.', goal: 5, count: c => c.result > 0 },
  middle: { id: 'middle', title: 'Read the pull', detail: 'Three times, pick toward the middle line while the chart is far from it.', goal: 3, count: c => c.towardFar },
  crowd: { id: 'crowd', title: 'Beat the crowd', detail: 'Win a call on the side fewer players picked.', goal: 1, count: c => c.result > 0 && c.minority },
  run: { id: 'run', title: 'Three in a row', detail: 'Get three calls right in a row.', goal: 1, count: c => c.streak >= 3 && c.result > 0 },
  pass: { id: 'pass', title: 'Sit one out', detail: 'Pass on a round you\'re not sure about. Passing is free.', goal: 1, count: c => c.choice === 'pass' },
}
const PAIRS = [['middle', 'right'], ['crowd', 'pass'], ['middle', 'run'], ['right', 'crowd'], ['middle', 'pass'], ['run', 'crowd']] as const

export const missionDay = (now: number) => Math.floor(now / 86_400_000)

export function missionsFor(day: number): Def[] {
  const [a, b] = PAIRS[day % PAIRS.length]
  return [POOL.calls, POOL[a], POOL[b]]
}

/** Is the pick toward the middle while the chart is far from it? */
export function towardFar(pick: string, value: number, middle: number, volatility: number): boolean {
  const far = FAR_FROM_MIDDLE * volatility
  return (pick === 'up' && value < middle - far) || (pick === 'down' && value > middle + far)
}
