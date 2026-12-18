// Contract shared with the backend. See ../../API.md.

export type Direction = 'up' | 'down'
export type Pick = Direction | 'pass'
export type Phase = 'open' | 'locked' | 'settled'

export interface User {
  id: string
  name: string
  email: string
  points: number
  role: 'player' | 'admin'
  badges: string[]       // tournament prizes, e.g. "Winter Cup · 1st"
  avatar: string         // asset id, e.g. "avatars-cat" (see src/assets.ts)
  referralCode: string
  xp: XP
}

/** One of today's missions (XP only; see API.md). */
export interface Mission {
  id: string
  title: string
  detail: string
  goal: number
  progress: number
  done: boolean
  xp: number
}

export interface Missions {
  endsAt: number         // epoch ms: new missions at 00:00 GMT
  missions: Mission[]
}

/** XP and level: earned by playing, no value (never spent, never points). See API.md. */
export interface XP {
  total: number
  level: number
  into: number           // XP into this level
  need: number           // XP this level takes
  streak: number         // right calls in a row now (flat rounds and passes don't break it)
  bestStreak: number
}

export interface Room {
  id: string
  name: string
  chartName: string
  stake: number          // points staked per prediction in this room
  participants: number
  roundsPerSession: number
}

export interface Tick {
  t: number              // epoch ms
  v: number              // chart value
}

export interface RoundResult {
  closeValue: number
  outcome: Direction | 'flat'
  myDelta: number        // points won (+) or lost (-) by the current user; 0 if passed / flat
}

export interface RoundState {
  roomId: string
  roundId: string
  roundIndex: number     // 1-based
  roundsTotal: number
  phase: Phase
  phaseEndsAt: number    // epoch ms, server clock
  serverNow: number      // epoch ms when the server sent this; client uses it to correct clock skew
  openValue: number | null   // the entry point: set when phase becomes "locked"
  lockedAt: number | null    // epoch ms (server clock) when openValue was taken
  ticks: Tick[]
  participants: number
  pointsAtRisk: number
  /** The room's split so far (passes not counted), for the crowd odds. */
  up: number
  down: number
  /** Where the chart is pulled back toward (drawn on the chart; see "How scoring works"). */
  middle: number
  myPick: Pick | null
  result: RoundResult | null // set when phase is "settled"
}

export interface HistoryEntry {
  roundId: string
  roomName: string
  at: number
  pick: Pick
  outcome: Direction | 'flat'
  openValue: number
  closeValue: number
  delta: number
}

/** One finished round in a room, for the "last rounds" log. Other players' picks are only counts. */
// ── Notifications (email + SMS) ────────────────────────────────────────────
// Account messages (welcome, password reset, phone code) always go to the account email/phone.
// Everything else is per topic and per channel, opt-in for SMS and for news.

export type NotifyChannel = 'email' | 'sms'
export type NotifyTopic = 'team' | 'tournaments' | 'daily' | 'invites' | 'news'

export interface NotificationPrefs {
  email: string                       // the account email; change it in account settings
  phone: string | null                // verified number, E.164 ("+233201234567")
  phonePending: string | null         // number waiting for its code
  topics: Record<NotifyTopic, Record<NotifyChannel, boolean>>
}

export interface OutboxItem {
  id: string
  at: number
  channel: NotifyChannel
  template: string                    // see src/notifications/templates.ts
  to: string                          // masked for display: "k***@gmail.com", "+233 •••• 567"
  subject?: string
  text: string
  status: 'sent' | 'skipped' | 'failed'
  reason?: string                     // why skipped/failed: "opted out", "no verified phone", provider error
}

export interface Announcement { subject: string; text: string; channels: NotifyChannel[] }

export interface RoundLogEntry {
  roundId: string
  roundIndex: number
  at: number               // epoch ms when it settled
  openValue: number        // entry point
  closeValue: number
  outcome: Direction | 'flat'
  picks: { up: number; down: number }
  myPick: Pick | null      // null when the caller didn't take part
  myDelta: number          // 0 for a pass, a flat round or no part
}

export type Period = 'day' | 'week' | 'all'

export interface LeaderboardEntry {
  rank: number
  userId: string
  name: string
  score: number          // net points won in the period (or in the tournament)
  winRate: number        // 0..1
  rounds: number
  isMe: boolean
  /** ISO 3166-1 alpha-2 code the player chose (e.g. "GH"); absent if they haven't set one. */
  country?: string
}

/** One player in your weekly league group. */
export interface LeagueRow {
  rank: number
  userId: string
  name: string
  avatar: string
  calls: number          // up/down calls this week (flat rounds don't count)
  right: number
  score: number          // 0–100: the win rate pulled toward 50 until there are enough calls
  zone: 'up' | 'stay' | 'down' // where they'd go if the week ended now
  isMe: boolean
}

export interface League {
  endsAt: number         // epoch ms, Monday 00:00 GMT
  tier: string           // Bronze | Silver | Gold | Sky
  tierIndex: number
  tiers: string[]
  joined: boolean        // joined with your first call this week
  minCalls: number       // calls needed to move up
  size: number           // most players in a group
  rows: LeagueRow[]
  /** How last week went, if you played it. */
  last: { tier: string; rank: number; size: number; move: 'up' | 'stay' | 'down' } | null
}

export interface Tournament {
  id: string
  name: string
  description: string
  status: 'upcoming' | 'live' | 'finished'
  startsAt: number
  endsAt: number
  roomId: string         // rounds are played in this room while live
  players: number
  maxPlayers: number
  joined: boolean
  prizes: string[]       // badges for 1st, 2nd, 3rd... free entry, no point prizes (see API.md)
}

export interface ChatMessage {
  id: string
  threadId: string
  author: 'player' | 'team'   // team replies never carry the admin's identity
  text: string
  at: number
}

/** Admin inbox row. */
export interface ChatThread {
  id: string
  playerName: string
  lastText: string
  updatedAt: number
  awaitingReply: boolean
}

// ── Auth ──────────────────────────────────────────────────────────────
export interface SignUpInput { name: string; email: string; password: string; referralCode?: string }
export interface SignInInput { email: string; password: string }

// ── Wallet (play points only: nothing here moves real money) ─────────────
export interface LedgerEntry {
  id: string
  at: number
  kind: 'round' | 'daily' | 'referral' | 'shop' | 'admin' | 'signup'
  label: string
  amount: number         // + credit, − debit
  balance: number        // balance after this entry
}

export interface Wallet {
  balance: number
  daily: { amount: number; availableAt: number }  // claim is ready when availableAt <= now
  ledger: LedgerEntry[]  // newest first
}

export interface ShopItem {
  id: string
  kind: 'avatar'
  name: string
  asset: string          // asset id
  price: number          // 0 = free
  owned: boolean
  equipped: boolean
}

// ── Referral ────────────────────────────────────────────────────────────
export interface Referral {
  code: string
  link: string
  rewardPerFriend: number   // to the inviter, once the friend plays their first 4 rounds
  friendBonus: number       // to the friend on sign-up
  friends: { name: string; joinedAt: number; status: 'joined' | 'qualified' }[]
  pointsEarned: number
}

// ── Admin ───────────────────────────────────────────────────────────────
export interface AdminOverview {
  players: number
  activeNow: number
  signupsToday: number
  roundsToday: number
  pointsInCirculation: number
  openThreads: number
  referralsThisWeek: number
}

export interface AdminPlayer {
  id: string
  name: string
  email: string
  points: number
  rounds: number
  status: 'active' | 'suspended'
  joinedAt: number
}

export interface AdminRoom extends Room { paused: boolean }

/**
 * Admin → Insights. Days are GMT (epoch ms of midnight). "Active" on a day means the player had
 * the app open (a visit started that day) or made a pick. Shares are 0–1.
 */
/** One chart column: totals over 1 minute (last hour) or 15 minutes (last day). */
export interface MetricPoint {
  at: number
  requests: number
  errors4xx: number // includes the rate-limited ones
  errors5xx: number
  limited: number
  p50Ms: number
  p95Ms: number
}

/** Admin → System: the server's health right now and over the last day. */
export interface SystemHealth {
  now: number
  release: string
  startedAt: number
  host: { cpus: number; load1: number; load5: number; memTotal: number; memAvailable: number; diskTotal: number; diskFree: number; uptimeSec: number }
  process: { goroutines: number; heapBytes: number; sysBytes: number }
  database: { bytes: number; walBytes: number }
  backups: { count: number; latest?: string; at?: number; size?: number }
  live: { sockets: number; online: number }
  lastHour: MetricPoint[]
  lastDay: MetricPoint[]
  thresholds: { diskUsedPct: number; memoryAvailablePct: number; errors5xxIn5Min: number; p95Ms: number; backupHours: number }
}

export interface AdminInsights {
  generatedAt: number
  active: { today: number; week: number; month: number; /** average daily active ÷ monthly active */ stickiness: number }
  /** The last 30 days, oldest first. */
  daily: { day: number; active: number; new: number; rounds: number; appMinutes: number }[]
  retention: {
    /** Share who came back exactly 1 / 7 / 30 days after joining, of players who joined long enough ago. */
    d1: { rate: number; of: number }
    d7: { rate: number; of: number }
    d30: { rate: number; of: number }
    /** The last 8 sign-up weeks, newest first. weeks[k] = share active in week k+1 after joining; null until it's over. */
    cohorts: { weekStart: number; size: number; weeks: (number | null)[] }[]
  }
  /** Players who joined in the last 30 days, step by step. */
  funnel: { step: string; count: number }[]
  /** Up/down picks by GMT weekday (0 = Monday) and hour, over the last 28 days. */
  hours: number[][]
  /** From the latest settled picks of the last 7 days. */
  behaviour: {
    sample: number; up: number; down: number; pass: number
    /** Share of up/down picks made in the last 2 seconds before the lock. */
    lastSecond: number
    /** Average seconds from the round opening to an up/down pick. */
    decisionSec: number
    winRate: number
    /** Share of picks followed by a pick in the same room's next round, by how the pick went. */
    againAfterWin: number; againAfterLoss: number; againAfterPass: number
  }
  /** Visits in the last 7 days. lengths: <1 min, 1–5, 5–15, 15–30, 30–60, 60+ min. */
  time: { visits: number; players: number; minutesPerDay: number; medianVisitMinutes: number; lengths: number[] }
  /** Active this week but below the cheapest stake. */
  outOfPoints: number
  /** The last 7 days. */
  rooms: { id: string; name: string; rounds: number; picks: number }[]
  /** Active on 3+ of the last 30 days, but not in the last 7. */
  slipping: { id: string; name: string; activeDays: number; lastActive: number }[]
  /** 3+ hours with the app open today. */
  longPlay: { id: string; name: string; minutes: number; lastActive: number }[]
  progress: ProgressInsights
}

/** XP and levels, streaks, daily missions and weekly leagues (admin Insights). */
export interface ProgressInsights {
  players: number        // have made at least one call
  levels: { label: string; players: number }[]       // by level band: 1, 2–3, 4–6, 7–10, 11–20, 21+
  streakBadges: { label: string; players: number }[] // holders of each streak badge
  cappedToday: number    // reached the daily XP cap today (about 100 calls): a long-play signal
  /** Last 14 days, oldest first. */
  missionDays: { day: number; any: number; all: number }[]
  /** Each mission over the last 14 days: days it was set, player-days with progress, and finished. */
  missions: { id: string; title: string; days: number; tried: number; done: number }[]
  fullSetDays: number    // player-days with all three missions done, last 14 days
  tiers: { tier: string; players: number; thisWeek: number }[]
  leagueGroups: number   // groups this week
  lastWeek: { up: number; stay: number; down: number }
}

export interface PlayerActivity {
  id: string
  name: string
  email: string
  status: AdminPlayer['status']
  points: number
  joinedAt: number
  /** 0 if never. */
  lastActiveAt: number
  /** The last 30 days, oldest first. */
  days: { day: number; rounds: number; net: number; appMinutes: number }[]
  activeDays: number
  visits: number
  avgVisitMinutes: number
  rounds: number
  winRate: number
  net: number
  picks: { up: number; down: number; pass: number }
  lastSecond: number
  favouriteRoom: string
  invitedBy: string
  invited: number
  invitedPlayed: number
  dailyClaims: number
  progress: {
    xp: number; xpToday: number; level: number; streak: number; bestStreak: number
    tier: string; leagueRank: number; leagueSize: number; leagueScore: number // rank 0: not in this week's league
    missionsDone7: number; fullSetDays: number
  }
}

export interface NewTournament {
  name: string
  description: string
  roomId: string
  startsAt: number
  endsAt: number
  maxPlayers: number
  prizes: string[]
}

// ── Investors (public) ─────────────────────────────────────────────────
export interface InvestorInterest { name: string; email: string; firm?: string; message: string }
export interface InvestorLead extends InvestorInterest { id: string; at: number }

// ── Room reactions (animated stickers) ─────────────────────────────────
export interface RoomReaction {
  id: string
  roomId: string
  /** A sticker id from src/stickers/catalog.ts; the server must reject anything else. */
  stickerId: string
  from: { id: string; name: string; avatar: string }
  at: number
  mine: boolean
}

// ── Community chat (public, everyone signed in) ──────────────────────────
export interface CommunityMessage {
  id: string
  /** Display name and avatar only. Team posts show as "Skyvult team", never the admin's name. */
  from: { id: string; name: string; avatar: string; team: boolean }
  text: string
  at: number
  mine: boolean
}
export type CommunityEvent =
  | { type: 'message'; message: CommunityMessage }
  | { type: 'removed'; id: string }

export interface GameApi {
  // Auth. getSession() resolves null when signed out.
  getSession(): Promise<User | null>
  signUp(input: SignUpInput): Promise<User>
  signIn(input: SignInInput): Promise<User>
  signOut(): Promise<void>
  requestPasswordReset(email: string): Promise<void>
  /** Set a new password with the token from the reset email. Signs out every session. */
  confirmPasswordReset(token: string, password: string): Promise<void>
  /** Sign in (or sign up) with the ID token from the Google button. */
  signInWithGoogle(credential: string, referralCode?: string): Promise<User>
  updateProfile(patch: { name?: string }): Promise<User>

  getMe(): Promise<User>
  listRooms(): Promise<Room[]>
  getHistory(): Promise<HistoryEntry[]>
  getMissions(): Promise<Missions>
  getLeague(): Promise<League>
  /** The room's last `limit` settled rounds, newest first (max 50). */
  getRoundLog(roomId: string, limit?: number): Promise<RoundLogEntry[]>
  predict(roomId: string, roundId: string, pick: Pick): Promise<void>
  /** Live round state for a room. Returns an unsubscribe function. */
  subscribeRoom(roomId: string, onState: (s: RoundState) => void): () => void
  /** Send a sticker to everyone in the room. Rate-limited on the server (one per 3 s, 5 per 30 s). */
  sendReaction(roomId: string, stickerId: string): Promise<RoomReaction>
  /** Reactions from everyone in the room (including your own, for other devices). */
  subscribeReactions(roomId: string, onReaction: (r: RoomReaction) => void): () => void
  /** Live balance updates. Returns an unsubscribe function. */
  subscribeMe(onUser: (u: User) => void): () => void

  getLeaderboard(period: Period): Promise<LeaderboardEntry[]>

  listTournaments(): Promise<Tournament[]>
  joinTournament(id: string): Promise<void>
  getStandings(id: string): Promise<LeaderboardEntry[]>

  /** The current player's private thread with the team. */
  getMyThread(): Promise<ChatMessage[]>
  /** Resolves with the stored message, so it shows even if the live socket is down. */
  sendMessage(text: string): Promise<ChatMessage>
  /** New messages in the player's own thread, or in any thread for an admin. */
  subscribeChat(onMessage: (m: ChatMessage) => void): () => void

  /** Public community chat: the latest messages, oldest first. */
  getCommunity(): Promise<CommunityMessage[]>
  /** Rate-limited on the server (1 per 2 s, 8 per minute); links are refused. */
  postCommunity(text: string): Promise<CommunityMessage>
  /** Flag a message for the team. */
  reportCommunity(id: string): Promise<void>
  subscribeCommunity(onEvent: (e: CommunityEvent) => void): () => void

  getWallet(): Promise<Wallet>
  claimDaily(): Promise<Wallet>
  listShop(): Promise<ShopItem[]>
  buyItem(id: string): Promise<void>
  equipItem(id: string): Promise<void>

  getReferral(): Promise<Referral>

  submitInvestorInterest(input: InvestorInterest): Promise<void>

  // Admin only — the backend must check role on every one of these.
  listThreads(): Promise<ChatThread[]>
  getThread(threadId: string): Promise<ChatMessage[]>
  reply(threadId: string, text: string): Promise<ChatMessage>
  getAdminOverview(): Promise<AdminOverview>
  listPlayers(query: string): Promise<AdminPlayer[]>
  getPlayerActivity(userId: string): Promise<PlayerActivity>
  getInsights(): Promise<AdminInsights>
  getSystem(): Promise<SystemHealth>
  adjustPoints(userId: string, amount: number, reason: string): Promise<void>
  setPlayerStatus(userId: string, status: AdminPlayer['status']): Promise<void>
  listAdminRooms(): Promise<AdminRoom[]>
  setRoomPaused(roomId: string, paused: boolean): Promise<void>
  createTournament(input: NewTournament): Promise<void>
  listInvestorLeads(): Promise<InvestorLead[]>
  /** Remove a community message for everyone. */
  removeCommunity(id: string): Promise<void>

  // Notifications (signed-in player)
  getNotificationPrefs(): Promise<NotificationPrefs>
  updateNotificationPrefs(topics: Partial<NotificationPrefs['topics']>): Promise<NotificationPrefs>
  /** Text a 6-digit code to `phone`. Rate-limited (one per 60 s, 5 per day). Mock only: `devCode` is returned. */
  startPhoneCheck(phone: string): Promise<{ devCode?: string }>
  /** Check the code (10 min, 5 tries). On success the number becomes `phone`. */
  confirmPhone(code: string): Promise<NotificationPrefs>
  removePhone(): Promise<NotificationPrefs>

  // Notifications (admin)
  /** Send one template to the signed-in admin's own email or phone. */
  sendTestNotification(template: string, channel: NotifyChannel): Promise<OutboxItem>
  /** Topic "news": only players who opted in on that channel get it. */
  sendAnnouncement(input: Announcement): Promise<{ sent: number; skipped: number }>
  listOutbox(limit?: number): Promise<OutboxItem[]>
}
