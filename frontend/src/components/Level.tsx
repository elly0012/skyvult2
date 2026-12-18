import type { XP } from '../api'
import { XP_DAILY_CAP, XP_PER_CALL, XP_PER_WIN } from '../game/xp'

/** Level and progress to the next, for the sidebar. */
export function LevelRow({ xp }: { xp: XP }) {
  return (
    <a href="#/profile" className="level-row" aria-label={`Level ${xp.level}, ${xp.into} of ${xp.need} XP to level ${xp.level + 1}`}>
      <span className="level-row__lv">Level {xp.level}</span>
      <span className="level-row__xp small muted num">{xp.into}/{xp.need} XP</span>
      <Meter value={xp.into / xp.need} />
    </a>
  )
}

/** A small level number on the avatar (top bar). */
export const LevelPip = ({ level }: { level: number }) => <span className="level-pip" aria-label={`Level ${level}`}>{level}</span>

/** The Profile card: level, progress, streaks, and how XP is earned. */
export function LevelCard({ xp }: { xp: XP }) {
  return (
    <section className="glass level-card">
      <div className="level-card__top">
        <span className="level-card__lv"><small className="muted">Level</small><b className="num">{xp.level}</b></span>
        <div className="level-card__bar">
          <span className="small"><b className="num">{(xp.need - xp.into).toLocaleString()}</b> XP to level {xp.level + 1}</span>
          <Meter value={xp.into / xp.need} />
          <span className="small muted num">{xp.total.toLocaleString()} XP in total</span>
        </div>
      </div>
      <div className="level-card__streaks">
        <span><small className="muted">Right calls in a row</small><b className="num">{xp.streak}</b></span>
        <span><small className="muted">Best run</small><b className="num">{xp.bestStreak}</b></span>
      </div>
      <p className="small muted">
        Every Up or Down call earns {XP_PER_CALL} XP, and {XP_PER_CALL + XP_PER_WIN} when you're right. Up to {XP_DAILY_CAP.toLocaleString()} XP a day
        counts. XP shows your experience only: it can't be spent and never turns into points. Streak badges come at 3, 5, 7 and 10 right calls in a row;
        a flat round or a pass doesn't break a run.
      </p>
    </section>
  )
}

const Meter = ({ value }: { value: number }) => (
  <span className="xp-meter" aria-hidden="true"><span style={{ width: `${Math.max(0, Math.min(1, value)) * 100}%` }} /></span>
)
