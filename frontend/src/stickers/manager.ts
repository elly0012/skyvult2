/**
 * StickerManager: one place that owns everything stickers share.
 *
 *  - Environment: reduced motion and page visibility, as a tiny external store (useStickerEnv).
 *    Hidden pages stop every animated sticker and pause CSS motion (via :root[data-hidden]).
 *  - Loading: animated files are fetched lazily, once, and kept as Blobs (small LRU). Each play gets
 *    its own object URL, so the animation always starts on frame 0 and no network is used twice.
 *    URLs are revoked when the play ends: no leaks.
 *  - Reactions: client-side cooldown (the server enforces it too) and "recently used".
 *  - Achievements: firstTime(key) so a badge celebration plays once, not on every visit.
 */
import { useSyncExternalStore } from 'react'

/** slow: Data Saver on, or a 2G/3G-class connection (Network Information API; unknown = not slow). */
interface Env { reduced: boolean; hidden: boolean; lite: boolean; slow: boolean }
type Connection = EventTarget & { saveData?: boolean; effectiveType?: string }
const connection = (navigator as Navigator & { connection?: Connection }).connection
const isSlow = () => !!connection && (!!connection.saveData || /(^|-)(2g|3g)$/.test(connection.effectiveType ?? ''))

const RECENT_KEY = 'sorofam.stickers.recent'
const SEEN_KEY = 'sorofam.stickers.seen'
const BLOB_CACHE = 10

class StickerManager {
  private env: Env
  private listeners = new Set<() => void>()
  private blobs = new Map<string, Promise<Blob>>()
  private liveUrls = new Set<string>()
  private sent: number[] = []

  /** One reaction every 3 s, and at most 5 in any 30 s. */
  readonly cooldown = { gapMs: 3000, burst: 5, windowMs: 30_000 }

  constructor() {
    const mq = matchMedia('(prefers-reduced-motion: reduce)')
    const nav = navigator as Navigator & { deviceMemory?: number }
    this.env = {
      reduced: mq.matches,
      hidden: document.hidden,
      // Low-end Android: fewer particles and fewer simultaneous reactions.
      lite: (nav.hardwareConcurrency ?? 8) <= 4 || (nav.deviceMemory ?? 8) <= 2,
      slow: isSlow(),
    }
    connection?.addEventListener?.('change', () => this.set({ slow: isSlow() }))
    mq.addEventListener('change', () => this.set({ reduced: mq.matches }))
    document.addEventListener('visibilitychange', () => this.set({ hidden: document.hidden }))
    this.syncRoot()
  }

  // ── Environment store ──
  getEnv = () => this.env
  subscribe = (fn: () => void) => { this.listeners.add(fn); return () => { this.listeners.delete(fn) } }
  private set(patch: Partial<Env>) {
    this.env = { ...this.env, ...patch }
    this.syncRoot()
    this.listeners.forEach(l => l())
  }
  private syncRoot() {
    if (this.env.hidden) document.documentElement.dataset.hidden = ''
    else delete document.documentElement.dataset.hidden
  }

  // ── Loading ──
  private load(src: string): Promise<Blob> {
    let p = this.blobs.get(src)
    if (p) {
      this.blobs.delete(src) // refresh LRU position
      this.blobs.set(src, p)
      return p
    }
    p = fetch(src).then(r => (r.ok ? r.blob() : Promise.reject(new Error(`Sticker ${src}: ${r.status}`))))
    p.catch(() => this.blobs.delete(src))
    this.blobs.set(src, p)
    while (this.blobs.size > BLOB_CACHE) this.blobs.delete(this.blobs.keys().next().value!)
    return p
  }

  /** A fresh object URL for one play of `src`. Always pair with release(). */
  async acquire(src: string) {
    const url = URL.createObjectURL(await this.load(src))
    this.liveUrls.add(url)
    return url
  }
  release(url: string) {
    if (this.liveUrls.delete(url)) URL.revokeObjectURL(url)
  }
  /** Number of object URLs currently alive (for tests / leak checks). */
  get liveCount() { return this.liveUrls.size }

  /** Warm the cache when the browser is idle (skipped on data-saver). */
  prefetch(srcs: string[]) {
    const conn = (navigator as Navigator & { connection?: { saveData?: boolean } }).connection
    if (conn?.saveData) return
    const run = () => srcs.forEach(s => { this.load(s).catch(() => {}) })
    if ('requestIdleCallback' in window) requestIdleCallback(run, { timeout: 4000 })
    else setTimeout(run, 1500)
  }

  // ── Reactions ──
  /** Milliseconds until another reaction may be sent (0 = now). */
  cooldownLeft(now = Date.now()) {
    this.sent = this.sent.filter(t => now - t < this.cooldown.windowMs)
    const last = this.sent[this.sent.length - 1]
    const gap = last ? last + this.cooldown.gapMs - now : 0
    const burst = this.sent.length >= this.cooldown.burst ? this.sent[0] + this.cooldown.windowMs - now : 0
    return Math.max(0, gap, burst)
  }
  markSent(id: string, now = Date.now()) {
    this.sent.push(now)
    const recent = [id, ...this.recent().filter(r => r !== id)].slice(0, 8)
    try { localStorage.setItem(RECENT_KEY, JSON.stringify(recent)) } catch { /* private mode */ }
  }
  recent(): string[] {
    return storedStrings(RECENT_KEY)
  }

  // ── Achievements ──
  hasSeen(key: string) { return this.seen().includes(key) }
  markSeen(key: string) {
    const seen = this.seen()
    if (seen.includes(key)) return
    try { localStorage.setItem(SEEN_KEY, JSON.stringify([...seen, key].slice(-200))) } catch { /* private mode */ }
  }
  private seen(): string[] {
    return storedStrings(SEEN_KEY)
  }
}

/** A string list saved in localStorage; [] if it's missing, unreadable or not a list of strings. */
function storedStrings(key: string): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(key) ?? '[]')
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []
  } catch { return [] }
}

export const stickers = new StickerManager()

/** Reduced motion / hidden page / low-end flags; re-renders only when one of them changes. */
export function useStickerEnv() {
  return useSyncExternalStore(stickers.subscribe, stickers.getEnv)
}

// Test hook (dev only): lets the Playwright checks verify no object URLs leak.
if (import.meta.env.DEV) (window as unknown as { __stickers: StickerManager }).__stickers = stickers
