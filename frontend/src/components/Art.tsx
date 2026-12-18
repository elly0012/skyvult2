import { soroFamAssets, type SoroFamAsset } from '../assets'

/** One Skyvult asset as an <img>. Decorative by default (alt=""); pass alt when it carries meaning. */
export function Art({ name, size = 24, alt = '', className }: {
  name: SoroFamAsset; size?: number; alt?: string; className?: string
}) {
  const src = soroFamAssets[name]
  return (
    <img src={src} srcSet={artSrcSet(src)} sizes={`${size}px`} width={size} height={size} alt={alt} className={className}
      draggable={false} decoding="async" onError={pngFallback} />
  )
}

/** Raster art comes in 256 and 512 px: the browser picks by display size and screen density. */
export function artSrcSet(src: string) {
  const m = src.match(/^\/sorofam\/art\/([\w-]+)\.webp$/)
  return m ? `/sorofam/art/256/${m[1]}.webp 256w, ${src} 512w` : undefined
}

/** If an SVG fails (blocked, corrupt, very old browser), show its PNG copy from public/sorofam/png. */
function pngFallback(e: React.SyntheticEvent<HTMLImageElement>) {
  const img = e.currentTarget
  const m = img.src.match(/\/sorofam\/(?!png\/)(.+)\.svg$/)
  if (m) img.src = `/sorofam/png/${m[1]}.png`
}

const animals: SoroFamAsset[] = ['avatars-cat', 'avatars-owl', 'avatars-fox', 'avatars-lion', 'avatars-frog', 'avatars-elephant']

/** Stable animal for a player, from their id or name. */
export function avatarFor(key: string): SoroFamAsset {
  let h = 0
  for (const c of key) h = (h * 31 + c.charCodeAt(0)) | 0
  return animals[Math.abs(h) % animals.length]
}

/** A player's avatar: their chosen one if given, otherwise a stable animal from their id. */
export function Avatar({ id, asset, size = 32 }: { id: string; asset?: string; size?: number }) {
  const name = asset && asset in soroFamAssets ? (asset as SoroFamAsset) : avatarFor(id)
  return <Art name={name} size={size} className="avatar-img" />
}

const badgeArt: [RegExp, SoroFamAsset][] = [
  [/1st|champ/i, 'badges-gold'],
  [/2nd|silver/i, 'badges-silver'],
  [/3rd|bronze/i, 'badges-bronze'],
  [/early|first/i, 'badges-first-pick'],
  [/feedback/i, 'badges-great-feedback'],
  [/host/i, 'badges-room-host'],
  [/^10 in a row/i, 'badges-gold'],
  [/^7 in a row/i, 'badges-silver'],
  [/^5 in a row/i, 'badges-bronze'],
]

/** Artwork for a badge or prize title; falls back to Trailblazer. */
export const badgeFor = (title: string): SoroFamAsset =>
  badgeArt.find(([re]) => re.test(title))?.[1] ?? 'badges-trailblazer'
