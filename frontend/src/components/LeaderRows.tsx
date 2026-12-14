import { Art, Avatar } from './Art'
import type { LeaderboardEntry } from '../api'
import { signed } from '../hooks'
import { Crown } from '../stickers/Motion'
import { countryName, Flag } from './Flag'

export function LeaderRows({ rows, compact = false }: { rows: LeaderboardEntry[]; compact?: boolean }) {
  return (
    <ol className={`leaders ${compact ? 'leaders--compact' : ''}`}>
      {rows.map(r => (
        <li key={r.userId} className={`leader ${r.isMe ? 'leader--me' : ''} ${r.rank <= 3 ? `leader--top${r.rank}` : ''}`}>
          <span className="leader__rank">
            {r.rank <= 3 ? <Art name={(['badges-gold', 'badges-silver', 'badges-bronze'] as const)[r.rank - 1]} size={26} alt={`Rank ${r.rank}`} /> : r.rank}
          </span>
          <span className="leader__avatar">
            {r.rank === 1 && <Crown size={compact ? 16 : 18} className="leader__crown" />}
            <Avatar id={r.userId} size={compact ? 30 : 36} />
          </span>
          <span className="leader__name">
            <span className="leader__title"><span className="leader__nick">{r.name}</span><Flag code={r.country} />{r.isMe && <span className="tag">you</span>}</span>
            <span className="leader__desc">
              {[r.country && countryName(r.country), compact ? null : `${r.rounds} rounds`, `${Math.round(r.winRate * 100)}% wins`].filter(Boolean).join(' · ')}
            </span>
          </span>
          <span className={`leader__score ${r.score < 0 ? 'muted' : ''}`}>{signed(r.score)}</span>
        </li>
      ))}
    </ol>
  )
}
