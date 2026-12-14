/**
 * The animated sticker set, mirrored from public/sorofam/motion/manifest.json.
 * Each sticker has an animated file (transparent WebP; GIF works too) and a static PNG poster,
 * which is what shows while loading, after a one-shot play, when the tab is hidden, and for
 * reduced motion.
 */
const BASE = '/sorofam/motion/'

export type StickerCategory = 'reactions' | 'celebrations' | 'characters' | 'sorofam'

export interface StickerDef {
  id: string
  title: string
  /** Animated source: .webp or .gif. */
  animated: string
  /** Static fallback: .png (or .svg). */
  poster: string
  durationMs: number
  categories: StickerCategory[]
}

const make = (id: string, title: string, categories: StickerCategory[]): StickerDef => ({
  id, title, categories, durationMs: 2000,
  animated: `${BASE}stickers/${id}.webp`,
  poster: `${BASE}posters/${id}.png`,
})

export const STICKERS = {
  'owl-wow': make('owl-wow', 'Wow', ['reactions', 'characters']),
  'frog-laugh': make('frog-laugh', 'Ha ha!', ['reactions', 'characters']),
  'fox-wink': make('fox-wink', 'Wink', ['reactions', 'characters']),
  'sky-scout': make('sky-scout', 'Sky Scout', ['characters', 'sorofam']),
  soro: make('soro', 'Up', ['reactions', 'sorofam']),
  fam: make('fam', 'Down', ['reactions', 'sorofam']),
  'lock-in': make('lock-in', 'Locked in', ['reactions']),
  reveal: make('reveal', 'The reveal', ['reactions']),
  miss: make('miss', 'Miss', ['reactions']),
  'room-chat': make('room-chat', 'Chat', ['reactions']),
  correct: make('correct', 'Right call', ['celebrations']),
  champion: make('champion', 'Champion', ['celebrations']),
  'first-pick': make('first-pick', 'First pick', ['celebrations']),
  'spark-spin': make('spark-spin', 'Spark', ['celebrations', 'sorofam']),
  ambassador: make('ambassador', 'Ambassador', ['celebrations', 'sorofam']),
  host: make('host', 'Host', ['sorofam']),
  invite: make('invite', 'Invite', ['sorofam']),
  refund: make('refund', 'Returned', ['sorofam']),
} as const satisfies Record<string, StickerDef>

export type StickerId = keyof typeof STICKERS
export const STICKER_IDS = Object.keys(STICKERS) as StickerId[]
export const isStickerId = (id: string): id is StickerId => id in STICKERS

export const CATEGORIES: { id: StickerCategory; label: string }[] = [
  { id: 'reactions', label: 'Reactions' },
  { id: 'celebrations', label: 'Celebrations' },
  { id: 'characters', label: 'Characters' },
  { id: 'sorofam', label: 'Skyvult' },
]

export const inCategory = (c: StickerCategory) => STICKER_IDS.filter(id => (STICKERS[id].categories as readonly StickerCategory[]).includes(c))

/** Encoded sizes in public/sorofam/motion (px). 512 is the original. */
const TIERS = [96, 160] as const

/**
 * The smallest file that stays sharp at `cssPx` on this screen: a 40 px reaction on a 2x phone
 * loads the 96 px file (about a quarter of the original), the 220 px hero loads the original.
 * Slight upscaling (up to ~1.3x) is invisible on animated art and saves a tier.
 */
export function stickerSrc(id: StickerId, cssPx: number, light = false) {
  const dpr = Math.min(typeof devicePixelRatio === 'number' ? devicePixelRatio : 1, 3)
  const need = cssPx * dpr
  // light (slow connection / modest phone): never the heavy 512 original; the largest small tier
  // scaled up still animates and looks fine in motion. Better than a frozen poster.
  const tier = TIERS.find(t => need <= t * 1.3) ?? (light ? TIERS[TIERS.length - 1] : undefined)
  const def = STICKERS[id]
  return tier
    ? { tier, animated: `${BASE}stickers/${tier}/${id}.webp`, poster: `${BASE}posters/${tier}/${id}.png` }
    : { tier: 512, animated: def.animated, poster: def.poster }
}
