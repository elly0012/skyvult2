// Mirrors server/internal/store/leagues.go (used by the demo backend and tests).
export const LEAGUE_TIERS = ['Bronze', 'Silver', 'Gold', 'Sky'] as const
export const LEAGUE_SIZE = 30
export const LEAGUE_PRIOR = 10
export const LEAGUE_MIN_CALLS = 20

/** The win rate pulled toward 50% until there are enough calls to trust it; 0–100, one decimal. */
export const leagueScore = (right: number, calls: number) => Math.round(((right + LEAGUE_PRIOR) / (calls + 2 * LEAGUE_PRIOR)) * 1000) / 10

/** How many move up and down in a group of n (5 of 30). */
export const leagueMoves = (n: number) => ({ up: Math.floor((n + 5) / 6), down: Math.floor(n / 6) })

/** Weeks start Monday 00:00 GMT. */
export const leagueWeek = (now: number) => Math.floor((Math.floor(now / 86_400_000) + 3) / 7)
export const leagueWeekStart = (week: number) => (week * 7 - 3) * 86_400_000

export interface RankIn { userId: string; calls: number; right: number; joined: number }

/** Ranks a group and marks who'd move up or down if the week ended now. */
export function rankLeague<T extends RankIn>(rows: T[], tier: number) {
  const scored = rows.map(r => ({ ...r, score: leagueScore(r.right, r.calls), exact: (r.right + LEAGUE_PRIOR) / (r.calls + 2 * LEAGUE_PRIOR) }))
  scored.sort((a, b) => b.exact - a.exact || b.calls - a.calls || a.joined - b.joined)
  const { up, down } = leagueMoves(scored.length)
  const zone = (i: number, calls: number): 'up' | 'stay' | 'down' => {
    if (i < up && tier < LEAGUE_TIERS.length - 1 && calls >= LEAGUE_MIN_CALLS) return 'up'
    return i >= scored.length - down && tier > 0 ? 'down' : 'stay'
  }
  return scored.map(({ exact: _, ...r }, i) => ({ ...r, rank: i + 1, zone: zone(i, r.calls) }))
}
