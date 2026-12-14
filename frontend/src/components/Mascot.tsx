import { soroFamAssets, type SoroFamAsset } from '../assets'

/** The Skyvult wordmark (dark-background version). */
export function Wordmark({ height = 22 }: { height?: number }) {
  return <img src={soroFamAssets['brand-wordmark-dark']} height={height} width={(height * 534) / 128} alt="Skyvult" className="wordmark" />
}

export function Empty({ text, art = 'art-sky-scout' }: { text: string; art?: SoroFamAsset }) {
  return (
    <div className="empty">
      <img src={soroFamAssets[art]} width={112} height={112} alt="" />
      <p>{text}</p>
    </div>
  )
}

/** Skyvult logo (bird + lettering) for dark backgrounds. Proportions from the supplied SVG. */
export function SkyvultLogo({ height = 28 }: { height?: number }) {
  return <img src={`${import.meta.env.BASE_URL}skyvult/Skyvult-on-dark.svg`} height={height} width={Math.round((height * 574) / 156)}
    alt="Skyvult" className="wordmark skyvult-logo" decoding="async" />
}
