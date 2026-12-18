/**
 * Crowd odds. Winners split the losers' stakes evenly (rounded down to 0.01 pt, like the server),
 * so what a win pays depends on how the room has picked:
 *   gain = stake × (other side ÷ your side)      multiple = 1 + other side ÷ your side
 * `joining` counts you in: for someone who hasn't picked yet, "if I pick Up, what would a win pay?"
 */
export function winPays(stake: number, same: number, other: number, joining: boolean): { multiple: number; gain: number } {
  const s = Math.round(stake * 100)
  const winners = same + (joining ? 1 : 0)
  if (winners <= 0 || s <= 0) return { multiple: 1, gain: 0 }
  const gain = Math.floor((other * s) / winners)
  return { multiple: Math.floor(((s + gain) / s) * 100) / 100, gain: gain / 100 }
}

/** The accuracy at which following this side breaks even: your side's share of the room. */
export function breakEven(same: number, other: number): number {
  return same + other === 0 ? 0.5 : same / (same + other)
}
