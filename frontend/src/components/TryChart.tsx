import { ArrowDown, ArrowUp } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'

/**
 * A tiny practice round for the sign-in page: six points, a hollow "?" at seven, Up or Down.
 * Nothing is saved and no points move. All seven values exist up front, so the scale never jumps
 * when the last point is revealed.
 */
const W = 320, H = 132, PAD = 16, STEP = (W - PAD * 2 - 18) / 6

function series(): number[] {
  const v = [50]
  for (let i = 1; i < 7; i++) v.push(v[i - 1] + (Math.random() < 0.5 ? -1 : 1) * (4 + Math.random() * 10))
  return v
}

export function TryChart() {
  const [values, setValues] = useState(series)
  const [pick, setPick] = useState<'up' | 'down' | null>(null)
  const revealed = pick !== null

  const pts = useMemo(() => {
    const lo = Math.min(...values), hi = Math.max(...values)
    return values.map((v, i) => [PAD + i * STEP, PAD + (1 - (v - lo) / (hi - lo || 1)) * (H - PAD * 2)] as const)
  }, [values])
  const went: 'up' | 'down' = values[6] >= values[5] ? 'up' : 'down'
  const right = pick === went

  // Next practice round a moment after the reveal.
  useEffect(() => {
    if (!revealed) return
    const t = setTimeout(() => { setValues(series()); setPick(null) }, 3200)
    return () => clearTimeout(t)
  }, [revealed])

  const line = pts.slice(0, 6).map(([x, y]) => `${x},${y}`).join(' ')
  const [x5, y5] = pts[5], [x6, y6] = pts[6]
  const seg = Math.hypot(x6 - x5, y6 - y5)

  return (
    <div className="try">
      <div className="try__head">
        <span>Practice round</span>
        <span className="try__note">Fictional chart · nothing saved</span>
      </div>
      <svg className="try__chart" viewBox={`0 0 ${W} ${H}`} role="img"
        aria-label={`Practice chart: ${values.slice(0, 6).map(v => v.toFixed(0)).join(', ')}. Next point hidden.`}>
        <line className="try__guide" x1={PAD} x2={W - PAD} y1={y5} y2={y5} />
        <polyline className="try__line" points={line} key={values[0] + values[1]} />
        {revealed && (
          <line className={`try__seg try__seg--${went}`} x1={x5} y1={y5} x2={x6} y2={y6}
            style={{ strokeDasharray: seg, strokeDashoffset: seg }} />
        )}
        <circle className={revealed ? 'try__dot' : 'try__dot try__dot--end'} cx={x5} cy={y5} r={5} />
        {revealed
          ? <circle className="try__dot try__dot--end try__dot--late" cx={x6} cy={y6} r={5} />
          : (
            <g className="try__q">
              <circle cx={x6} cy={y5} r={11} />
              <text x={x6} y={y5 + 4.5} textAnchor="middle">?</text>
            </g>
          )}
      </svg>
      <div className="try__actions">
        <button type="button" className={`try__btn ${pick === 'up' ? 'is-picked' : ''}`} disabled={revealed} onClick={() => setPick('up')} data-sound="tap">
          <ArrowUp size={18} /> Up
        </button>
        <button type="button" className={`try__btn ${pick === 'down' ? 'is-picked' : ''}`} disabled={revealed} onClick={() => setPick('down')} data-sound="tap">
          <ArrowDown size={18} /> Down
        </button>
      </div>
      <p className="try__result" aria-live="polite">
        {revealed ? (right ? `It went ${went}. Nice call.` : `It went ${went}. Not this time.`) + ' Sign in to play for points.' : 'Which way next? Try it, it’s free.'}
      </p>
    </div>
  )
}
