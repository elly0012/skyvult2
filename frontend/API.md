# SOROFAM backend contract

The front-end talks to the backend only through `GameApi` (`src/api/types.ts` — the source of truth for every shape).
With `VITE_API_URL` unset it runs on an in-browser mock (`src/api/mock.ts`); set it and it uses `src/api/http.ts`.

## ⚠ Game rules — assumed, not confirmed

The wireframe showed screens, not rules. The mock uses these and the UI text depends on them.
**Confirm or change each one before building the backend.**

| Rule | Mock behaviour |
|---|---|
| Stake | Fixed per room (`Room.stake`), e.g. 0.60 pts in Demo Chart. Taken from the balance at pick time. |
| Pass | Costs nothing, still recorded in history. |
| Open value | The chart value at the moment the round locks (`openValue`). |
| Outcome | `up` if close > open, `down` if close < open, else `flat`. |
| Payout | Winners split the losers' stakes evenly. A loss forfeits the stake. `flat` returns every stake. |
| Points at risk | Total staked by **everyone** in the round. |
| Timing | 10 s open → 12 s locked → 4 s settled. (`Play.tsx` progress bar assumes these lengths.) |
| Session | `roundsPerSession` rounds, then back to round 1. |
| Starting balance | 100 points. |
| Leaderboard score | Net points won in the period (day / week / all time). |
| Tournaments | **Free entry.** Score = net points in the tournament's room between `startsAt` and `endsAt`. Prizes are profile badges only. |
| Chat | Private thread per player with the team. Admin replies are shown as "SOROFAM team", never with the admin's name. Players never see each other's messages. |

## ⚠ Things that could hurt the project (from looking at similar games)

1. **Gambling law.** US federal law (UIGEA) exempts games only where players risk nothing but points that are *free* and usable *only* in the game. Washington and New York regulators treat even free play points as "things of value" when they can be exchanged for more play or for prizes. So, to stay safe:
   - never sell points, never let them be cashed out or traded between players, never give real-world prizes for them;
   - keep tournaments free to enter with cosmetic prizes (as built);
   - get a lawyer's view before adding any purchase, ads-for-points, or prize — and before launching outside your home country.
2. **Server-authoritative timing.** The server decides lock time, open value and close value, and must reject a pick that arrives after lock, using *server* time. Never trust a client timestamp. Every `RoundState` carries `serverNow` so the client can correct its clock for the countdown.
3. **Late-pick edge.** Close picks a moment *before* the open value is taken (the mock locks at the end of the open window and takes the value at that instant). Don't record the open value at click time — Price Royale did, which rewards whoever clicks last.
4. **WebSocket join race.** Price Royale's hardest bug: in Socket.io v4 `socket.join()` is async, so broadcasts were missed after reconnects. Send a full `RoundState` snapshot on every (re)connect — the client already expects full objects, not diffs.
5. **Running out of points.** A player at 0 can't play. Decide a refill rule (e.g. daily top-up to 20) and expose it on `User`.
6. **Alt accounts farming the leaderboard.** Free points + leaderboards = people making many accounts. Needs rate limits on signup and some account check before badges are given.
7. **Chat abuse.** Cap message length (client sends ≤ 500 chars), rate-limit per player, strip HTML server-side. Admin endpoints must check `role === 'admin'` on the server, not just hide the UI.

## REST (JSON under `/api`, cookie auth)

| Method | Path | Body | Returns |
|---|---|---|---|
| GET | `/api/auth/session` | | `User`, or **401** when signed out |
| POST | `/api/auth/signup` | `SignUpInput` `{ name, email, password, referralCode? }` | `User` + session cookie |
| POST | `/api/auth/signin` | `{ email, password }` | `User` + session cookie |
| POST | `/api/auth/signout` | | 204, clears the cookie |
| POST | `/api/auth/password-reset` | `{ email }` | 204 **always** (never reveal whether the account exists) |
| POST | `/api/auth/password-reset/confirm` | `{ token, password }` (token from the emailed `#/reset?token=…` link) | 204; the link is single-use, expires after 30 min, and every session of the account ends. 400 when expired/used |
| POST | `/api/auth/google` | `{ credential, referralCode? }` (the ID token from Google's button) | `User` + session cookie. Signs in the Google account's player, links it to an account with the same verified email, or creates one (invite code applies then). 401 bad token, 409 email linked to another Google account, 503 when the server has no `GOOGLE_CLIENT_ID` |
| PATCH | `/api/me` | `{ name? }` | `User` |
| GET | `/api/me` | | `User` |
| GET | `/api/rooms` | | `Room[]` |
| GET | `/api/history` | | `HistoryEntry[]`, newest first |
| GET | `/api/rooms/:roomId/rounds?limit=10` | | `RoundLogEntry[]`: the room's last settled rounds, newest first (max 50; `myPick`/`myDelta` for the caller, null if they sat out) |
| POST | `/api/rooms/:roomId/rounds/:roundId/prediction` | `{ pick }` | 204 |
| GET | `/api/leaderboard?period=day\|week\|all` | | `LeaderboardEntry[]` (include the caller with `isMe: true`; optional `country`: ISO 3166-1 alpha-2 code the player chose, shown as a flag) |
| GET | `/api/tournaments` | | `Tournament[]` |
| POST | `/api/tournaments/:id/join` | | 204 |
| GET | `/api/tournaments/:id/standings` | | `LeaderboardEntry[]` |
| GET | `/api/chat` | | `ChatMessage[]` — caller's own thread |
| POST | `/api/chat` | `{ text }` | the stored `ChatMessage` |
| GET | `/api/admin/chat` | | `ChatThread[]` (admin) |
| GET | `/api/admin/chat/:threadId` | | `ChatMessage[]` (admin) |
| POST | `/api/admin/chat/:threadId` | `{ text }` | stored `ChatMessage` (admin; `author: "team"`) |
| POST | `/api/rooms/:roomId/reactions` | `{ stickerId }` | `RoomReaction`; 429 `{error}` over the limit |
| GET | `/api/wallet` | | `Wallet` `{ balance, daily: { amount, availableAt }, ledger }` |
| POST | `/api/wallet/daily` | | `Wallet`; 409 `{error}` if not ready |
| GET | `/api/shop` | | `ShopItem[]` (with `owned`, `equipped` for the caller) |
| POST | `/api/shop/:id/buy` | | 204; debits points, ledger `kind: "shop"` |
| POST | `/api/shop/:id/equip` | | 204; sets `User.avatar` |
| GET | `/api/referral` | | `Referral` |
| POST | `/api/investors/interest` | `InvestorInterest` | 204 (public, no login; rate-limit per IP) |
| GET | `/api/admin/overview` | | `AdminOverview` |
| GET | `/api/admin/players?q=` | | `AdminPlayer[]` |
| GET | `/api/admin/players/:id/activity` | | `PlayerActivity`: one player's last 30 days, pick habits, invites |
| GET | `/api/admin/insights` | | `AdminInsights`: activity, retention, funnel, play times and habits (reused for 1 min) |
| POST | `/api/admin/players/:id/points` | `{ amount, reason }` | 204; ledger `kind: "admin"` on that player |
| POST | `/api/admin/players/:id/status` | `{ status: "active" \| "suspended" }` | 204 |
| GET | `/api/admin/rooms` | | `AdminRoom[]` |
| POST | `/api/admin/rooms/:id/paused` | `{ paused }` | 204; finish the current round, then stop |
| POST | `/api/admin/tournaments` | `NewTournament` | 204 |
| GET | `/api/admin/investor-leads` | | `InvestorLead[]` |
| GET | `/api/me/notifications` | | `NotificationPrefs` |
| PATCH | `/api/me/notifications` | `{ topics: Partial<NotificationPrefs["topics"]> }` | `NotificationPrefs` (SMS stays off without a confirmed phone) |
| POST | `/api/me/phone` | `{ phone }` | `{}`; texts a 6-digit code; 422 outside Ghana / Senegal / Côte d'Ivoire; 429 over the limit (never return the code) |
| POST | `/api/me/phone/confirm` | `{ code }` | `NotificationPrefs`; 400 `{error}` wrong/expired |
| DELETE | `/api/me/phone` | | `NotificationPrefs` (all SMS topics off) |
| POST | `/api/admin/notifications/test` | `{ template, channel }` | `OutboxItem`; to the admin's own email/phone only |
| POST | `/api/admin/notifications/announce` | `Announcement` | `{ sent, skipped }`; topic `news`, opted-in players only |
| GET | `/api/admin/notifications/outbox?limit=30` | | `OutboxItem[]`, newest first, addresses masked, codes blanked |

Every `/api/admin/*` call must check the session's role on the server and log who did what.
Types are in `src/api/types.ts`; `src/api/mock.ts` is a working reference for every rule below.

Errors: non-2xx with `{ "error": "human readable message" }` — the UI shows it as-is.

## WebSocket (under `/ws`)

| Path | Sends |
|---|---|
| `/ws/rooms/:roomId` | full `RoundState` on connect, then on every tick and phase change |
| `/ws/me` | `User` on connect, then on every balance / badge / role change |
| `/ws/rooms/:roomId/reactions` | each `RoomReaction` in the room (the sender gets theirs too) |
| `/ws/chat` | each new `ChatMessage` — own thread for players, all threads for admins |

Every message is a complete object, not a diff. The client reconnects with backoff.
`RoundState.ticks` should carry the last ~90 points.

## Round timing for the entry marker

`RoundState.lockedAt` is the server time the round locked (`null` while open). With `openValue`
it places the gold entry marker on the chart. Set both in the same tick the phase becomes `locked`.

## Points economy (points only — no money in or out)

| Way in | Amount |
|---|---|
| Sign-up | 100 |
| Joining with an invite code | +10 to the new player |
| Invite reward | +20 to the inviter once the friend has played 4 rounds (not at sign-up: stops instant alt farming) |
| Daily claim | 20, once per 24h |
| Winning rounds / admin adjustment | as played / with a reason |

| Way out | |
|---|---|
| Round stakes | debited when the pick is made, returned or paid out at settle |
| Avatar shop | fixed prices, no refunds |

Never sell points, cash them out, let players send them to each other, or give non-badge prizes.
Every balance change writes a ledger row with the balance after it.

## Auth notes for the backend

- Hash passwords with argon2id (or bcrypt cost ≥ 12). Never log them.
- Session in an `HttpOnly; Secure; SameSite=Lax` cookie; CSRF protection on POST/PATCH.
- Rate-limit sign-in, sign-up, password reset and investor contact per IP and per email.
- Reset links: single use, expire in 30 minutes.
- The sign-up form asks players to confirm they're 18+.

## Sticker reactions

- `stickerId` must be one of the ids in `src/stickers/catalog.ts`; reject anything else (no free text).
- Rate limit per player: one per 3 s and at most 5 per 30 s (the client enforces the same, but don't rely on it).
- Don't store reactions; broadcast and forget. Players who are suspended can't send.
- `from` carries the display name and avatar only, never the email.

## Community chat

| Method | Path | Body | Returns |
|---|---|---|---|
| GET | `/api/community` | | latest `CommunityMessage[]` (oldest first, ~80) |
| POST | `/api/community` | `{ text }` | `CommunityMessage`; 400 / 429 `{error}` |
| POST | `/api/community/:id/report` | | 204 |
| DELETE | `/api/admin/community/:id` | | 204 (admin only) |
| WS | `/ws/community` | | `{ type: 'message', message }` or `{ type: 'removed', id }` |

- Text: trimmed, whitespace collapsed, max 280 chars. Refuse links (`http`, `www.`, bare domains); no free-form HTML.
- Rate limit per player: 1 message per 2 s, 8 per minute. Suspended players can't post.
- `from` is display name + avatar only, never email. Admin posts show as `{ name: 'SoroFam team', team: true }`; never expose the admin's identity.
- `mine` is computed per viewer. Reports go to the admin inbox; removal broadcasts `removed` to everyone.

## Notifications: email and SMS

The front end is ready: player settings (Profile → Notifications), admin tools (Admin → Notifications:
preview every template, send yourself a test, announcements, outbox), and the templates themselves in
`src/notifications/templates.ts`. The Go server has a port of it (`server/internal/notify/templates.go`)
whose test renders every template with both and fails on any difference, so **change the two together**
(`renderEmail(id, data)` → `{ subject, text, html }`, `renderSms(id, data)` → `{ text, segments }`).
Server-only endpoints: `GET|POST /api/notifications/unsubscribe?t=…` (the one-click link in non-account emails)
and `POST /api/webhooks/emailit` (bounces and complaints; signed with `EMAILIT_WEBHOOK_SECRET`).
The mock (`src/api/mock.ts`, "Notifications") is the reference: it delivers into the outbox and nothing leaves the device.

**When to send**

| Template | Trigger | Channels |
|---|---|---|
| `welcome` | sign-up | email (account: always) |
| `password-reset` | `POST /api/auth/reset` for an existing account (answer the same either way) | email (always) |
| `phone-code` | `POST /api/me/phone` | SMS to the pending number |
| `team-reply` | an admin replies in the player's thread | per prefs, topic `team` |
| `tournament-starting` | ~10 min before a tournament the player joined | topic `tournaments` |
| `daily-ready` | daily points become claimable (at most once a day) | topic `daily` |
| `invite-reward` | an invited friend finishes 4 rounds | topic `invites` |
| `announcement` | admin sends one | topic `news` |

**Rules the server must keep**
- Defaults: email on for team, tournaments, invites; everything else off. SMS and News are opt-in only.
- Every non-account message honours the player's prefs at send time; account messages always go.
- SMS: one GSM-7 segment where possible (`renderSms` folds typography to ASCII); "Opt out in Profile" on every
  non-account text (BMS has no inbound STOP webhook).
- Email: include `List-Unsubscribe` + `List-Unsubscribe-Post: List-Unsubscribe=One-Click` headers with a signed,
  per-user token URL; handle bounces and complaints (stop emailing hard-bounced / complaining addresses).
- Phone codes: random 6 digits, stored hashed, 10 min expiry, 5 tries, one send per 60 s and 5 a day per account
  *and* per number (SMS pumping is the main abuse; also cap per IP and per country prefix).
- Never put passwords, codes or reset links in logs or the outbox; mask addresses (`k***@gmail.com`, `+233 •••• 567`).
- Quiet hours for SMS: don't send non-account texts 21:00–08:00 in the player's time zone; queue them instead.
- Announcements: no links in SMS, 120-character message cap, nothing about prizes, points offers or money.
- Send through a queue with an idempotency key per (template, user, event) so retries never double-send.

**Providers (chosen): Emailit for email, BMS Africa for SMS.** Ready-made clients with tests are in
`../server/notifications/` (`deliver()` renders and sends; keys come from the server environment, see `server/.env.example`).
- Emailit: `POST https://api.emailit.com/v2/emails`, `Authorization: Bearer <key>`, `Idempotency-Key` per event.
  2 emails per second and a daily cap per workspace (429 + `retry-after`). Webhooks are signed
  (`X-Emailit-Signature` = HMAC-SHA256 of `timestamp.body`): verify with `verifyEmailitWebhook()`, dedupe on `event_id`;
  `email.bounced` / `email.complained` → stop emailing that address.
- BMS Africa (API host `api.mnotify.com`): `POST /api/sms/quick?key=…`. Only numbers in **Ghana, Senegal and
  Côte d'Ivoire** (and the account's own country); anything else needs BMS's approved international templates, so the phone
  check refuses other countries. Phone codes use `sms_type: "otp"` (BMS's OTP route, small extra charge). The key is in
  the URL: never log request URLs. BMS documents no inbound STOP replies, so texts say "Opt out in Profile" instead.
- Keys live only in the server environment (`EMAILIT_API_KEY`, `EMAIL_FROM`, `EMAILIT_WEBHOOK_SECRET`, `BMS_API_KEY`, `BMS_SENDER_ID`).

## Activity insights (admin)

Admin → Insights and each player's Activity sheet. Days and hours are GMT.

- **Visits.** While a signed-in player has the app open, `/ws/me` is connected. A visit runs from
  the first connection to the last one closing; gaps under 5 minutes (reloads, flaky networks)
  don't split it. Only the player, start and end are stored (table `visits`): no IP, device or
  page. Time in a background tab counts as "app open".
- **Active** on a day = a visit started that day, or a pick settled that day.
- Picks come from the running score tables (hourly kept 28 days, daily 400 days), so the page
  stays cheap however many picks there are. Pick habits (timing, playing on after a loss) use the
  latest 100,000 settled picks of the last 7 days.
- Before this, the server kept no visits, so time-in-app and retention start filling in from the
  day it's deployed (picks already count).


**Progress** (`progress` in `GET /api/admin/insights`): players who have made a call; players by level band
(1, 2–3, 4–6, 7–10, 11–20, 21+); holders of each streak badge; players at the daily XP cap today (about 100
calls, a long-play signal); missions over the last 14 days (per day: finished at least one / all three; per
mission: days set, player-days with progress, finished); full-set days; league tiers (players, and of them
playing this week), groups this week, and last week's moves. The player sheet
(`GET /api/admin/players/{id}/activity`) adds `progress`: XP, XP today, level, streak and best, league tier
with this week's rank and score, missions done in 7 days and full-set days.

## Crowd odds and the middle line

`RoundState` carries `up` and `down` (saved up/down picks so far; passes not counted) and `middle`
(the value every chart is pulled back toward, 100). They update with each tick (≤ 400 ms).

- Winners split the losers' stakes, so a win on a side pays `1 + other ÷ same` times the stake
  (rounded down to 0.01 pt). Before picking, the buttons show it counting you in
  (`same + 1`); after, the locked card shows it for your side, "final" once the round locks.
  Formula and tests: `frontend/src/game/odds.ts`, `frontend/tests/odds.test.ts` (`npm test`).
- The pull toward `middle` is the skill in the game and players are told about it (tip on Play,
  "Reading the chart" in How scoring works). Simulated over 40,000 rounds per room, always picking
  toward the middle 2 s before the lock wins about 61% of rounds (about 80% when the chart is more
  than 2 standard deviations away), in every room: the pull and the noise both scale with volatility.
  Crowd odds balance it: when the share of the room on a side matches its chance of winning,
  nobody has an edge.

## XP, levels and streaks

`User` carries `xp: { total, level, into, need, streak, bestStreak }`. XP has no value: it can't
be spent and never becomes points. Rules (server: `server/internal/store/xp.go`; the demo backend
mirrors them in `frontend/src/game/xp.ts`):

- Each up/down call that settles earns 10 XP, or 15 when right. Passes earn nothing.
- Only the first 1,500 XP of each GMT day counts (about 100 calls), so long sessions don't race ahead.
- Level n → n+1 takes `round(50·n^1.5)` XP: level 10 is about a month at 15 calls a day, or a week at 60.
- `streak` is right calls in a row: a miss resets it; a flat round or a pass leaves it alone.
  Badges "3 in a row", "5 in a row", "7 in a row" and "10 in a row" are added to `badges` once each.
- The `/ws/me` update after a round carries the new XP, so the app shows "+15 XP" on the result,
  and a level-up toast when `level` goes up.

## Daily missions

`GET /api/missions` (signed in) → `{ endsAt, missions: [{ id, title, detail, goal, progress, done, xp }] }`.
Three a day, the same for everyone, new at 00:00 GMT (`endsAt`). Rules: `server/internal/store/missions.go`,
mirrored for the demo in `frontend/src/game/missions.ts`.

- Every day has "Make 10 calls", plus a pair that rotates from: Get 5 calls right, Read the pull
  (pick toward the middle line 3 times while the chart is more than 4.1 × the room's volatility from it,
  about one standard deviation), Beat the crowd (win on the side fewer players picked), Three in a row,
  and Sit one out (pass once).
- Each finished mission adds 25 XP, on top of the daily XP cap (it's at most 75 a day). XP only, never points.
- Badges: "Daily set" the first day all three are done; "Mission regular" after 10 such days,
  any 10, not in a row. Nothing is lost by skipping a day: there's no mission streak.
- Progress moves when a round settles; the app refetches after each settled round.

## Weekly leagues

`GET /api/league` (signed in) → `{ endsAt, tier, tierIndex, tiers, joined, minCalls, size, rows, last }`.
Rules: `server/internal/store/leagues.go`, mirrored for the demo in `frontend/src/game/league.ts`.

- Weeks run Monday 00:00 GMT to Monday 00:00 GMT. Tiers: Bronze, Silver, Gold, Sky. Everyone starts in Bronze.
- A player joins this week's league with their first up/down call that settles (flat rounds don't count),
  in the newest group at their tier with room (up to 30). Only people playing that week are in a group.
- `rows` are ranked by score = (right + 10) ÷ (calls + 20), shown as 0–100: the win rate pulled toward 50
  until there are enough calls to trust it. Calling a lot doesn't win by itself. Ties: more calls, then earlier join.
- `zone` says where each player would go if the week ended now. In a group of n, the top ⌊(n+5)/6⌋
  (5 of 30) move up, if they made at least 20 calls; the bottom ⌊n/6⌋ (5 of 30) move down.
  Bronze can't move down and Sky can't move up.
- The server closes each week a minute after it ends (and any weeks missed while it was down).
  Badges: "Silver league" / "Gold league" / "Sky league" when first moving up to it, and
  "League winner · <tier>" for first place in a group of 2 or more with at least 20 calls. Badges only, never points.
- Not playing a week changes nothing: no penalty for a break. `last` is how the previous week went, if you played it.
