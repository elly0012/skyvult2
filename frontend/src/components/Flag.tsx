/**
 * Country flag from an ISO 3166-1 alpha-2 code. Uses the system's flag emoji where it exists
 * (phones, Macs: no download). Windows has no flag emoji, so there it loads a small SVG flag
 * from /flags (country-flag-icons, MIT), only for the flags on screen; a code badge if that fails.
 */
import { useState } from 'react'

let emojiFlags: boolean | null = null
function supportsFlagEmoji() {
  if (emojiFlags !== null) return emojiFlags
  try {
    const c = document.createElement('canvas')
    c.width = c.height = 20
    const g = c.getContext('2d', { willReadFrequently: true })!
    g.font = '16px sans-serif'
    g.textBaseline = 'top'
    g.fillText('\u{1F1EC}\u{1F1ED}', 0, 0) // GH: coloured when flags exist, plain letters otherwise
    const d = g.getImageData(0, 0, 20, 20).data
    let colour = false
    for (let i = 0; i < d.length && !colour; i += 4) colour = d[i + 3] > 0 && (Math.abs(d[i] - d[i + 1]) > 40 || Math.abs(d[i + 1] - d[i + 2]) > 40)
    emojiFlags = colour
  } catch { emojiFlags = false }
  return emojiFlags
}

const names = typeof Intl !== 'undefined' && 'DisplayNames' in Intl ? new Intl.DisplayNames(['en'], { type: 'region' }) : null
export const countryName = (code: string) => { try { return names?.of(code) ?? code } catch { return code } }

export function Flag({ code }: { code?: string }) {
  if (!code || !/^[A-Z]{2}$/.test(code)) return null
  const name = countryName(code)
  if (!supportsFlagEmoji()) return <FlagImage code={code} name={name} />
  const emoji = String.fromCodePoint(...[...code].map(c => 0x1f1e6 + c.charCodeAt(0) - 65))
  return <span className="flag" role="img" aria-label={name} title={name}>{emoji}</span>
}

function FlagImage({ code, name }: { code: string; name: string }) {
  const [failed, setFailed] = useState(false)
  if (failed) return <span className="flag flag--code" role="img" aria-label={name} title={name}>{code}</span>
  return <img className="flag flag--img" src={`${import.meta.env.BASE_URL}flags/${code}.svg`} width={18} height={12}
    alt={name} title={name} loading="lazy" decoding="async" onError={() => setFailed(true)} />
}
