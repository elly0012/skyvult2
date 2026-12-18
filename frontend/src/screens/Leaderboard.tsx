import { useState } from 'react'
import { api, type Period } from '../api'
import { LeaderRows } from '../components/LeaderRows'
import { LeagueBoard } from '../components/LeagueBoard'
import { useAsync } from '../hooks'

type Tab = Period | 'league'
const periods: { id: Tab; label: string }[] = [
  { id: 'league', label: 'League' },
  { id: 'day', label: 'Today' },
  { id: 'week', label: 'This week' },
  { id: 'all', label: 'All time' },
]

/** `refreshKey`: change it (e.g. the player's balance) to reload in place after a round settles. */
export function Leaderboard({ compact = false, refreshKey }: { compact?: boolean; refreshKey?: unknown }) {
  const [period, setPeriod] = useState<Tab>(compact ? 'day' : 'league')
  const league = period === 'league'
  const { data, error } = useAsync(() => (league ? Promise.resolve(null) : api.getLeaderboard(period)), [period, refreshKey])
  const rows = compact ? data?.slice(0, 5) : data

  return (
    <div className={compact ? 'panel' : 'screen'}>
      <div className="screen__head">
        {compact ? <h3>Top players today</h3> : <h2 className="screen__title">Leaderboard</h2>}
        <p className="leaders__about">{compact ? 'Most points won today. Resets at midnight.' : league ? 'Your group this week. Call well to move up a tier.' : 'Ranked by points won. Play rounds to climb; points have no cash value.'}</p>
      </div>
      {!compact && (
        <div className="segmented glass" role="tablist" style={{ ['--n' as string]: periods.length }}>
          <span className="segmented__pill" aria-hidden="true"
            style={{ ['--i' as string]: periods.findIndex(p => p.id === period) }} />
          {periods.map(p => (
            <button key={p.id} role="tab" aria-selected={period === p.id}
              className={period === p.id ? 'on' : ''} onClick={() => setPeriod(p.id)}>{p.label}</button>
          ))}
        </div>
      )}
      {league ? <LeagueBoard refreshKey={refreshKey} /> : <>
        {error && <p className="error">{error}</p>}
        {rows ? <LeaderRows rows={rows} compact={compact} /> : <p className="muted">Loading…</p>}
      </>}
    </div>
  )
}
