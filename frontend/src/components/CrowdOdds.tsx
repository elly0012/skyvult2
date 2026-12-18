import { winPays } from '../game/odds'
import { fmt } from '../hooks'

// Crowd odds. Winners share the losers' stakes, so the less popular side pays more:
// following the crowd wins more often but pays less; going against it pays more.

/** A slim bar of how the room is splitting, above the pick buttons. */
export function CrowdBar({ up, down }: { up: number; down: number }) {
  const total = up + down
  return (
    <div className="crowd" aria-label={`Room so far: ${up} up, ${down} down`}>
      <span className="crowd__n crowd__n--up small">Up {up}</span>
      <div className="crowd__bar" aria-hidden="true">
        {total === 0 ? <span className="crowd__empty" /> : <>
          {up > 0 && <span className="crowd__up" style={{ flexGrow: up }} />}
          {down > 0 && <span className="crowd__down" style={{ flexGrow: down }} />}
        </>}
      </div>
      <span className="crowd__n crowd__n--down small">{down} Down</span>
    </div>
  )
}

/** What a win would pay for someone about to pick this side, shown on the button. */
export function ButtonOdds({ stake, same, other }: { stake: number; same: number; other: number }) {
  const { multiple, gain } = winPays(stake, same, other, true)
  return (
    <span className="btn__odds" title={gain > 0 ? `A win pays your ${fmt(stake)} back plus ${fmt(gain)}` : 'Nobody on the other side yet'}>
      <b>×{multiple.toFixed(2)}</b>
      <span className="small">{gain > 0 ? `+${fmt(gain)}` : 'no one against'}</span>
    </span>
  )
}

/** After picking: what a win pays now ("changes until picks close"), or for sure once locked. */
export function MyOdds({ stake, same, other, final }: { stake: number; same: number; other: number; final: boolean }) {
  const { multiple, gain } = winPays(stake, same, other, false)
  return (
    <span className="small my-odds">
      A win pays <b>×{multiple.toFixed(2)}</b> {gain > 0 ? `(+${fmt(gain)} pts)` : '(nobody against you yet)'}
      <span className="muted"> · {final ? 'final' : 'changes until picks close'}</span>
    </span>
  )
}
