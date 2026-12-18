// In-browser stand-in for the backend: auth, rounds, wallet, shop, referral, leaderboard,
// tournaments, team chat and admin. Same GameApi contract as the HTTP client.
// Mock only: passwords are checked for length and never stored; anyone can sign in.
import type { RoundLogEntry, Missions, League, SystemHealth,
  AdminInsights, AdminPlayer, ChatMessage, CommunityEvent, CommunityMessage, GameApi, HistoryEntry, InvestorLead, LeaderboardEntry, LedgerEntry, NewTournament,
  Pick, PlayerActivity, Room, RoomReaction, RoundState, ShopItem, Tick, Tournament, User,
} from './types'
import { isStickerId } from '../stickers/catalog'
import { FULL_SET_BADGE, MISSION_XP, MISSIONS_BADGE, MISSIONS_BADGE_DAYS, missionDay, missionsFor, towardFar, type CallInfo } from '../game/missions'
import { LEAGUE_MIN_CALLS, LEAGUE_SIZE, LEAGUE_TIERS, leagueWeek, leagueWeekStart, rankLeague } from '../game/league'
import { STREAK_BADGES, XP_DAILY_CAP, XP_PER_CALL, XP_PER_WIN, levelOf, xpState } from '../game/xp'
import type { NotificationPrefs, NotifyChannel, NotifyTopic, OutboxItem } from './types'
import { renderEmail, renderSms, TEMPLATES, type TemplateData, type TemplateId } from '../notifications/templates'

const TICK_MS = 400
const OPEN_MS = 10_000
const LOCKED_MS = 12_000
const SETTLED_MS = 4_000
const MAX_TICKS = 90
const STORE_KEY = 'sorofam.mock.v5'
const HOUR = 3_600_000
const MIDDLE = 100
const DAY = 24 * HOUR

export const RULES = {
  startingPoints: 100,
  dailyPoints: 20,
  referralReward: 20,   // to the inviter once the friend has played 4 rounds
  friendBonus: 10,      // extra to the friend on sign-up with a code
  qualifyRounds: 4,
}

const rooms: Room[] = [
  { id: 'demo', name: 'Demo Chart', chartName: 'Fictional chart · Demo', stake: 0.6, participants: 18, roundsPerSession: 4 },
  { id: 'calm', name: 'Calm Waters', chartName: 'Fictional chart · Low swing', stake: 1, participants: 9, roundsPerSession: 4 },
  { id: 'storm', name: 'Storm Front', chartName: 'Fictional chart · High swing', stake: 2.5, participants: 27, roundsPerSession: 6 },
  { id: 'cup', name: 'Cup Arena', chartName: 'Fictional chart · Tournament', stake: 1, participants: 32, roundsPerSession: 8 },
]
const volatility: Record<string, number> = { demo: 0.35, calm: 0.15, storm: 0.8, cup: 0.45 }

const shop: Omit<ShopItem, 'owned' | 'equipped'>[] = [
  { id: 'avatars-cat', kind: 'avatar', name: 'Cat', asset: 'avatars-cat', price: 0 },
  { id: 'avatars-owl', kind: 'avatar', name: 'Owl', asset: 'avatars-owl', price: 0 },
  { id: 'avatars-fox', kind: 'avatar', name: 'Fox', asset: 'avatars-fox', price: 25 },
  { id: 'avatars-frog', kind: 'avatar', name: 'Frog', asset: 'avatars-frog', price: 40 },
  { id: 'avatars-lion', kind: 'avatar', name: 'Lion', asset: 'avatars-lion', price: 60 },
  { id: 'avatars-elephant', kind: 'avatar', name: 'Elephant', asset: 'avatars-elephant', price: 100 },
]

type Saved = {
  user: User | null
  signedIn: boolean
  history: HistoryEntry[]
  ledger: LedgerEntry[]
  dailyAvailableAt: number
  owned: string[]
  joined: string[]
  messages: ChatMessage[]
  paused: string[]
  extraTournaments: Omit<Tournament, 'joined' | 'status'>[]
  botPoints: Record<string, number>
  botStatus: Record<string, AdminPlayer['status']>
  leads: InvestorLead[]
  notify: Omit<NotificationPrefs, 'email'>
  outbox: OutboxItem[]
  phoneCheck: { code: string; expires: number; tries: number; lastSent: number; day: string; sentToday: number } | null
  xpDay: number
  xpToday: number
  /** Mission progress for `missionDay`, and how many days had all three done. */
  missions: { day: number; progress: Record<string, number>; fullDays: number }
}

const fresh = (): Saved => ({
  user: null,
  signedIn: false,
  history: [],
  ledger: [],
  dailyAvailableAt: 0,
  owned: ['avatars-cat', 'avatars-owl'],
  joined: [],
  messages: [
    { id: 'w1', threadId: 'me', author: 'team', text: 'Hi! Tell us what you think of Skyvult — we read everything.', at: Date.now() - 2 * HOUR },
    { id: 'o1', threadId: 't-mika', author: 'player', text: 'Can we get a darker theme for night play?', at: Date.now() - 40 * 60_000 },
    { id: 'o2', threadId: 't-juno', author: 'player', text: 'Storm Front is too wild lol', at: Date.now() - 12 * 60_000 },
    { id: 'o3', threadId: 't-juno', author: 'team', text: 'That is the point! Try Calm Waters to warm up.', at: Date.now() - 10 * 60_000 },
    { id: 'o4', threadId: 't-juno', author: 'player', text: 'ok fair', at: Date.now() - 9 * 60_000 },
  ],
  paused: [],
  extraTournaments: [],
  botPoints: {},
  botStatus: {},
  leads: [],
  notify: defaultNotify(),
  outbox: [],
  phoneCheck: null,
  xpDay: 0,
  xpToday: 0,
  missions: { day: 0, progress: {}, fullDays: 0 },
})

/** Email on for things players asked for; SMS and news are opt-in. */
function defaultNotify(): Saved['notify'] {
  const both = (email: boolean) => ({ email, sms: false })
  return { phone: null, phonePending: null, topics: { team: both(true), tournaments: both(true), daily: both(false), invites: both(true), news: both(false) } }
}

const saved: Saved = { ...fresh(), ...load() }
// Demo accounts saved before XP existed start at level 1.
if (saved.user && !saved.user.xp) saved.user.xp = xpState(0, 0, 0)
saved.missions ??= { day: 0, progress: {}, fullDays: 0 }
/** Whether the demo player's pick this round was toward the middle while the chart was far. */
let myTowardFar = false
const threadNames: Record<string, string> = { 't-mika': 'Mika', 't-juno': 'Juno' }

function load(): Partial<Saved> | null {
  // Rebrand: saved demo messages written before the switch say "SoroFam team" / "SoroFam".
  try { return JSON.parse((localStorage.getItem(STORE_KEY) ?? 'null').replace(/SoroFam team/g, 'Skyvult team').replace(/of SoroFam —/g, 'of Skyvult —')) as Partial<Saved> | null } catch { return null }
}
function save() { localStorage.setItem(STORE_KEY, JSON.stringify(saved)) }

const last = <T,>(a: T[]): T | undefined => a[a.length - 1]
const round2 = (n: number) => Math.round(n * 100) / 100
let seq = 0
const uid = (p: string) => `${p}${Date.now().toString(36)}${(++seq).toString(36)}`

function me(): User {
  if (!saved.user || !saved.signedIn) throw new Error('Please sign in')
  return saved.user
}

/** Every balance change goes through here so the ledger always adds up. */
function credit(amount: number, kind: LedgerEntry['kind'], label: string) {
  const u = me()
  u.points = round2(u.points + amount)
  saved.ledger.unshift({ id: uid('l'), at: Date.now(), kind, label, amount: round2(amount), balance: u.points })
  saved.ledger = saved.ledger.slice(0, 300)
}

// ── Rounds ────────────────────────────────────────────────────────────────

interface Sim {
  room: Room
  value: number
  ticks: Tick[]
  state: RoundState
  bots: { up: number; down: number }
  /** Settled rounds, newest first (demo keeps 50). */
  log: RoundLogEntry[]
  listeners: Set<(s: RoundState) => void>
}

const sims = new Map<string, Sim>()
const meListeners = new Set<(u: User) => void>()
const chatListeners = new Set<(m: ChatMessage) => void>()
const reactionListeners = new Map<string, Set<(r: RoomReaction) => void>>()
const reactionLog: number[] = [] // the player's own send times, for the server-side rate limit

// ── Community chat ──
// Not persisted: the room has a short memory, like a live lobby.
type CommunityRow = Omit<CommunityMessage, 'mine'>
const communityListeners = new Set<(e: CommunityEvent) => void>()
const communityLog: number[] = []
const COMMUNITY_MAX = 200
const LINK = /(https?:\/\/|www\.|\b[a-z0-9-]+\.(com|net|org|io|xyz|app|gg|ly|co)\b)/i
const botLines = [
  'Calm Waters is so chill today', 'who else went up on that last one?', 'down gang 📉', 'that reveal though 😅',
  'gg everyone', 'Hourly Sprint starts soon, join!', 'my streak is at 4 lol', 'anyone tried Storm Front? wild',
  'Pass is underrated tbh', 'just got the First pick badge 🎉', 'lol I called it', 'nice one Pip',
  'the owl sticker is my fav', 'morning all ☀️', 'that chart did a full U-turn', 'ok one more round then sleep',
]
const community: CommunityRow[] = (() => {
  const now = Date.now()
  return botLines.slice(0, 9).map((text, i) => {
    const name = ['Mochi', 'Pip', 'Juno', 'Kiwi', 'Bao', 'Lumi', 'Tofu', 'Miso', 'Nori'][i]
    return { id: `c0${i}`, from: { id: name.toLowerCase(), name, avatar: '', team: false }, text, at: now - (9 - i) * 3 * 60_000 }
  })
})()
community.splice(4, 0, { id: 'c-team', from: { id: 'team', name: 'Skyvult team', avatar: '', team: true }, text: 'Welcome to the community chat! Be kind, no links, and never share passwords or personal info.', at: Date.now() - 16 * 60_000 })
const asSeen = (m: CommunityRow): CommunityMessage => ({ ...clone(m), mine: !!saved.user && m.from.id === saved.user.id })
function emitCommunity(e: CommunityEvent) { communityListeners.forEach(l => l(e)) }
function pushCommunity(m: CommunityRow) {
  community.push(m)
  if (community.length > COMMUNITY_MAX) community.shift()
  emitCommunity({ type: 'message', message: asSeen(m) })
}
// Other players chat now and then while someone is watching.
setInterval(() => {
  if (!communityListeners.size || Math.random() > 0.35) return
  const name = botNames[Math.floor(Math.random() * botNames.length)]
  pushCommunity({ id: uid('c'), from: { id: name.toLowerCase(), name, avatar: '', team: false }, text: botLines[Math.floor(Math.random() * botLines.length)], at: Date.now() })
}, 6000)

function emitReaction(r: RoomReaction) {
  reactionListeners.get(r.roomId)?.forEach(l => l(r))
}

/** Other players react now and then, and more often right after a reveal. */
function botReact(sim: Sim, pool: string[]) {
  if (!reactionListeners.get(sim.room.id)?.size) return
  const name = botNames[Math.floor(Math.random() * botNames.length)]
  emitReaction({
    id: uid('r'), roomId: sim.room.id, stickerId: pool[Math.floor(Math.random() * pool.length)],
    from: { id: name.toLowerCase(), name, avatar: '' }, at: Date.now(), mine: false,
  })
}

function newRound(sim: Sim, index: number, now: number): RoundState {
  const participants = Math.max(3, sim.room.participants + Math.round((Math.random() - 0.5) * 6))
  sim.bots = { up: 0, down: 0 }
  return {
    roomId: sim.room.id, roundId: uid(`${sim.room.id}-`), roundIndex: index, roundsTotal: sim.room.roundsPerSession,
    phase: 'open', phaseEndsAt: now + OPEN_MS, serverNow: now, openValue: null, lockedAt: null,
    ticks: sim.ticks, participants, pointsAtRisk: 0, up: 0, down: 0, middle: MIDDLE, myPick: null, result: null,
  }
}

function getSim(roomId: string): Sim {
  let sim = sims.get(roomId)
  if (sim) return sim
  const room = rooms.find(r => r.id === roomId)
  if (!room) throw new Error(`Unknown room ${roomId}`)
  const now = Date.now()
  let value = 100
  const ticks: Tick[] = []
  for (let i = MAX_TICKS; i > 0; i--) {
    value = step(value, volatility[roomId])
    ticks.push({ t: now - i * TICK_MS, v: value })
  }
  sim = { room, value, ticks, bots: { up: 0, down: 0 }, log: seedLog(room, value, now), listeners: new Set(), state: null! }
  sim.state = newRound(sim, 1, now)
  sims.set(roomId, sim)
  return sim
}

/** Demo: earlier rounds that ran before this page opened, so the log isn't empty. You took no part in them. */
function seedLog(room: Room, value: number, now: number): RoundLogEntry[] {
  const log: RoundLogEntry[] = []
  let close = value
  const roundMs = OPEN_MS + LOCKED_MS + SETTLED_MS
  for (let i = 0; i < 10; i++) {
    const open = round2(close - (Math.random() - 0.5) * 2 * volatility[room.id] * 4)
    const outcome = close > open ? 'up' : close < open ? 'down' : 'flat'
    const players = Math.max(3, room.participants + Math.round((Math.random() - 0.5) * 6))
    const up = Math.round(players * (0.3 + Math.random() * 0.4))
    log.push({ roundId: uid(`${room.id}-old-`), roundIndex: ((room.roundsPerSession * 10 - i - 1) % room.roundsPerSession) + 1,
      at: now - (i + 1) * roundMs, openValue: open, closeValue: close, outcome, picks: { up, down: players - up }, myPick: null, myDelta: 0 })
    close = round2(open - (Math.random() - 0.5) * 2 * volatility[room.id] * 4)
  }
  return log
}

function step(v: number, vol: number) {
  const drift = (MIDDLE - v) * 0.01 // the pull back toward the middle: the skill players learn
  return round2(Math.max(1, v + drift + (Math.random() - 0.5) * 2 * vol))
}

function settle(sim: Sim, now: number) {
  const s = sim.state
  const open = s.openValue!
  const close = sim.value
  const outcome = close > open ? 'up' : close < open ? 'down' : 'flat'
  const stake = sim.room.stake
  let myDelta = 0
  const signedIn = !!saved.user && saved.signedIn

  if ((s.myPick === 'up' || s.myPick === 'down') && signedIn) {
    if (outcome !== 'flat') {
      const winners = (outcome === 'up' ? sim.bots.up : sim.bots.down) + (s.myPick === outcome ? 1 : 0)
      const losers = (outcome === 'up' ? sim.bots.down : sim.bots.up) + (s.myPick !== outcome ? 1 : 0)
      // Winners split the losers' stakes evenly; losers forfeit their stake.
      myDelta = s.myPick === outcome ? round2((losers * stake) / winners) : -stake
    }
    // The stake was debited at pick time: a win returns stake + winnings, flat returns the stake.
    if (stake + myDelta > 0) {
      credit(stake + myDelta, 'round', myDelta > 0 ? `Won · ${sim.room.name}` : `Stake returned · ${sim.room.name}`)
    }
  }

  if (s.myPick && signedIn) {
    saved.history.unshift({
      roundId: s.roundId, roomName: sim.room.name, at: now, pick: s.myPick,
      outcome, openValue: open, closeValue: close, delta: myDelta,
    })
    saved.history = saved.history.slice(0, 500)
    const u = saved.user!
    if (s.myPick !== 'pass') {
      if (!u.badges.includes('First pick')) u.badges.push('First pick')
      const result = outcome === 'flat' ? 0 : s.myPick === outcome ? 1 : -1
      recordCall(u, result, now)
      const same = s.myPick === 'up' ? sim.bots.up : sim.bots.down
      const other = s.myPick === 'up' ? sim.bots.down : sim.bots.up
      progressMissions(u, { choice: s.myPick, result, minority: same + 1 < other, towardFar: myTowardFar, streak: u.xp.streak }, now)
    } else {
      progressMissions(u, { choice: 'pass', result: 0, minority: false, towardFar: false, streak: u.xp.streak }, now)
    }
    save()
    emitMe()
  }

  sim.state = { ...s, phase: 'settled', phaseEndsAt: now + SETTLED_MS, result: { closeValue: close, outcome, myDelta } }
  const mine = s.myPick === 'up' || s.myPick === 'down' ? 1 : 0
  sim.log.unshift({
    roundId: s.roundId, roundIndex: s.roundIndex, at: now, openValue: open, closeValue: close, outcome,
    picks: { up: sim.bots.up + (s.myPick === 'up' ? mine : 0), down: sim.bots.down + (s.myPick === 'down' ? mine : 0) },
    myPick: signedIn ? s.myPick : null, myDelta: signedIn ? myDelta : 0,
  })
  sim.log.length = Math.min(sim.log.length, 50)
  if (Math.random() < 0.6) setTimeout(() => botReact(sim, outcome === 'flat' ? ['owl-wow', 'refund'] : ['correct', 'frog-laugh', 'owl-wow', 'champion', 'miss']), 900)
}

/** Same rules as the server (store/xp.go): XP per call, a bonus when right, a daily cap; streak badges. */
function recordCall(u: User, result: number, now: number) {
  const day = Math.floor(now / 86_400_000)
  if (saved.xpDay !== day) { saved.xpDay = day; saved.xpToday = 0 }
  const gain = Math.max(0, Math.min(XP_PER_CALL + (result > 0 ? XP_PER_WIN : 0), XP_DAILY_CAP - saved.xpToday))
  saved.xpToday += gain
  const streak = result > 0 ? u.xp.streak + 1 : result < 0 ? 0 : u.xp.streak
  u.xp = xpState(u.xp.total + gain, streak, Math.max(u.xp.bestStreak, streak))
  const badge = STREAK_BADGES.find(b => b.n === streak)
  if (badge && !u.badges.includes(badge.title)) u.badges.push(badge.title)
}

/** Same rules as the server (store/missions.go). */
function progressMissions(u: User, c: CallInfo, now: number) {
  const day = missionDay(now)
  const m = saved.missions
  if (m.day !== day) { m.day = day; m.progress = {} }
  const list = missionsFor(day)
  let finished = false
  for (const def of list) {
    const p = m.progress[def.id] ?? 0
    if (p >= def.goal || !def.count(c)) continue
    m.progress[def.id] = p + 1
    if (p + 1 >= def.goal) {
      u.xp = xpState(u.xp.total + MISSION_XP, u.xp.streak, u.xp.bestStreak)
      finished = true
    }
  }
  if (!finished || !list.every(d => (m.progress[d.id] ?? 0) >= d.goal)) return
  m.fullDays++
  if (!u.badges.includes(FULL_SET_BADGE)) u.badges.push(FULL_SET_BADGE)
  if (m.fullDays >= MISSIONS_BADGE_DAYS && !u.badges.includes(MISSIONS_BADGE)) u.badges.push(MISSIONS_BADGE)
}

function tick() {
  const now = Date.now()
  for (const sim of sims.values()) {
    sim.value = step(sim.value, volatility[sim.room.id])
    sim.ticks = [...sim.ticks, { t: now, v: sim.value }].slice(-MAX_TICKS)
    const s = { ...sim.state, ticks: sim.ticks, serverNow: now }
    sim.state = s

    if (s.phase === 'open') {
      if (Math.random() < 0.35 && sim.bots.up + sim.bots.down < s.participants - 1) {
        // Demo players lean toward the middle, as real ones do once they've read the tip.
        const toward = sim.value > MIDDLE ? 'down' : 'up'
        const pick = Math.random() < 0.62 ? toward : toward === 'up' ? 'down' : 'up'
        sim.bots[pick]++
      }
      const mine = s.myPick === 'up' || s.myPick === 'down' ? 1 : 0
      sim.state = {
        ...s, pointsAtRisk: round2((sim.bots.up + sim.bots.down + mine) * sim.room.stake),
        up: sim.bots.up + (s.myPick === 'up' ? 1 : 0), down: sim.bots.down + (s.myPick === 'down' ? 1 : 0),
      }
      if (Math.random() < 0.01) botReact(sim, ['soro', 'fam', 'fox-wink', 'sky-scout'])
      if (now >= s.phaseEndsAt) {
        sim.state = { ...sim.state, phase: 'locked', phaseEndsAt: now + LOCKED_MS, openValue: sim.value, lockedAt: now }
      }
    } else if (s.phase === 'locked' && now >= s.phaseEndsAt) {
      settle(sim, now)
    } else if (s.phase === 'settled' && now >= s.phaseEndsAt && !saved.paused.includes(sim.room.id)) {
      const next = s.roundIndex >= s.roundsTotal ? 1 : s.roundIndex + 1
      sim.state = newRound(sim, next, now)
    }
    sim.listeners.forEach(l => l(sim.state))
  }
}

setInterval(tick, TICK_MS)

// ── Leaderboard & tournaments ─────────────────────────────────────────────

const botNames = ['Mochi', 'Pip', 'Juno', 'Kiwi', 'Bao', 'Lumi', 'Tofu', 'Miso', 'Nori', 'Yuzu', 'Pebble', 'Mika', 'Sprout', 'Dumpling']

// Deterministic per (name, salt) so the board doesn't reshuffle on every visit.
function seeded(name: string, salt: string) {
  let h = 2166136261
  for (const c of name + salt) h = Math.imul(h ^ c.charCodeAt(0), 16777619)
  return ((h >>> 0) % 10_000) / 10_000
}

function myStats(entries: HistoryEntry[]) {
  const played = entries.filter(h => h.pick !== 'pass')
  return {
    score: round2(played.reduce((s, h) => s + h.delta, 0)),
    rounds: played.length,
    winRate: played.length ? played.filter(h => h.delta > 0).length / played.length : 0,
  }
}

/** Demo players' home countries (fictional players, stable per name). */
const COUNTRIES = ['GH', 'NG', 'KE', 'ZA', 'GB', 'US', 'CA', 'DE', 'FR', 'BR', 'IN', 'JP', 'CI', 'SN', 'EG', 'AU']
const countryOf = (name: string) => COUNTRIES[Math.floor(seeded(name, 'country') * COUNTRIES.length)]
/** Demo only: guess the player's country from the browser language (e.g. en-GH). A real backend stores their choice. */
const myCountry = () => (typeof navigator !== 'undefined' ? /-([A-Z]{2})$/.exec(navigator.language)?.[1] : undefined)

function board(salt: string, scale: number, mine: ReturnType<typeof myStats> | null, count = botNames.length) {
  const rows: Omit<LeaderboardEntry, 'rank'>[] = botNames.slice(0, count)
    .filter(name => saved.botStatus[name.toLowerCase()] !== 'suspended')
    .map(name => {
      const r = seeded(name, salt)
      const rounds = Math.round(5 + r * 60 * scale)
      return { userId: name.toLowerCase(), name, score: round2((r - 0.35) * 40 * scale), winRate: 0.4 + r * 0.25, rounds, isMe: false, country: countryOf(name) }
    })
  if (mine && saved.user) rows.push({ userId: saved.user.id, name: saved.user.name, ...mine, isMe: true, country: myCountry() })
  return rows.sort((a, b) => b.score - a.score).map((r, i) => ({ ...r, rank: i + 1 }))
}

const tourneyStart = Math.floor(Date.now() / HOUR) * HOUR
const baseTournaments: Omit<Tournament, 'joined' | 'status'>[] = [
  {
    id: 'sprint', name: 'Hourly Sprint', roomId: 'cup',
    description: 'Best net score in Cup Arena this hour wins. Free to enter.',
    startsAt: tourneyStart, endsAt: tourneyStart + HOUR, players: 23, maxPlayers: 64,
    prizes: ['Sprint Champ', 'Sprint Silver', 'Sprint Bronze'],
  },
  {
    id: 'winter', name: 'Winter Cup', roomId: 'cup',
    description: 'A cosy three-hour cup. Badges for the top three.',
    startsAt: tourneyStart + 5 * HOUR, endsAt: tourneyStart + 8 * HOUR, players: 41, maxPlayers: 128,
    prizes: ['Winter Cup · 1st', 'Winter Cup · 2nd', 'Winter Cup · 3rd'],
  },
  {
    id: 'rookie', name: 'Rookie Cup', roomId: 'cup',
    description: 'For new players. See you next week!',
    startsAt: tourneyStart - 30 * HOUR, endsAt: tourneyStart - 27 * HOUR, players: 32, maxPlayers: 32,
    prizes: ['Rookie Cup · 1st', 'Rookie Cup · 2nd', 'Rookie Cup · 3rd'],
  },
]
const allTournaments = () => [...saved.extraTournaments, ...baseTournaments]
const statusOf = (t: { startsAt: number; endsAt: number }): Tournament['status'] => {
  const now = Date.now()
  return now < t.startsAt ? 'upcoming' : now < t.endsAt ? 'live' : 'finished'
}

// ── Chat ──────────────────────────────────────────────────────────────────

function addMessage(threadId: string, author: ChatMessage['author'], text: string) {
  const clean = text.trim().slice(0, 500)
  if (!clean) throw new Error('Message is empty')
  const m: ChatMessage = { id: uid('m'), threadId, author, text: clean, at: Date.now() }
  saved.messages.push(m)
  save()
  // A player hears only their own thread; an admin hears all of them.
  if (saved.user?.role === 'admin' || threadId === 'me') chatListeners.forEach(l => l(m))
  return m
}

const autoReplies = ['Thanks for sharing! We passed this on to the team.', 'Love this idea — noted.', 'Thanks! We will look into it.']

// ── Helpers ───────────────────────────────────────────────────────────────

function emitMe() { if (saved.user && saved.signedIn) meListeners.forEach(l => l(clone(saved.user!))) }
const delay = <T,>(v: T) => new Promise<T>(r => setTimeout(() => r(v), 140))
const clone = <T,>(v: T): T => JSON.parse(JSON.stringify(v)) as T
const admin = () => { if (me().role !== 'admin') throw new Error('Admins only') }
const validEmail = (e: string) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(e)
const codeFor = (name: string) => `${name.replace(/[^a-z]/gi, '').slice(0, 4).toUpperCase() || 'PLAY'}-${Math.random().toString(36).slice(2, 6).toUpperCase()}`

function wallet() {
  return { balance: me().points, daily: { amount: RULES.dailyPoints, availableAt: saved.dailyAvailableAt }, ledger: clone(saved.ledger) }
}

// ── API ───────────────────────────────────────────────────────────────────

export const mockApi: GameApi = {
  getSession: () => delay(saved.signedIn && saved.user ? clone(saved.user) : null),

  async signUp({ name, email, password, referralCode }) {
    await delay(undefined)
    name = name.trim()
    email = email.trim().toLowerCase()
    if (name.length < 2) throw new Error('Pick a name with at least 2 letters')
    if (!validEmail(email)) throw new Error('That email doesn\'t look right')
    if (password.length < 8) throw new Error('Use at least 8 characters for your password')
    const code = referralCode?.trim().toUpperCase()
    if (code && !/^[A-Z]{1,4}-[A-Z0-9]{4}$/.test(code)) throw new Error('That invite code doesn\'t look right')
    const keep = { messages: saved.messages, leads: saved.leads, paused: saved.paused, extraTournaments: saved.extraTournaments, outbox: saved.outbox }
    Object.assign(saved, fresh(), keep)
    saved.user = {
      id: uid('u'), name, email, points: 0, role: 'player', badges: ['Early bird'],
      avatar: 'avatars-cat', referralCode: codeFor(name), xp: xpState(0, 0, 0),
    }
    saved.signedIn = true
    credit(RULES.startingPoints, 'signup', 'Welcome points')
    if (code) credit(RULES.friendBonus, 'referral', `Invite bonus · ${code}`)
    notify('welcome', { name })
    save()
    emitMe()
    return clone(saved.user)
  },

  async signIn({ email, password }) {
    await delay(undefined)
    email = email.trim().toLowerCase()
    if (!validEmail(email)) throw new Error('That email doesn\'t look right')
    if (password.length < 8) throw new Error('Wrong email or password')
    if (!saved.user || saved.user.email !== email) throw new Error('No account with that email on this device — create one instead')
    saved.signedIn = true
    save()
    emitMe()
    return clone(saved.user)
  },

  async signOut() {
    saved.signedIn = false
    save()
    await delay(undefined)
  },

  async requestPasswordReset(email) {
    if (!validEmail(email.trim())) throw new Error('That email doesn\'t look right')
    // Only a known account gets the email, but the answer is the same either way: never reveal whether an account exists.
    if (saved.user && saved.user.email === email.trim().toLowerCase()) {
      notify('password-reset', { name: saved.user.name, link: `${location.origin}/#/reset`, minutes: 30 }, { userOverride: saved.user })
      save()
    }
    await delay(undefined)
  },

  async confirmPasswordReset(token, password) {
    await delay(undefined)
    if (password.length < 8) throw new Error('Use at least 8 characters for your password')
    if (!token) throw new Error('That reset link has expired or was already used — ask for a new one')
    // The demo keeps no passwords; signing out matches the server (every session ends).
    saved.signedIn = false
    save()
  },

  signInWithGoogle() {
    return Promise.reject(new Error('Google sign-in needs the Skyvult server'))
  },

  async updateProfile({ name }) {
    const u = me()
    if (name !== undefined) {
      if (name.trim().length < 2) throw new Error('Pick a name with at least 2 letters')
      u.name = name.trim().slice(0, 24)
    }
    save()
    emitMe()
    return delay(clone(u))
  },

  getMe: () => delay(clone(me())),
  listRooms: () => delay(clone(rooms.filter(r => !saved.paused.includes(r.id)))),
  getHistory: () => delay(saved.user ? clone(saved.history) : []),
  /** Demo: you and 29 fictional players at Bronze; their calls grow through the week. Nothing closes. */
  async getLeague(): Promise<League> {
    const u = me()
    const now = Date.now()
    const week = leagueWeek(now)
    const start = leagueWeekStart(week)
    const mine = saved.history.filter(h => h.at >= start && h.pick !== 'pass' && h.outcome !== 'flat')
    const tier = 0
    const sofar = Math.min(1, (now - start) / (7 * 86_400_000))
    const names = [...botNames, ...botNames.map(n => `${n} ${n[0]}.`)].slice(0, LEAGUE_SIZE - 1)
    const bots = names.map((name, i) => {
      const calls = Math.round((8 + seeded(name, `lc${week}`) * 120) * sofar)
      const skill = 0.44 + seeded(name, `ls${week}`) * 0.2
      return { userId: `bot-${i}`, name, avatar: '', calls, right: Math.round(calls * skill), joined: start + i, isMe: false }
    }).filter(b => b.calls > 0)
    const joined = mine.length > 0
    const group = joined
      ? [...bots, { userId: u.id, name: u.name, avatar: u.avatar, calls: mine.length, right: mine.filter(h => h.pick === h.outcome).length, joined: mine[mine.length - 1].at, isMe: true }]
      : []
    return delay({
      endsAt: leagueWeekStart(week + 1), tier: LEAGUE_TIERS[tier], tierIndex: tier, tiers: [...LEAGUE_TIERS],
      joined, minCalls: LEAGUE_MIN_CALLS, size: LEAGUE_SIZE, rows: rankLeague(group, tier).map(({ joined: _, ...r }) => r), last: null,
    })
  },
  async getMissions(): Promise<Missions> {
    me()
    const day = missionDay(Date.now())
    const progress = saved.missions.day === day ? saved.missions.progress : {}
    return delay({
      endsAt: (day + 1) * 86_400_000,
      missions: missionsFor(day).map(({ count: _, ...d }) => ({ ...d, progress: progress[d.id] ?? 0, done: (progress[d.id] ?? 0) >= d.goal, xp: MISSION_XP })),
    })
  },
  getRoundLog: (roomId, limit = 10) => delay(clone(getSim(roomId).log.slice(0, Math.min(50, Math.max(1, limit))))),

  async predict(roomId, roundId, pick: Pick) {
    const sim = getSim(roomId)
    const s = sim.state
    const u = me()
    if (saved.paused.includes(roomId)) throw new Error('This room is paused')
    if (s.roundId !== roundId || s.phase !== 'open') throw new Error('Round is no longer open')
    if (s.myPick) throw new Error('You already chose for this round')
    if (pick !== 'pass') {
      if (u.points < sim.room.stake) throw new Error('Not enough points — claim your daily points in the Wallet')
      credit(-sim.room.stake, 'round', `Stake · ${sim.room.name}`)
      save()
      emitMe()
    }
    myTowardFar = towardFar(pick, sim.value, MIDDLE, volatility[roomId])
    sim.state = {
      ...s, myPick: pick, pointsAtRisk: pick === 'pass' ? s.pointsAtRisk : round2(s.pointsAtRisk + sim.room.stake),
      up: s.up + (pick === 'up' ? 1 : 0), down: s.down + (pick === 'down' ? 1 : 0),
    }
    sim.listeners.forEach(l => l(sim.state))
    await delay(undefined)
  },

  subscribeRoom(roomId, onState) {
    const sim = getSim(roomId)
    sim.listeners.add(onState)
    onState(sim.state)
    return () => { sim.listeners.delete(onState) }
  },

  async sendReaction(roomId, stickerId) {
    const u = me()
    getSim(roomId)
    if (!isStickerId(stickerId)) throw new Error('Unknown sticker')
    const now = Date.now()
    while (reactionLog.length && now - reactionLog[0] > 30_000) reactionLog.shift()
    if (reactionLog.length && now - reactionLog[reactionLog.length - 1] < 3000) throw new Error('Easy! One sticker every 3 seconds')
    if (reactionLog.length >= 5) throw new Error('That\'s a lot of stickers — take a short break')
    reactionLog.push(now)
    const r: RoomReaction = { id: uid('r'), roomId, stickerId, from: { id: u.id, name: u.name, avatar: u.avatar }, at: now, mine: true }
    emitReaction(r)
    return delay(r)
  },

  subscribeReactions(roomId, onReaction) {
    let set = reactionListeners.get(roomId)
    if (!set) reactionListeners.set(roomId, (set = new Set()))
    set.add(onReaction)
    return () => { set.delete(onReaction) }
  },

  subscribeMe(onUser) {
    meListeners.add(onUser)
    if (saved.user && saved.signedIn) onUser(clone(saved.user))
    return () => { meListeners.delete(onUser) }
  },

  getLeaderboard(period) {
    const since = period === 'day' ? Date.now() - DAY : period === 'week' ? Date.now() - 7 * DAY : 0
    const scale = period === 'day' ? 0.3 : period === 'week' ? 1 : 3
    return delay(board(period, scale, myStats(saved.history.filter(h => h.at >= since))))
  },

  listTournaments: () => delay(allTournaments().map(t => {
    const joined = saved.joined.includes(t.id)
    return { ...t, status: statusOf(t), joined, players: t.players + (joined ? 1 : 0) }
  })),

  async joinTournament(id) {
    const t = allTournaments().find(t => t.id === id)
    if (!t) throw new Error('Tournament not found')
    if (statusOf(t) === 'finished') throw new Error('This tournament has finished')
    if (t.players >= t.maxPlayers) throw new Error('This tournament is full')
    if (!saved.joined.includes(id)) saved.joined.push(id)
    save()
    await delay(undefined)
  },

  getStandings(id) {
    const t = allTournaments().find(t => t.id === id)
    if (!t) return delay([])
    const room = rooms.find(r => r.id === t.roomId)!
    const mine = saved.joined.includes(id)
      ? myStats(saved.history.filter(h => h.roomName === room.name && h.at >= t.startsAt && h.at < t.endsAt))
      : null
    return delay(board(id, statusOf(t) === 'upcoming' ? 0 : 0.4, mine, 10))
  },

  getMyThread: () => delay(clone(saved.messages.filter(m => m.threadId === 'me'))),

  async sendMessage(text) {
    me()
    const m = addMessage('me', 'player', text)
    // Pretend the team answers a little later (unless we're the admin previewing).
    if (saved.user?.role === 'player') setTimeout(() => addMessage('me', 'team', autoReplies[seq % autoReplies.length]), 2500)
    return delay(clone(m))
  },

  subscribeChat(onMessage) {
    chatListeners.add(onMessage)
    return () => { chatListeners.delete(onMessage) }
  },

  getCommunity: () => delay(community.slice(-80).map(asSeen)),

  async postCommunity(text) {
    const u = me()
    const clean = text.replace(/\s+/g, ' ').trim().slice(0, 280)
    if (!clean) throw new Error('Write something first')
    if (saved.botStatus[u.id] === 'suspended') throw new Error('Your account is suspended')
    if (LINK.test(clean)) throw new Error('Links aren\'t allowed in the community chat')
    const now = Date.now()
    while (communityLog.length && now - communityLog[0] > 60_000) communityLog.shift()
    if (communityLog.length && now - communityLog[communityLog.length - 1] < 2000) throw new Error('Slow down a little — one message every 2 seconds')
    if (communityLog.length >= 8) throw new Error('You\'re sending a lot — take a short break')
    communityLog.push(now)
    const m: CommunityRow = {
      id: uid('c'), text: clean, at: now,
      from: u.role === 'admin' ? { id: 'team', name: 'Skyvult team', avatar: '', team: true } : { id: u.id, name: u.name, avatar: u.avatar, team: false },
    }
    pushCommunity(m)
    return delay({ ...asSeen(m), mine: true })
  },

  async reportCommunity(id) {
    me()
    if (!community.some(m => m.id === id)) throw new Error('That message is gone')
    await delay(undefined)
  },

  subscribeCommunity(onEvent) {
    communityListeners.add(onEvent)
    return () => { communityListeners.delete(onEvent) }
  },

  getWallet: () => delay(wallet()),

  async claimDaily() {
    me()
    if (Date.now() < saved.dailyAvailableAt) throw new Error('Your daily points aren\'t ready yet')
    credit(RULES.dailyPoints, 'daily', 'Daily points')
    saved.dailyAvailableAt = Date.now() + DAY
    save()
    emitMe()
    return delay(wallet())
  },

  listShop: () => delay(shop.map(i => ({ ...i, owned: saved.owned.includes(i.id), equipped: saved.user?.avatar === i.asset }))),

  async buyItem(id) {
    const item = shop.find(i => i.id === id)
    if (!item) throw new Error('Item not found')
    if (saved.owned.includes(id)) throw new Error('You already own this')
    if (me().points < item.price) throw new Error(`You need ${item.price} points for this`)
    if (item.price > 0) credit(-item.price, 'shop', `Avatar · ${item.name}`)
    saved.owned.push(id)
    save()
    emitMe()
    await delay(undefined)
  },

  async equipItem(id) {
    const item = shop.find(i => i.id === id)
    if (!item || !saved.owned.includes(id)) throw new Error('Buy this first')
    me().avatar = item.asset
    save()
    emitMe()
    await delay(undefined)
  },

  async getReferral() {
    const u = me()
    const friends = [
      { name: 'Mika', joinedAt: Date.now() - 3 * DAY, status: 'qualified' as const },
      { name: 'Juno', joinedAt: Date.now() - 5 * HOUR, status: 'joined' as const },
    ]
    return delay({
      code: u.referralCode,
      link: `${location.origin}${location.pathname}#/join?ref=${u.referralCode}`,
      rewardPerFriend: RULES.referralReward,
      friendBonus: RULES.friendBonus,
      friends,
      pointsEarned: friends.filter(f => f.status === 'qualified').length * RULES.referralReward,
    })
  },

  async submitInvestorInterest(input) {
    if (input.name.trim().length < 2) throw new Error('Please add your name')
    if (!validEmail(input.email.trim())) throw new Error('That email doesn\'t look right')
    if (input.message.trim().length < 10) throw new Error('Tell us a little more (10+ characters)')
    saved.leads.unshift({ ...input, id: uid('lead'), at: Date.now() })
    save()
    await delay(undefined)
  },

  // ── Admin ──
  async listThreads() {
    admin()
    const ids = [...new Set(saved.messages.map(m => m.threadId))]
    return delay(ids.map(id => {
      const msgs = saved.messages.filter(m => m.threadId === id)
      const last = msgs[msgs.length - 1]
      return {
        id, playerName: id === 'me' ? saved.user!.name : threadNames[id] ?? 'Player',
        lastText: last.text, updatedAt: last.at, awaitingReply: last.author === 'player',
      }
    }).sort((a, b) => Number(b.awaitingReply) - Number(a.awaitingReply) || b.updatedAt - a.updatedAt))
  },

  async getThread(threadId) {
    admin()
    return delay(clone(saved.messages.filter(m => m.threadId === threadId)))
  },

  async reply(threadId, text) {
    admin()
    const m = addMessage(threadId, 'team', text)
    if (threadId === 'me') { notify('team-reply', { name: me().name, text }); save() } // the demo player is this device's user
    return delay(clone(m))
  },

  async getAdminOverview() {
    admin()
    const today = Date.now() - DAY
    const threads = new Set(saved.messages.map(m => m.threadId))
    const open = [...threads].filter(id => last(saved.messages.filter(m => m.threadId === id))?.author === 'player').length
    return delay({
      players: botNames.length + 1,
      activeNow: [...sims.values()].reduce((n, s) => n + s.state.participants, 0),
      signupsToday: 3,
      roundsToday: saved.history.filter(h => h.at > today).length + 412,
      pointsInCirculation: round2(me().points + botNames.reduce((n, b) => n + 100 + (saved.botPoints[b.toLowerCase()] ?? 0), 0)),
      openThreads: open,
      referralsThisWeek: 2,
    })
  },

  async listPlayers(query) {
    admin()
    const u = me()
    const all: AdminPlayer[] = [
      { id: u.id, name: u.name, email: u.email, points: u.points, rounds: myStats(saved.history).rounds, status: 'active', joinedAt: last(saved.ledger)?.at ?? Date.now() },
      ...botNames.map((name, i) => {
        const id = name.toLowerCase()
        return {
          id, name, email: `${id}@example.com`, points: round2(100 + (seeded(name, 'pts') - 0.4) * 60 + (saved.botPoints[id] ?? 0)),
          rounds: Math.round(seeded(name, 'r') * 300), status: saved.botStatus[id] ?? 'active', joinedAt: Date.now() - (i + 1) * 2.3 * DAY,
        }
      }),
    ]
    const q = query.trim().toLowerCase()
    return delay(q ? all.filter(p => p.name.toLowerCase().includes(q) || p.email.includes(q)) : all)
  },

  async adjustPoints(userId, amount, reason) {
    admin()
    if (!Number.isFinite(amount) || amount === 0) throw new Error('Enter an amount other than 0')
    if (!reason.trim()) throw new Error('Add a reason — it is shown in the player\'s wallet')
    if (userId === saved.user!.id) {
      if (saved.user!.points + amount < 0) throw new Error('Balance can\'t go below 0')
      credit(amount, 'admin', `Adjusted by the team · ${reason.trim()}`)
      emitMe()
    } else {
      saved.botPoints[userId] = round2((saved.botPoints[userId] ?? 0) + amount)
    }
    save()
    await delay(undefined)
  },

  async setPlayerStatus(userId, status) {
    admin()
    if (userId === saved.user!.id) throw new Error('You can\'t suspend yourself')
    saved.botStatus[userId] = status
    save()
    await delay(undefined)
  },

  async listAdminRooms() {
    admin()
    return delay(rooms.map(r => ({ ...r, paused: saved.paused.includes(r.id) })))
  },

  async setRoomPaused(roomId, paused) {
    admin()
    saved.paused = paused ? [...new Set([...saved.paused, roomId])] : saved.paused.filter(id => id !== roomId)
    save()
    await delay(undefined)
  },

  async createTournament(input: NewTournament) {
    admin()
    if (input.name.trim().length < 3) throw new Error('Give the tournament a name')
    if (!rooms.some(r => r.id === input.roomId)) throw new Error('Pick a room')
    if (!(input.endsAt > input.startsAt)) throw new Error('The end must be after the start')
    if (input.maxPlayers < 2) throw new Error('Allow at least 2 players')
    saved.extraTournaments.unshift({ ...input, id: uid('t'), players: 0, prizes: input.prizes.filter(Boolean) })
    save()
    await delay(undefined)
  },

  // Demo figures, made up but steady (seeded), so the Insights page has something to show.
  async getSystem(): Promise<SystemHealth> {
    admin()
    // Demo numbers for the dashboard (the mock has no server); a calm day with an evening peak.
    const now = Date.now()
    const col = (at: number, scale: number, i: number) => {
      const requests = Math.round(scale * (40 + 30 * Math.sin(i / 7) + (i % 5) * 3))
      return { at, requests, errors4xx: Math.round(requests * 0.02), errors5xx: i % 37 === 0 ? 1 : 0, limited: i % 23 === 0 ? 2 : 0, p50Ms: 5, p95Ms: i % 11 === 0 ? 100 : 25 }
    }
    const minute = Math.floor(now / 60_000) * 60_000
    return delay({
      now, release: 'demo', startedAt: now - 3 * DAY,
      host: { cpus: 2, load1: 0.12, load5: 0.09, memTotal: 3.7 * 2 ** 30, memAvailable: 3.1 * 2 ** 30, diskTotal: 38 * 2 ** 30, diskFree: 34 * 2 ** 30, uptimeSec: 3 * 86_400 },
      process: { goroutines: 42, heapBytes: 18 * 2 ** 20, sysBytes: 31 * 2 ** 20 },
      database: { bytes: 4.2 * 2 ** 20, walBytes: 0.6 * 2 ** 20 },
      backups: { count: 3, latest: 'skyvult-demo.db.gz', at: now - 7 * 3_600_000, size: 1.1 * 2 ** 20 },
      live: { sockets: 14, online: 6 },
      lastHour: Array.from({ length: 60 }, (_, i) => col(minute - (59 - i) * 60_000, 1, i)),
      lastDay: Array.from({ length: 96 }, (_, i) => col(minute - (95 - i) * 900_000, 15, i)),
      thresholds: { diskUsedPct: 85, memoryAvailablePct: 10, errors5xxIn5Min: 10, p95Ms: 1000, backupHours: 36 },
    })
  },

  async getInsights() {
    admin()
    const today = Math.floor(Date.now() / DAY) * DAY
    const r = (salt: string) => seeded('insights', salt)
    const daily = Array.from({ length: 30 }, (_, i) => {
      const day = today - (29 - i) * DAY
      const weekend = [0, 6].includes(new Date(day).getUTCDay())
      const active = Math.round((140 + i * 4) * (weekend ? 1.25 : 1) * (0.85 + r(`a${i}`) * 0.3))
      return { day, active, new: Math.round(active * (0.12 + r(`n${i}`) * 0.1)), rounds: active * Math.round(18 + r(`r${i}`) * 10), appMinutes: active * Math.round(14 + r(`m${i}`) * 8) }
    })
    const cohorts = Array.from({ length: 8 }, (_, w) => ({
      weekStart: today - ((new Date(today).getUTCDay() + 6) % 7) * DAY - w * 7 * DAY,
      size: Math.round(90 + r(`c${w}`) * 60),
      weeks: Array.from({ length: 7 }, (_, k) => (k + 1 < w ? round2(0.46 * Math.pow(0.82, k) * (0.9 + r(`c${w}${k}`) * 0.2)) : null)),
    }))
    const hours = Array.from({ length: 7 }, (_, d) => Array.from({ length: 24 }, (_, h) => {
      const evening = Math.exp(-((h - 20) ** 2) / 10), lunch = 0.45 * Math.exp(-((h - 13) ** 2) / 4)
      return Math.round(2200 * (evening + lunch + 0.04) * (d >= 5 ? 1.3 : 1) * (0.85 + seeded('h', `${d}${h}`) * 0.3))
    }))
    const out: AdminInsights = {
      generatedAt: Date.now(),
      active: { today: last(daily)!.active, week: 610, month: 1480, stickiness: 0.13 },
      daily,
      retention: { d1: { rate: 0.41, of: 620 }, d7: { rate: 0.19, of: 540 }, d30: { rate: 0.08, of: 210 }, cohorts },
      funnel: [{ step: 'Signed up', count: 742 }, { step: 'Made a pick', count: 655 }, { step: 'Played 4+ rounds', count: 512 },
        { step: 'Came back another day', count: 318 }, { step: 'Active on 7+ days', count: 96 }],
      hours,
      behaviour: { sample: 100_000, up: 47_200, down: 41_900, pass: 10_900, lastSecond: 0.08, decisionSec: 5.6, winRate: 0.47,
        againAfterWin: 0.81, againAfterLoss: 0.86, againAfterPass: 0.64 },
      time: { visits: 3910, players: 610, minutesPerDay: 17.4, medianVisitMinutes: 6.5, lengths: [620, 1180, 1040, 590, 330, 150] },
      outOfPoints: 37,
      rooms: rooms.map((room, i) => ({ id: room.id, name: room.name, rounds: 3300 - i * 40, picks: Math.round((24_000 - i * 5200) * (0.9 + r(room.id) * 0.2)) })),
      slipping: botNames.slice(2, 7).map((name, i) => ({ id: name.toLowerCase(), name, activeDays: 14 - i * 2, lastActive: today - (8 + i * 2) * DAY })),
      longPlay: botNames.slice(9, 11).map((name, i) => ({ id: name.toLowerCase(), name, minutes: 260 - i * 50, lastActive: Date.now() - i * 60_000 })),
      progress: {
        players: 1840,
        levels: [['1', 520], ['2–3', 610], ['4–6', 380], ['7–10', 210], ['11–20', 104], ['21+', 16]].map(([label, players]) => ({ label: label as string, players: players as number })),
        streakBadges: [['3 in a row', 1290], ['5 in a row', 610], ['7 in a row', 190], ['10 in a row', 24]].map(([label, players]) => ({ label: label as string, players: players as number })),
        cappedToday: 6,
        missionDays: Array.from({ length: 14 }, (_, i) => {
          const any = Math.round(260 + r(`ma${i}`) * 120 + i * 6)
          return { day: today - (13 - i) * DAY, any, all: Math.round(any * (0.22 + r(`mall${i}`) * 0.12)) }
        }),
        missions: [['calls', 'Make 10 calls', 14, 5200, 3100], ['middle', 'Read the pull', 7, 2100, 980], ['right', 'Get 5 calls right', 5, 1800, 1150],
          ['crowd', 'Beat the crowd', 7, 2300, 1240], ['run', 'Three in a row', 5, 1700, 820], ['pass', 'Sit one out', 5, 1300, 1300]]
          .map(([id, title, days, tried, done]) => ({ id: id as string, title: title as string, days: days as number, tried: tried as number, done: done as number })),
        fullSetDays: 1410,
        tiers: [['Bronze', 1120, 640], ['Silver', 480, 310], ['Gold', 190, 140], ['Sky', 50, 44]].map(([tier, players, thisWeek]) => ({ tier: tier as string, players: players as number, thisWeek: thisWeek as number })),
        leagueGroups: 40,
        lastWeek: { up: 172, stay: 690, down: 128 },
      },
    }
    return delay(out)
  },

  async getPlayerActivity(userId) {
    admin()
    const u = me()
    const isMe = userId === u.id
    const name = isMe ? u.name : botNames.find(b => b.toLowerCase() === userId)
    if (!name) throw new Error('Player not found')
    const today = Math.floor(Date.now() / DAY) * DAY
    const days = Array.from({ length: 30 }, (_, i) => {
      const on = seeded(name, `on${i}`) < 0.55
      const rounds = on ? Math.round(5 + seeded(name, `r${i}`) * 40) : 0
      return { day: today - (29 - i) * DAY, rounds, net: on ? round2((seeded(name, `n${i}`) - 0.5) * rounds * 0.6) : 0, appMinutes: on ? Math.round(rounds * 0.6 + seeded(name, `m${i}`) * 20) : 0 }
    })
    const played = days.filter(d => d.rounds > 0)
    const rounds = played.reduce((n, d) => n + d.rounds, 0) + Math.round(seeded(name, 'old') * 300)
    const out: PlayerActivity = {
      id: userId, name, email: isMe ? u.email : `${userId}@example.com`, status: isMe ? 'active' : saved.botStatus[userId] ?? 'active',
      points: isMe ? u.points : round2(100 + (seeded(name, 'pts') - 0.4) * 60 + (saved.botPoints[userId] ?? 0)),
      joinedAt: today - Math.round(40 + seeded(name, 'j') * 60) * DAY, lastActiveAt: Date.now() - Math.round(seeded(name, 'l') * 3 * DAY),
      days, activeDays: played.length, visits: played.length * 2 + 3, avgVisitMinutes: round2(6 + seeded(name, 'v') * 12),
      rounds, winRate: round2(0.4 + seeded(name, 'w') * 0.15), net: round2(played.reduce((n, d) => n + d.net, 0)),
      picks: { up: Math.round(rounds * 0.52), down: Math.round(rounds * 0.48), pass: Math.round(rounds * 0.1) },
      lastSecond: round2(seeded(name, 'ls') * 0.2), favouriteRoom: rooms[Math.floor(seeded(name, 'fav') * rooms.length)].name,
      invitedBy: '', invited: Math.floor(seeded(name, 'inv') * 4), invitedPlayed: Math.floor(seeded(name, 'inv') * 2), dailyClaims: Math.round(seeded(name, 'dc') * 25),
      progress: isMe
        ? { xp: u.xp.total, xpToday: saved.xpDay === Math.floor(Date.now() / DAY) ? saved.xpToday : 0, level: u.xp.level, streak: u.xp.streak, bestStreak: u.xp.bestStreak,
            tier: 'Bronze', leagueRank: 0, leagueSize: 0, leagueScore: 0, missionsDone7: 0, fullSetDays: saved.missions.fullDays }
        : (() => {
            const xp = Math.round(rounds * 11.5)
            return { xp, xpToday: Math.round(seeded(name, 'xt') * 400), level: levelOf(xp).level, streak: Math.floor(seeded(name, 'st') * 4), bestStreak: 3 + Math.floor(seeded(name, 'bs') * 6),
              tier: LEAGUE_TIERS[Math.floor(seeded(name, 'tier') * 3)], leagueRank: 1 + Math.floor(seeded(name, 'lr') * 30), leagueSize: 30,
              leagueScore: round2(45 + seeded(name, 'lsc') * 15), missionsDone7: Math.floor(seeded(name, 'md') * 21), fullSetDays: Math.floor(seeded(name, 'fs') * 12) }
          })(),
    }
    return delay(out)
  },

  async listInvestorLeads() {
    admin()
    return delay(clone(saved.leads))
  },

  async removeCommunity(id) {
    admin()
    const i = community.findIndex(m => m.id === id)
    if (i >= 0) community.splice(i, 1)
    emitCommunity({ type: 'removed', id })
    await delay(undefined)
  },

  getNotificationPrefs: async () => delay(prefs()),

  async updateNotificationPrefs(topics) {
    me()
    for (const [t, ch] of Object.entries(topics) as [NotifyTopic, NotificationPrefs['topics'][NotifyTopic]][]) {
      if (!(t in saved.notify.topics) || !ch) continue
      saved.notify.topics[t] = { email: !!ch.email, sms: !!ch.sms && !!saved.notify.phone } // no SMS without a verified number
    }
    save()
    return delay(prefs())
  },

  async startPhoneCheck(raw) {
    const u = me()
    const phone = normalisePhone(raw)
    if (!phone) throw new Error('Enter the number with its country code, like +233 20 123 4567')
    if (!/^\+(233|221|225)/.test(phone)) throw new Error('Texts can reach numbers in Ghana, Senegal and Côte d\'Ivoire for now')
    const now = Date.now(), day = new Date().toDateString()
    const pc = saved.phoneCheck
    if (pc && now - pc.lastSent < 60_000) throw new Error(`Wait ${Math.ceil((60_000 - (now - pc.lastSent)) / 1000)} s before asking for another code`)
    const sentToday = pc && pc.day === day ? pc.sentToday : 0
    if (sentToday >= 5) throw new Error('Too many codes today. Try again tomorrow')
    const code = String(crypto.getRandomValues(new Uint32Array(1))[0] % 1_000_000).padStart(6, '0')
    saved.phoneCheck = { code, expires: now + 10 * 60_000, tries: 0, lastSent: now, day, sentToday: sentToday + 1 }
    saved.notify.phonePending = phone
    deliver('sms', phone, 'phone-code', { name: u.name, code, minutes: 10 }, 'sent')
    save()
    return delay({ devCode: code })
  },

  async confirmPhone(code) {
    me()
    const pc = saved.phoneCheck
    if (!pc || !saved.notify.phonePending) throw new Error('Ask for a code first')
    if (Date.now() > pc.expires) { saved.phoneCheck = null; save(); throw new Error('That code expired. Ask for a new one') }
    if (pc.tries >= 5) throw new Error('Too many tries. Ask for a new code')
    if (code.replace(/\D/g, '') !== pc.code) { pc.tries++; save(); throw new Error(`That code isn't right (${5 - pc.tries} tries left)`) }
    saved.notify.phone = saved.notify.phonePending
    saved.notify.phonePending = null
    saved.phoneCheck = null
    save()
    return delay(prefs())
  },

  async removePhone() {
    me()
    saved.notify.phone = null
    saved.notify.phonePending = null
    saved.phoneCheck = null
    for (const t of Object.values(saved.notify.topics)) t.sms = false
    save()
    return delay(prefs())
  },

  async sendTestNotification(template, channel) {
    admin()
    const t = TEMPLATES.find(x => x.id === template)
    if (!t) throw new Error('Unknown template')
    if (channel === 'sms' && !t.sms) throw new Error('This message is email only')
    const u = me()
    const to = channel === 'email' ? u.email : saved.notify.phone
    if (!to) throw new Error('Add and confirm your phone number in Profile first')
    const item = deliver(channel, to, t.id, { ...SAMPLE_FOR(u.name) }, 'sent')
    save()
    return delay(clone(item))
  },

  async sendAnnouncement({ subject, text, channels }) {
    admin()
    subject = subject.trim(); text = text.trim()
    if (subject.length < 3) throw new Error('Add a subject')
    if (text.length < 5) throw new Error('Write the message')
    if (text.length > 120 && channels.includes('sms')) throw new Error('Keep SMS announcements to 120 characters (yours: ' + text.length + ')')
    if (/https?:\/\/|www\./i.test(text)) throw new Error('No links in announcements: they look like phishing in a text message')
    if (!channels.length) throw new Error('Pick email, SMS or both')
    // The demo has one real account on this device: the signed-in user. The server sends to every opted-in player.
    let sent = 0, skipped = 0
    for (const ch of channels) {
      const r = notify('announcement', { name: me().name, subject, text }, { only: ch })
      sent += r.sent; skipped += r.skipped
    }
    save()
    return delay({ sent, skipped })
  },

  async listOutbox(limit = 30) {
    admin()
    return delay(clone(saved.outbox.slice(0, Math.min(50, limit))))
  },
}

// ── Notifications (mock delivery: messages land in the outbox, nothing leaves the device) ──

const SAMPLE_FOR = (name: string): TemplateData => ({
  name, link: `${location.origin}/#/reset`, code: '000000', minutes: 30, tournament: 'Hourly Sprint', startsAt: 'in 10 min',
  points: RULES.dailyPoints, friend: 'Ama', subject: 'Test announcement', text: 'This is a test announcement from the Skyvult team.',
})

function prefs(): NotificationPrefs {
  const u = me()
  return clone({ email: u.email, ...saved.notify })
}

function normalisePhone(raw: string) {
  const p = raw.trim().replace(/[\s().-]/g, '').replace(/^00/, '+')
  return /^\+[1-9]\d{7,14}$/.test(p) ? p : null
}

const maskEmail = (e: string) => e.replace(/^(.)[^@]*(@.*)$/, '$1***$2')
const maskPhone = (p: string) => `${p.slice(0, 4)} •••• ${p.slice(-3)}`

function deliver(channel: NotifyChannel, to: string, template: TemplateId, data: TemplateData, status: OutboxItem['status'], reason?: string) {
  const base = { id: uid('n'), at: Date.now(), channel, template, to: channel === 'email' ? maskEmail(to) : maskPhone(to), status, reason }
  let item: OutboxItem
  if (channel === 'email') { const m = renderEmail(template, { appUrl: location.origin, ...data }); item = { ...base, subject: m.subject, text: m.text } }
  else item = { ...base, text: renderSms(template, { appUrl: location.origin, ...data }).text }
  // The log never keeps secrets: one-time codes and reset links are blanked (staff can read the outbox).
  if (data.code) item.text = item.text.split(data.code).join('••••••')
  if (template === 'password-reset' && data.link) item.text = item.text.split(data.link).join('[reset link]')
  saved.outbox.unshift(item)
  saved.outbox.length = Math.min(saved.outbox.length, 50)
  return item
}

/** Send `template` to the user on every channel their settings allow; log skips with the reason. */
function notify(template: TemplateId, data: TemplateData, opts: { only?: NotifyChannel; userOverride?: User } = {}) {
  const u = opts.userOverride ?? saved.user
  const r = { sent: 0, skipped: 0 }
  if (!u) return r
  const meta = TEMPLATES.find(t => t.id === template)!
  const channels: NotifyChannel[] = opts.only ? [opts.only] : meta.sms && meta.topic !== 'account' ? ['email', 'sms'] : ['email']
  for (const ch of channels) {
    const allowed = meta.topic === 'account' || saved.notify.topics[meta.topic]?.[ch]
    const to = ch === 'email' ? u.email : saved.notify.phone
    if (!allowed) { if (opts.only) { deliver(ch, to ?? '+0000000000', template, data, 'skipped', 'opted out'); r.skipped++ } continue }
    if (!to) { deliver(ch, '+0000000000', template, data, 'skipped', 'no confirmed phone'); r.skipped++; continue }
    deliver(ch, to, template, data, 'sent'); r.sent++
  }
  return r
}

// ── Dev helpers (Profile screen, mock mode only) ──────────────────────────

export function resetMock() {
  Object.assign(saved, fresh())
  save()
}

export function setMockRole(role: User['role']) {
  if (!saved.user) return
  saved.user.role = role
  save()
  emitMe()
}

/** Make the daily claim ready now (demo tools). */
export function readyDailyNow() {
  saved.dailyAvailableAt = 0
  if (saved.user) notify('daily-ready', { name: saved.user.name, points: RULES.dailyPoints })
  save()
}
