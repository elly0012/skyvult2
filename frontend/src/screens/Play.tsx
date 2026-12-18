import { RoundLog } from '../components/RoundLog'
import { ChevronDown, CircleHelp, TrendingDown, TrendingUp } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, type Pick, type Room, type Tournament, type XP } from '../api'
import { Art } from '../components/Art'
import { Chart, type Tone } from '../components/Chart'
import { Missions } from '../components/Missions'
import { ButtonOdds, CrowdBar, MyOdds } from '../components/CrowdOdds'
import { Sheet } from '../components/Sheet'
import { Beads, Burst, CountUp, Rolling, WaitRing } from '../components/Wait'
import { CorrectMark, FamArrow, LockSnap, MissMark, ReturnMark, SoroArrow } from '../stickers/Motion'
import { ReactionBar } from '../stickers/Reactions'
import { roundSounds } from '../sound/cues'
import { fmt, signed, useCountdown, useRound } from '../hooks'

const PHASE_S = { open: 10, locked: 12, settled: 4 } as const

interface Props {
  room: Room
  tournament?: Tournament
  points: number | undefined
  xp: XP
  onRooms: () => void
  onWallet: () => void
}

export function Play({ room, tournament, points, xp, onRooms, onWallet }: Props) {
  const { round, skew } = useRound(room.id)
  const secs = useCountdown(round?.phaseEndsAt, skew)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [rules, setRules] = useState(false)

  // Sounds start on the same render as the matching animation (arrow, lock, result mark).
  useEffect(() => {
    if (round) roundSounds(round)
  }, [round?.roundId, round?.myPick, round?.phase, round?.result]) // eslint-disable-line react-hooks/exhaustive-deps

  // The big number, delta and "ahead / behind" follow the chart head every frame, written to the DOM.
  const rowEl = useRef<HTMLDivElement>(null)
  const valueEl = useRef<HTMLSpanElement>(null)
  const deltaEl = useRef<HTMLSpanElement>(null)
  const standingEl = useRef<HTMLSpanElement>(null)
  const live = useRef<{ open: number | null; pick: Pick | null }>({ open: null, pick: null })
  live.current = { open: round?.openValue ?? null, pick: round?.myPick ?? null }
  const onHead = useCallback((v: number, tone: Tone) => {
    const { open, pick } = live.current
    if (rowEl.current) rowEl.current.className = `value-row tone-${tone}`
    if (valueEl.current) valueEl.current.textContent = v.toFixed(2)
    if (deltaEl.current) deltaEl.current.textContent = open == null ? '' : signed(v - open)
    if (standingEl.current) {
      const ahead = pick === 'up' ? tone === 'up' : pick === 'down' ? tone === 'down' : false
      const state = tone === 'neutral' ? 'even' : ahead ? 'ahead' : 'behind'
      if (standingEl.current.dataset.state !== state) {
        standingEl.current.dataset.state = state
        standingEl.current.textContent = state === 'even' ? 'Level with entry' : state === 'ahead' ? 'You\'re ahead' : 'You\'re behind'
      }
    }
  }, [])

  // XP gained this round: the total when picks closed vs now (the server's update follows the result).
  const xpAtLock = useRef<{ round: string; total: number } | null>(null)
  if (round && round.phase !== 'settled' && xpAtLock.current?.round !== round.roundId) xpAtLock.current = { round: round.roundId, total: xp.total }
  const xpGain = round?.phase === 'settled' && xpAtLock.current?.round === round.roundId ? xp.total - xpAtLock.current.total : 0

  if (!round) return <div className="screen screen--center muted">Joining {room.name}…</div>

  const last = round.ticks[round.ticks.length - 1]?.v ?? 0
  const open = round.phase === 'open'
  const broke = points != null && points < room.stake
  const canPick = open && !round.myPick && !busy
  const pickLabel = round.myPick === 'up' ? 'Up ↑' : round.myPick === 'down' ? 'Down ↓' : null

  async function choose(pick: Pick) {
    setBusy(true)
    setError(null)
    try { await api.predict(round!.roomId, round!.roundId, pick) }
    catch (e) { setError((e as Error).message) }
    finally { setBusy(false) }
  }

  return (
    <div className="screen play">
      {tournament && (
        <div className="ribbon"><Art name="badges-gold" size={20} /> Playing in {tournament.name}</div>
      )}

      <section className="glass chart-card">
        <header className="chart-card__head">
          <button className="room-switch" onClick={onRooms} aria-label={`Room: ${room.name}. Change room`}>
            <h1>{room.name}</h1>
            <span className="muted small">{room.chartName} <ChevronDown size={13} /></span>
          </button>
          <span className="pill">Round {round.roundIndex}/{round.roundsTotal}</span>
        </header>

        <div ref={rowEl} className="value-row tone-neutral">
          <span ref={valueEl} className="value">{fmt(last)}</span>
          <span ref={deltaEl} className="delta" />
        </div>

        <Chart ticks={round.ticks} openValue={round.openValue} lockedAt={round.lockedAt} pickLabel={pickLabel}
          skew={skew} onHead={onHead} middle={round.middle} />

        <footer className={`chart-card__foot${round.phase === 'open' && secs <= 3 ? ' is-final' : ''}`}>
          <PhaseLabel phase={round.phase} secs={secs} roundId={round.roundId} />
          <Beads total={PHASE_S[round.phase]} endsAt={round.phaseEndsAt} skew={skew}
            tone={round.phase === 'open' ? 'neutral' : round.phase} />
        </footer>
      </section>

      <section className="stats">
        <div className="stat-chip"><Art name="rooms-group" size={20} /><b>{round.participants}</b> playing</div>
        <div className="stat-chip"><Art name="currency-spark-mini" size={18} /><b>{fmt(round.pointsAtRisk)}</b> pts at risk</div>
        <ReactionBar roomId={room.id} />
      </section>

      <div className="decision" key={round.roundId + (round.myPick ?? '') + round.phase}>
        {round.phase === 'settled' && round.result ? (
          <Result pick={round.myPick} outcome={round.result.outcome} delta={round.result.myDelta} xpGain={xpGain} streak={xp.streak} />
        ) : round.myPick ? (
          <>
            {round.myPick !== 'pass' && <CrowdBar up={round.up} down={round.down} />}
            <Locked pick={round.myPick} stake={room.stake} phase={round.phase} endsAt={round.phaseEndsAt} skew={skew}
              secs={secs} standingRef={standingEl} up={round.up} down={round.down} />
          </>
        ) : broke ? (
          <div className="banner glass banner--cta">
            <Art name="currency-wallet" size={40} />
            <span>You're out of points for this room.</span>
            <button className="cta" onClick={onWallet}>Get free points</button>
          </div>
        ) : (
          <>
            {open && <CrowdBar up={round.up} down={round.down} />}
            <div className="actions">
              <button className="btn btn--up" data-sound="none" disabled={!canPick} onClick={() => choose('up')}>
                <TrendingUp size={22} strokeWidth={2} />
                <span className="btn__name">Up</span>
                {open && <ButtonOdds stake={room.stake} same={round.up} other={round.down} />}
              </button>
              <button className="btn btn--down" data-sound="none" disabled={!canPick} onClick={() => choose('down')}>
                <TrendingDown size={22} strokeWidth={2} />
                <span className="btn__name">Down</span>
                {open && <ButtonOdds stake={room.stake} same={round.down} other={round.up} />}
              </button>
            </div>
            <div className="below-actions">
              <span className="muted small">
                {open ? `${fmt(room.stake)} pts per pick · no cash value` : 'Picks are closed — next round soon'}
              </span>
              <span className="below-actions__links">
                <button className="link" onClick={() => setRules(true)}><CircleHelp size={14} /> How scoring works</button>
                <button className="link" data-sound="none" disabled={!canPick} onClick={() => choose('pass')}>
                  <Art name="play-pass" size={20} /> Pass
                </button>
              </span>
            </div>
          </>
        )}
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      <MiddleTip onMore={() => setRules(true)} />

      <Missions refreshKey={`${xp.total}:${round.phase === 'settled' ? round.roundId : ''}`} />

      <RoundLog roomId={room.id} refreshKey={round.phase === 'settled' ? round.roundId : null} />

      <Sheet open={rules} onClose={() => setRules(false)} title="How scoring works">
        <ol className="rules">
          <li><b>Pick in the first {PHASE_S.open} seconds.</b> Up if you think the chart ends higher, Down if lower, or pass for free.</li>
          <li><b>The entry point locks.</b> When picks close, the current value becomes the entry (the lime marker).</li>
          <li><b>The chart runs {PHASE_S.locked} seconds.</b> Above the entry at the end is Up; below is Down.</li>
          <li><b>Winners split the losers' stakes.</b> If it ends exactly on the entry, everyone gets their stake back.</li>
        </ol>
        <h4 className="rules__h">Reading the chart</h4>
        <p className="small">Every chart is pulled gently back toward its <b>middle line ({round.middle})</b>. The further it drifts away, the stronger the pull.
          Far above the middle, Down is more likely; far below, Up is. It's a tendency, not a promise: a player who always picks toward the middle is right about
          <b> 6 times in 10</b>, and about 8 in 10 when the chart is very far out.</p>
        <h4 className="rules__h">Crowd odds</h4>
        <p className="small">Because winners share the losers' stakes, the less popular side pays more. If 6 in 10 players pick Up, an Up win pays about ×1.7
          and a Down win about ×2.5. When everyone reads the pull the same way, it pays less, so the skill is spotting when the crowd has it wrong.</p>
        <p className="muted small">Fictional charts and free play points only. Points have no cash value and can't be bought or cashed out.</p>
      </Sheet>
    </div>
  )
}

const TIP_KEY = 'skyvult.tip.middle'

/** Shown once, until dismissed: the one thing worth knowing about the charts. */
function MiddleTip({ onMore }: { onMore: () => void }) {
  const [open, setOpen] = useState(() => { try { return !localStorage.getItem(TIP_KEY) } catch { return false } })
  if (!open) return null
  const close = () => { try { localStorage.setItem(TIP_KEY, '1') } catch { /* private mode */ } setOpen(false) }
  return (
    <aside className="glass tip" aria-label="Tip">
      <Art name="art-sky-scout" size={40} />
      <p className="small">
        <b>Tip: watch the middle line.</b> Charts drift back toward it, so far above it Down is more likely, and far below it Up is.
        It's right about 6 times in 10, not always.
      </p>
      <span className="tip__actions">
        <button className="link" onClick={onMore}>More</button>
        <button className="chip" onClick={close}>Got it</button>
      </span>
    </aside>
  )
}

function PhaseLabel({ phase, secs, roundId }: { phase: string; secs: number; roundId: string }) {
  const text = phase === 'open' ? 'Pick in' : phase === 'locked' ? 'Closes in' : 'Next round in'
  return (
    <span className={`phase phase--${phase}`}>
      {phase === 'locked'
        ? <LockSnap size={20} play={roundId} className="phase__icon" />
        : <Art name={phase === 'open' ? 'play-pending' : 'play-reveal'} size={20} className="phase__icon" />} {text} <span><Rolling value={secs} className="phase__secs" />s</span>
    </span>
  )
}

function Locked({ pick, stake, phase, endsAt, skew, secs, standingRef, up, down }: {
  pick: Pick; stake: number; phase: string; endsAt: number; skew: number; secs: number
  standingRef: React.RefObject<HTMLSpanElement | null>; up: number; down: number
}) {
  if (pick === 'pass') return <div className="banner glass"><Art name="play-pass" size={28} /> You passed this round</div>
  const total = (phase === 'open' ? PHASE_S.open : PHASE_S.locked) * 1000
  return (
    <div className={`glass locked locked--${pick}`}>
      <WaitRing endsAt={endsAt} totalMs={total} skew={skew}>
        {pick === 'up' ? <SoroArrow size={36} title="Up" /> : <FamArrow size={36} title="Down" />}
        {phase === 'locked' && <LockSnap size={24} className="locked__lock" title="Locked" />}
      </WaitRing>
      <div className="locked__text">
        <span className="locked__title">Locked in · {pick === 'up' ? 'Up' : 'Down'}</span>
        <span className="muted small">{fmt(stake)} pts in · {phase === 'open' ? 'entry sets in' : 'result in'} <Rolling value={secs} />s</span>
        <MyOdds stake={stake} same={pick === 'up' ? up : down} other={pick === 'up' ? down : up} final={phase !== 'open'} />
        {phase === 'locked'
          ? <span ref={standingRef} className="standing" data-state="even">Level with entry</span>
          : <span className="standing" data-state="waiting">Waiting for the entry point</span>}
      </div>
    </div>
  )
}

function Result({ pick, outcome, delta, xpGain, streak }: { pick: Pick | null; outcome: string; delta: number; xpGain: number; streak: number }) {
  const label = outcome === 'up' ? 'Closed up' : outcome === 'down' ? 'Closed down' : 'Closed flat'
  const played = pick === 'up' || pick === 'down'
  const tone = delta > 0 ? 'up' : delta < 0 ? 'down' : 'neutral'
  const format = useCallback((n: number) => `${n > 0 ? '+' : n < 0 ? '−' : ''}${Math.abs(n).toFixed(2)} pts`, [])
  return (
    <div className={`banner glass banner--result banner--${tone} ${played && delta < 0 ? 'banner--miss' : ''}`}>
      <span className="result__art">
        {!played ? <Art name="play-reveal" size={48} className="pop-in" />
          : outcome === 'flat' ? <ReturnMark size={48} title="Round cancelled, stake returned" />
          : delta > 0 ? <MissOrWin win /> : <MissOrWin />}
        {played && delta > 0 && <Burst tone="up" />}
      </span>
      <span className="muted small">{label}</span>
      <b>{!pick ? 'You sat this one out' : pick === 'pass' ? 'You passed' : outcome === 'flat' ? 'Stake returned to your balance' : <CountUp value={delta} format={format} />}</b>
      {played && (xpGain > 0 || streak >= 2) && (
        <span className="result__xp small">
          {xpGain > 0 && <span className="xp-gain">+{xpGain} XP</span>}
          {streak >= 2 && delta > 0 && <span className="muted">{streak} right in a row</span>}
        </span>
      )}
    </div>
  )
}

const MissOrWin = ({ win }: { win?: boolean }) =>
  win ? <CorrectMark size={48} title="Correct" /> : <MissMark size={48} title="Incorrect" />
