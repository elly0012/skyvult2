/**
 * SoundManager: all audio goes through here (Web Audio API, no dependencies).
 *
 *   master ─┬─ sfx            taps, picks, results, coins
 *           ├─ notifications  new messages, notices
 *           ├─ stickers       sticker / character reactions
 *           └─ music          Night Glide loop (independent of the master "Sound" switch)
 *
 * Rules it enforces:
 *  - On by default, but nothing sounds (or downloads) until the player's first tap or key press:
 *    browsers block audio before a user gesture (iOS / Android autoplay policy).
 *  - A sound that isn't decoded yet is skipped, never played late (slow connections).
 *  - The same sound can't stack (per-sound gap), and at most MAX_VOICES play at once.
 *  - Hidden tab: the whole context suspends (music pauses); it resumes when visible.
 *  - Music plays only on the game screen (setInGame): it fades out on other pages and back in on Play.
 *  - Missing / undecodable files are remembered as failed and ignored: never a crash.
 *  - Lazily loaded sounds are released after a few minutes unused.
 */

export type Bus = 'sfx' | 'notifications' | 'stickers' | 'music'

const BASE = '/sorofam/sounds/'
const MAX_VOICES = 6
const IDLE_RELEASE_MS = 3 * 60_000
const STORE_KEY = 'sorofam.sound.v1'
/** Background track: OGG where the browser can play it, MP3 otherwise. Fetched only when music is turned on. */
const MUSIC = 'music:night-glide'
const MUSIC_URL = `${import.meta.env.BASE_URL}audio/Skyvult-Night-Glide`
const MUSIC_FADE = 1.5
/**
 * Loudness. The supplied files sit around -19..-22 LUFS with peaks near -8 dB; phone speakers need
 * roughly -14 LUFS. So the whole mix is lifted by OUTPUT_BOOST and a limiter catches peaks and stacked
 * sounds. Sliders are perceptual (gain = value^0.5): 15% music is soft but audible, not near-silent.
 */
const OUTPUT_BOOST = 2.5 // +8 dB
const perceived = (v: number) => Math.sqrt(Math.max(0, Math.min(1, v)))

interface SoundDef { file: string; bus: Bus; essential?: boolean; gain?: number; gapMs?: number; /** lower the music while it plays */ duck?: boolean }

/** Every app sound, matched to its action. Files are the supplied MP3s (WAV fallback). */
export const SOUNDS = {
  tap: { file: 'tap', bus: 'sfx', essential: true, gain: 0.5, gapMs: 60 },
  back: { file: 'back', bus: 'sfx', essential: true, gain: 0.5 },
  pass: { file: 'pass', bus: 'sfx', essential: true },
  soro: { file: 'soro', bus: 'sfx', essential: true },
  fam: { file: 'fam', bus: 'sfx', essential: true },
  lock: { file: 'lock-in', bus: 'sfx', essential: true },
  reveal: { file: 'reveal', bus: 'sfx', essential: true, gain: 0.8, duck: true },
  correct: { file: 'correct', bus: 'sfx', essential: true, duck: true },
  incorrect: { file: 'miss', bus: 'sfx', essential: true, gain: 0.8, duck: true },
  cancelled: { file: 'refund', bus: 'sfx', essential: true, duck: true },
  coin: { file: 'spark-spin', bus: 'sfx', essential: true, gain: 0.7, gapMs: 400 },
  achievement: { file: 'first-pick', bus: 'sfx', duck: true },
  champion: { file: 'champion', bus: 'sfx', duck: true },
  invite: { file: 'invite', bus: 'sfx' },
  host: { file: 'host', bus: 'sfx' },
  message: { file: 'room-chat', bus: 'notifications', gapMs: 1500 },
  notice: { file: 'notice', bus: 'notifications', gapMs: 3000 },
} satisfies Record<string, SoundDef>

export type SoundId = keyof typeof SOUNDS
const DEFS: Record<SoundId, SoundDef> = SOUNDS
const ESSENTIAL = (Object.keys(DEFS) as SoundId[]).filter(k => DEFS[k].essential)

export interface BusSetting { on: boolean; volume: number }
export interface SoundSettings {
  /** Sound-effects switch. On for first-time users (audible only after their first tap). */
  enabled: boolean
  /** "Mute all": silences everything without losing the other choices. */
  muted: boolean
  master: number
  sfx: BusSetting
  notifications: BusSetting
  stickers: BusSetting
  music: BusSetting
}

const DEFAULTS: SoundSettings = {
  enabled: true,
  muted: false,
  master: 1,
  sfx: { on: true, volume: 0.7 },
  notifications: { on: true, volume: 0.6 },
  stickers: { on: true, volume: 0.6 },
  music: { on: true, volume: 0.15 },
}

export interface SoundState {
  settings: SoundSettings
  /** True once the AudioContext exists and is running. */
  ready: boolean
  musicPlaying: boolean
}

type Ctx = AudioContext
const AudioCtor: (typeof AudioContext) | undefined =
  typeof window !== 'undefined' ? (window.AudioContext ?? (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext) : undefined

class SoundManager {
  /** False in browsers without Web Audio (rare): sound settings say so and everything stays silent. */
  readonly supported = !!AudioCtor

  private ctx: Ctx | null = null
  private masterGain: GainNode | null = null
  private buses = new Map<Bus, GainNode>()
  private buffers = new Map<string, AudioBuffer>()
  private loading = new Map<string, Promise<AudioBuffer | null>>()
  private failed = new Set<string>()
  private lastUsed = new Map<string, number>()
  private lastPlayed = new Map<string, number>()
  private voices: { key: string; src: AudioBufferSourceNode; at: number }[] = []
  private music: { src: AudioBufferSourceNode; gain: GainNode } | null = null
  private wantMusic = false
  /** Music only plays on the game screen (Play); App says when that's open. */
  private inGame = false
  /** Loop window of the music buffer, from seamless(). */
  private loopPoints: [number, number] | null = null
  private state: SoundState
  private listeners = new Set<() => void>()
  /** Last few sounds actually started (for the sound lab and tests). */
  private log: { key: string; at: number }[] = []

  constructor() {
    this.state = { settings: this.load(), ready: false, musicPlaying: false }
    if (typeof document === 'undefined') return
    document.addEventListener('visibilitychange', this.onVisibility)
    // Returning players who turned sound on start on their first deliberate interaction.
    this.armUnlock()
    setInterval(this.sweep, 60_000)
  }

  // ── Store (for useSound) ──
  getState = () => this.state
  subscribe = (fn: () => void) => { this.listeners.add(fn); return () => { this.listeners.delete(fn) } }
  private emit(patch: Partial<SoundState>) {
    this.state = { ...this.state, ...patch }
    this.listeners.forEach(l => l())
  }

  private load(): SoundSettings {
    try {
      const s: unknown = JSON.parse(localStorage.getItem(STORE_KEY) ?? 'null')
      // Only a saved object is merged; anything else (damaged storage) falls back to the defaults.
      return s && typeof s === 'object' && !Array.isArray(s) ? { ...DEFAULTS, ...(s as Partial<SoundSettings>) } : DEFAULTS
    } catch { return DEFAULTS }
  }
  private save(settings: SoundSettings) {
    try { localStorage.setItem(STORE_KEY, JSON.stringify(settings)) } catch { /* private mode */ }
    this.emit({ settings })
    this.applyGains()
  }

  // ── Unlock (must run inside a user gesture) ──
  // Every deliberate interaction re-checks: iOS can interrupt a running context (calls, other apps),
  // and it may only be resumed from inside a gesture. Cheap when already running.
  private armUnlock() {
    const go = () => { if (this.wantsAudio() && !document.hidden && this.ctx?.state !== 'running') void this.init() }
    // Only these count as a user gesture for audio on phones. `pointerdown` from a finger does NOT
    // (Chrome Android and iOS Safari both wait for the touch to end), so unlocking there silently fails.
    for (const e of ['click', 'touchend', 'pointerup', 'keydown']) addEventListener(e, go, { capture: true, passive: true })
  }

  /** Anything audible is switched on: sound effects or music, and not muted. */
  private wantsAudio() {
    const s = this.state.settings
    return !s.muted && (s.enabled || s.music.on)
  }

  /**
   * Create / resume the AudioContext. Call from a click, touchend or key handler. Safe to call repeatedly:
   * every call resumes synchronously inside its own gesture (an earlier attempt that the browser
   * didn't allow must never block a later, allowed one).
   */
  init(): Promise<void> {
    if (!AudioCtor) return Promise.resolve()
    try {
      if (!this.ctx) {
        const ctx = (this.ctx = new AudioCtor({ latencyHint: 'interactive' }))
        this.masterGain = ctx.createGain()
        // Brick-wall-ish limiter after the boost: loud enough on phones, never clipping.
        const limiter = ctx.createDynamicsCompressor()
        limiter.threshold.value = -2
        limiter.knee.value = 0
        limiter.ratio.value = 20
        limiter.attack.value = 0.002
        limiter.release.value = 0.15
        this.masterGain.connect(limiter).connect(ctx.destination)
        for (const b of ['sfx', 'notifications', 'stickers', 'music'] as Bus[]) {
          const g = ctx.createGain()
          g.connect(this.masterGain)
          this.buses.set(b, g)
        }
        this.applyGains()
        // Whenever the browser lets audio run (now, or after a later gesture): load and start what's on.
        ctx.onstatechange = () => {
          const running = ctx.state === 'running'
          if (running !== this.state.ready) this.emit({ ready: running })
          if (!running) return
          this.preload(ESSENTIAL)
          if (this.state.settings.music.on && !this.state.settings.muted) void this.playMusic()
        }
      }
      const ctx = this.ctx
      if (ctx.state === 'running') return Promise.resolve()
      if (document.hidden || this.state.settings.muted) return Promise.resolve()
      // iOS Safari: a silent buffer started inside the gesture unlocks output.
      const silent = ctx.createBufferSource()
      silent.buffer = ctx.createBuffer(1, 1, 22050)
      silent.connect(ctx.destination)
      silent.start(0)
      const resumed = ctx.resume()
      // Resolve once it runs; don't wait forever if the browser refused this gesture.
      return Promise.race([resumed, new Promise(r => setTimeout(r, 1500))]).then(() => {
        if (ctx.state === 'running') ctx.onstatechange?.(new Event('statechange'))
      }, () => {})
    } catch {
      return Promise.resolve() // audio unavailable on this device: stay silent
    }
  }

  private onVisibility = () => {
    if (!this.ctx) return
    if (document.hidden) { this.ctx.suspend().catch(() => {}); return }
    if (!this.wantsAudio()) return
    this.ctx.resume().catch(() => {})
    // Back from the background: bring the music back in gently instead of mid-phrase at full level.
    const m = this.music
    if (m) {
      const t = this.ctx.currentTime
      m.gain.gain.cancelScheduledValues(t)
      m.gain.gain.setValueAtTime(0, t)
      m.gain.gain.linearRampToValueAtTime(1, t + MUSIC_FADE)
    }
  }

  private applyGains() {
    if (!this.ctx || !this.masterGain) return
    const s = this.state.settings
    const t = this.ctx.currentTime
    const ramp = (g: GainNode, v: number) => { g.gain.cancelScheduledValues(t); g.gain.setTargetAtTime(v, t, 0.03) }
    ramp(this.masterGain, s.muted ? 0 : perceived(s.master) * OUTPUT_BOOST)
    for (const b of ['sfx', 'notifications', 'stickers', 'music'] as Bus[]) {
      ramp(this.buses.get(b)!, s[b].on && (b === 'music' || s.enabled) ? perceived(s[b].volume) : 0)
    }
  }

  // ── Loading ──
  private fetchBuffer(file: string): Promise<AudioBuffer | null> {
    if (this.failed.has(file) || !this.ctx) return Promise.resolve(null)
    const have = this.buffers.get(file)
    if (have) return Promise.resolve(have)
    let p = this.loading.get(file)
    if (p) return p
    const ctx = this.ctx
    const decode = (data: ArrayBuffer) => new Promise<AudioBuffer>((res, rej) => {
      // Callback form for older Safari; promise form everywhere else.
      const r = ctx.decodeAudioData(data, res, rej)
      if (typeof (r as Promise<AudioBuffer> | undefined)?.then === 'function') r.then(res, rej)
    })
    const get = (url: string) => fetch(url).then(r => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(String(r.status))))).then(decode)
    const ogg = typeof Audio !== 'undefined' && !!new Audio().canPlayType('audio/ogg; codecs="vorbis"')
    p = (file === MUSIC
      ? (ogg ? get(`${MUSIC_URL}.ogg`) : Promise.reject(new Error('no ogg'))).catch(() => get(`${MUSIC_URL}.mp3`))
      : get(`${BASE}${file}.mp3`).catch(() => get(`${BASE}wav/${file}.wav`)))
      .then(buf => { if (file === MUSIC) this.loopPoints = seamless(buf); return buf })
      .then(buf => { this.buffers.set(file, buf); this.lastUsed.set(file, Date.now()); return buf })
      .catch(() => { this.failed.add(file); return null })
      .finally(() => this.loading.delete(file))
    this.loading.set(file, p)
    return p
  }

  /** Decode sounds ahead of time (only does work once audio is unlocked). */
  preload(ids: SoundId[]) {
    ids.forEach(id => { void this.fetchBuffer(DEFS[id].file) }) // never rejects
  }

  /** Release lazily-loaded sounds nobody has played for a while. */
  private sweep = () => {
    const essential = new Set(ESSENTIAL.map(k => DEFS[k].file))
    const now = Date.now()
    for (const [file, at] of this.lastUsed) {
      if (essential.has(file) || (file === MUSIC && this.music)) continue
      if (now - at > IDLE_RELEASE_MS) { this.buffers.delete(file); this.lastUsed.delete(file) }
    }
  }

  // ── Playback ──
  private canPlay(bus: Bus) {
    const s = this.state.settings
    return !!this.ctx && this.ctx.state === 'running' && !s.muted && (bus === 'music' ? this.inGame : s.enabled) && s[bus].on && s[bus].volume > 0
  }

  private start(key: string, file: string, bus: Bus, gain = 1, gapMs = 120): AudioBuffer | null {
    if (!this.canPlay(bus)) return null
    const now = performance.now()
    if (now - (this.lastPlayed.get(key) ?? -1e9) < gapMs) return null // no duplicates
    const buf = this.buffers.get(file)
    if (!buf) { void this.fetchBuffer(file); return null } // not ready: skip now, ready next time
    this.lastPlayed.set(key, now)
    this.lastUsed.set(file, Date.now())
    if (this.voices.length >= MAX_VOICES) this.stopVoice(this.voices[0]) // drop the oldest
    const ctx = this.ctx!
    const src = ctx.createBufferSource()
    src.buffer = buf
    const g = ctx.createGain()
    g.gain.value = gain
    src.connect(g).connect(this.buses.get(bus)!)
    const voice = { key, src, at: now }
    this.voices.push(voice)
    this.log.push({ key, at: Math.round(now) })
    if (this.log.length > 40) this.log.shift()
    src.onended = () => { this.voices = this.voices.filter(v => v !== voice); g.disconnect() }
    src.start()
    return buf
  }

  private stopVoice(v: { src: AudioBufferSourceNode }) {
    try { v.src.stop() } catch { /* already stopped */ }
    this.voices = this.voices.filter(x => x !== v)
  }

  play = (id: SoundId) => {
    const d = DEFS[id]
    const buf = this.start(id, d.file, d.bus, d.gain ?? 1, d.gapMs ?? 120)
    if (buf && d.duck) this.duck(buf.duration)
  }

  /** Dip the music under an important sound, then bring it back softly. */
  private duck(seconds: number) {
    const m = this.music
    if (!m || !this.ctx) return
    const g = m.gain.gain
    const t = this.ctx.currentTime
    const hold = t + 0.15 + Math.max(0.3, seconds * 0.8)
    g.cancelScheduledValues(t)
    g.setValueAtTime(g.value, t)
    g.linearRampToValueAtTime(0.35, t + 0.15)
    g.setValueAtTime(0.35, hold)
    g.linearRampToValueAtTime(1, hold + 1.2)
  }

  /** Stop one sound, or everything except music. */
  stop = (id?: string) => { // a SoundId, or any voice key
    this.voices.filter(v => !id || v.key === id || v.key === `sticker:${id}`).forEach(v => this.stopVoice(v))
  }

  /** A sticker's own sound, once per play (never for looping previews); at most every 2 s each. */
  playStickerSound = (stickerId: string) => {
    this.start(`sticker:${stickerId}`, stickerId, 'stickers', 0.9, 2000)
  }

  // ── Music: seamless loop of the lobby track ──
  async playMusic() {
    this.wantMusic = true
    if (this.music || !this.canPlay('music')) return
    const buf = await this.fetchBuffer(MUSIC)
    if (!buf || this.music || !this.wantMusic || !this.canPlay('music')) return
    const ctx = this.ctx!
    const src = ctx.createBufferSource()
    src.buffer = buf
    src.loop = true
    const [a, b] = this.loopPoints ?? [0, buf.duration]
    src.loopStart = a
    src.loopEnd = b
    const gain = ctx.createGain()
    gain.gain.setValueAtTime(0, ctx.currentTime)
    gain.gain.linearRampToValueAtTime(1, ctx.currentTime + MUSIC_FADE) // gentle fade-in
    src.connect(gain).connect(this.buses.get('music')!)
    src.start(0, a)
    this.music = { src, gain }
    this.emit({ musicPlaying: true })
  }

  /**
   * The game screen opened or closed. Music fades in on it and out everywhere else; the
   * Music on/off setting is the player's preference and stays as it is.
   */
  setInGame(on: boolean) {
    if (this.inGame === on) return
    this.inGame = on
    const s = this.state.settings
    if (!on) {
      this.stopMusic(true)
      if (!s.enabled) setTimeout(() => { if (!this.inGame) this.ctx?.suspend().catch(() => {}) }, MUSIC_FADE * 1000 + 200)
      return
    }
    if (!s.music.on || s.muted || !this.ctx || document.hidden) return
    // Audio was unlocked earlier in this visit, so it can resume without a new tap.
    if (this.ctx.state === 'running') void this.playMusic()
    else this.ctx.resume().catch(() => {}) // onstatechange starts the music
  }

  /** Fade the music out. `keep` holds on to the decoded track for a quick return to the game. */
  stopMusic(keep = false) {
    this.wantMusic = false
    const m = this.music
    if (!m || !this.ctx) return
    this.music = null
    const t = this.ctx.currentTime
    m.gain.gain.cancelScheduledValues(t)
    m.gain.gain.setValueAtTime(m.gain.gain.value, t)
    m.gain.gain.linearRampToValueAtTime(0, t + MUSIC_FADE)
    m.src.stop(t + MUSIC_FADE + 0.05)
    m.src.onended = () => { m.gain.disconnect(); if (!this.music && !keep) { this.buffers.delete(MUSIC); this.lastUsed.delete(MUSIC) } }
    this.emit({ musicPlaying: false })
  }

  // ── Settings ──
  /** Master switch. Turning it on counts as the deliberate gesture that starts audio. */
  setEnabled(on: boolean) {
    this.save({ ...this.state.settings, enabled: on, muted: on ? false : this.state.settings.muted })
    if (on) void this.init().then(() => this.play('tap')) // init never rejects
    else {
      this.stop() // music is separate: it keeps playing if it's on
      if (!this.state.settings.music.on) this.ctx?.suspend().catch(() => {})
    }
  }
  mute() {
    this.save({ ...this.state.settings, muted: true })
    this.stop()
    this.ctx?.suspend().catch(() => {}) // silent and idle, music keeps its place
  }
  unmute() { this.save({ ...this.state.settings, muted: false }); void this.init() }

  /** Header music button. Turning music on also lifts "Mute all": the player clearly wants to hear it. */
  toggleMusic() {
    const s = this.state.settings
    if (s.music.on) { this.setBus('music', { on: false }); return }
    if (s.muted) this.save({ ...s, muted: false })
    this.setBus('music', { on: true })
  }

  setBus(bus: Bus, patch: Partial<BusSetting>) {
    const settings = { ...this.state.settings, [bus]: { ...this.state.settings[bus], ...patch } }
    this.save(settings)
    if (bus === 'music') {
      if (settings.music.on) void this.init().then(() => this.playMusic())
      else {
        this.stopMusic()
        if (!settings.enabled) setTimeout(() => { if (!this.wantsAudio()) this.ctx?.suspend().catch(() => {}) }, MUSIC_FADE * 1000 + 200)
      }
    }
  }
  /** setVolume('master' | bus, 0..1) */
  setVolume(target: Bus | 'master', volume: number) {
    const v = Math.min(1, Math.max(0, volume))
    if (target === 'master') this.save({ ...this.state.settings, master: v })
    else this.setBus(target, { volume: v })
  }

  /** Diagnostics for the sound lab. */
  stats() {
    return {
      context: this.ctx?.state ?? 'none',
      decoded: [...this.buffers.keys()],
      failed: [...this.failed],
      voices: this.voices.length,
      music: !!this.music,
      log: this.log.slice(),
    }
  }
}

/**
 * Make the track loop without a seam, without copying it (the decoded track is ~37 MB):
 * trim encoder silence, then mix the last LOOP_XFADE seconds into the start, in place, with an
 * equal-power crossfade. Returns the loop window [start, end] in seconds for loopStart / loopEnd.
 */
const LOOP_XFADE = 0.75
function seamless(buf: AudioBuffer): [number, number] {
  const sr = buf.sampleRate
  const d0 = buf.getChannelData(0)
  const limit = Math.min(d0.length, Math.floor(sr * 0.25))
  let a = 0
  while (a < limit && Math.abs(d0[a]) < 1e-4) a++
  let b = d0.length
  while (b > d0.length - limit && Math.abs(d0[b - 1]) < 1e-4) b--
  const x = Math.floor(sr * LOOP_XFADE)
  if (b - a <= 3 * x) return [a / sr, b / sr]
  for (let c = 0; c < buf.numberOfChannels; c++) {
    const d = buf.getChannelData(c)
    for (let i = 0; i < x; i++) {
      const t = (i / x) * (Math.PI / 2)
      d[a + i] = d[a + i] * Math.sin(t) + d[b - x + i] * Math.cos(t)
    }
  }
  return [a / sr, (b - x) / sr]
}

/** One manager per page, even if this module is evaluated twice (hot reload). */
const g = globalThis as unknown as { __sorofamSound?: SoundManager }
export const sound = (g.__sorofamSound ??= new SoundManager())

if (import.meta.env.DEV) (window as unknown as { __sound: SoundManager }).__sound = sound
