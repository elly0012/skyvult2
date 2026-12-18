# Skyvult roadmap

Last updated 18 December 2026. Live at https://skyvult.com (Hetzner CAX11, Helsinki).

## Done

- Go backend, live game, leaderboards, tournaments, shop, invites, chats, reactions, admin, notifications
- Crowd odds, XP and levels, streak badges, daily missions, weekly leagues, Admin Insights
- Hosting: HTTPS (Caddy, Let's Encrypt), daily Hetzner backups, nightly database copy (14 days kept)
- Google sign-in (published), privacy policy at `/#/privacy`
- Security: Hetzner Cloud Firewall + ufw, SSH keys only + fail2ban, per-IP rate limit on every request,
  live-connection caps, Content-Security-Policy, server timeouts
- Monitoring: Admin → System dashboard (traffic, errors, response time, memory, disk, backups);
  server watchdog alerts to Telegram (disk ≥ 85 %, memory < 10 %, ≥ 10 server errors in 5 min,
  slow responses, no backup in 36 h)

## Next (owner: you)

- [ ] 2FA on the Hetzner and Hostinger accounts
- [ ] A real inbox or forwarding for support@skyvult.com (the privacy page and every email point to it)
- [ ] Merge `go-backend` into `main`
- [ ] Outside uptime monitor: the repo is going private, so GitHub Actions minutes are limited and a
      5-minute check (~8,600 min/month) no longer fits. Create a free UptimeRobot or Better Stack
      account; Claude sets up the check on https://skyvult.com/api/health and the Telegram alert.
      (`deploy/uptime-github-workflow.yml.example` stays in the repo only as a fallback, not scheduled.)

## Planned

- [ ] **Off-site backups** (parked 18 Dec 2026). Both current backups depend on the one Hetzner account.
      Option: Hetzner Storage Box (~$4/mo), nightly encrypted copy from the server.
- [ ] "Delete my account" in Profile (the privacy page promises deletion within 30 days on request)
- [ ] Countries and currencies (below)
- [ ] Money (below)

## Countries and currencies

Launch countries, Ghana first:

| Country | Currency | How people pay online | Likely provider |
|---|---|---|---|
| 🇬🇭 Ghana (main) | GHS, cedi | MTN MoMo, Telecel Cash, AT Money, cards | Paystack |
| 🇳🇬 Nigeria | NGN, naira | Cards, bank transfer, USSD | Paystack |
| 🇰🇪 Kenya | KES, shilling | M-Pesa, Airtel Money, cards | Paystack |
| 🇨🇮 Côte d'Ivoire | XOF, CFA franc | MTN, Orange Money, Wave, cards | Paystack |
| 🇸🇳 Senegal | XOF, CFA franc | Wave, Orange Money | Flutterwave (or a local aggregator) |

Provider coverage changes often: confirm on each provider's own docs before building.
One Paystack account would cover four of the five; Senegal needs a second provider.

Step 1, no payments needed: players choose their country (flag, currency, local prices shown in the
shop, French for CI and SN later). Prices are set per country by hand, not converted live, so a
GHS 10 item can be NGN 1,000 or XOF 500 at a price that feels local.

## Money: how Skyvult earns without becoming gambling

**Rule we keep:** points stay free and can never be bought or cashed out. Ghana's Gaming Act, 2006
(Act 721) covers games of skill *or* chance where a stake is hazarded, and promotions with an element
of chance may need Gaming Commission approval. Selling points that players then risk on calls could
make Skyvult a licensed gambling product in every country. So we sell things around the game, not
inside the call. **Get a Ghanaian gaming lawyer's written opinion before launching any paid feature
or any prize.**

Ranked by fit:

1. **Skyvult Pass (season, ~4–6 weeks):** cosmetic rewards track (avatars, chart themes, stickers,
   badge frames, league banners), no gameplay advantage. Local price, paid by mobile money.
   Main revenue line.
2. **Shop cosmetics:** one-off items in local currency. The shop already exists; add real prices.
3. **Sponsored tournaments and rooms:** a brand (telco, bank, fintech, drinks) pays to host a named
   tournament or room, shown to players. Prizes only after legal sign-off (prize + chance = promotion).
4. **Learning partners:** Skyvult teaches reading a trend and the "pull toward the middle"; banks,
   fintechs and schools can sponsor lessons and leagues for their customers or students (B2B,
   invoiced, no consumer payment rails needed).
5. **Opt-in rewarded ads:** watch an ad for a cosmetic or bonus XP (never points). Ad rates in West
   Africa are low; treat as a small extra.
6. **Telco deals later:** airtime billing (pay from phone credit) and zero-rated data for Skyvult,
   which often beat cards and wallets for young players.

What to measure first: daily active players and week-1 retention (Admin → Insights), then share of
players who buy anything and average spend per buyer, per country.

---

# Decisions (18 December 2026)

- **Licences are parked.** No gaming licence or lawyer opinion for now; the owner accepts the risk.
  The design below still keeps that risk low (no paid points, no cashing out, rewards earned by
  effort and skill from a fixed budget), so the decision can be revisited without rebuilding.
- **Players must be 18 or older.**
- **Direction: Skyvult becomes an advertising and audience business** (sponsors, brand surveys,
  targeted rewards), built on first-party data that players choose to share.
- **Rewards:** players earn a separate reward currency, **Sky Stars**, and spend it on airtime, data
  and vouchers. Points stay play-only.

# To do: flaws to fix

Each flaw from the "play for points you can spend" review, as a task. IDs are for reference in commits.

## Rewards economy

- [ ] **F1 Fake-account farming.** Points and Stars become worth money, so people will make many accounts.
  - [ ] One account per verified phone number (SMS code exists; make it required before earning Stars)
  - [ ] Account must be ≥ 14 days old with real activity (e.g. ≥ 50 calls on ≥ 7 days) to redeem
  - [ ] Device and network signals: flag many accounts from one device fingerprint or IP in a day
  - [ ] Daily top-up only for phone-verified accounts once rewards launch
- [ ] **F2 Collusion (two own accounts calling opposite sides).** Moves points with no skill.
  - [ ] Stars never come from points won in calls, only from missions, league results and badges
  - [ ] Detector: pairs of accounts that are often in the same round on opposite sides → Admin flag
  - [ ] League score already needs 20 calls and a prior; add "unique rounds" so farming can't inflate it
- [ ] **F3 Unlimited cost.** Points are minted daily with no ceiling.
  - [ ] Stars have a fixed weekly supply (a budget in GHS per country), never open-ended
  - [ ] Rewards have stock limits; when the week's budget is spent, the store says "back Monday"
  - [ ] Admin → Rewards: budget, Stars issued, redeemed, cost per country, per sponsor
- [ ] **F4 Rewards going to a small group.** Points flow to whoever knows the middle trick.
  - [ ] Stars from effort (missions, streaks) as well as skill (league finish), so regular players earn too
  - [ ] Per-player monthly cap on Stars and on redemptions
- [ ] **F5 Behaviour change (chasing losses).** Real-value rewards change how people play.
  - [ ] Keep no stake escalation, no near-miss effects, no missed-day penalties (already the rule)
  - [ ] Optional daily play limit and "take a break" in Profile; a gentle note after long sessions
  - [ ] Never show Stars as money (no "GHS" next to Stars) except in the reward store prices
- [ ] **F6 Fulfilment and support.**
  - [ ] Airtime and data sent automatically through a provider API (e.g. Hubtel in Ghana; one per country)
  - [ ] Redemption queue in Admin: auto-approve trusted players, manual check for each player's first one
  - [ ] Every redemption in the ledger with provider reference; a "My rewards" history for players
- [ ] **F7 Paid things must never touch Stars or points.** Pass and shop stay cosmetic only. Add a test
      that fails if any paid item grants points, Stars or an edge in calls.

## Age: 18 and over

Nobody can fully prove age online without an ID check, so it works in layers: cheap checks for
everyone, a real ID check only where value moves (rewards).

- [ ] **A1 Age gate at sign-up:** date of birth (stored as birth year and month only), with "You must be 18
      or older". Under 18: no account. Google sign-in asks for it once on the first sign-in.
- [ ] **A2 Existing players** are asked for their date of birth on their next visit before they can play.
- [ ] **A3 Terms of use** (new page) state the 18+ rule; the privacy page changes "under 13" to "under 18".
- [ ] **A4 ID check only before a player's first reward redemption**, through an identity provider that
      supports Ghana Card, Nigeria NIN, Kenya ID and ECOWAS ID cards (e.g. Smile ID, Youverify, Dojah:
      compare price per check and coverage). It confirms age and that the name matches the phone owner.
      We keep only "verified 18+, on <date>, by <provider>", not the ID image.
- [ ] **A5 Reports:** "This player may be under 18" in Admin; the account is paused until verified.
- [ ] **A6 Ads to minors never happen** because minors are never admitted; sponsor rules state 18+ audience.

## Data protection (needed before any advertising)

- [ ] **D1 Privacy page rewrite:** it says today "we don't show ads and don't share your data for
      advertising". Change before launching ads or surveys: what is collected, the audience groups,
      that brands only ever see totals, never names or contacts.
- [ ] **D2 Consent screen:** separate opt-ins for (a) personalised sponsor offers, (b) surveys, (c) SMS
      or email offers. Off by default; change any time in Profile. Playing never requires them.
- [ ] **D3 Register as a data controller** where required: Ghana Data Protection Commission (Act 843),
      Nigeria (NDPA 2023), Kenya ODPC (Data Protection Act 2019); check Côte d'Ivoire and Senegal.
- [ ] **D4 "Download my data" and "Delete my account"** in Profile.
- [ ] **D5 Retention:** survey answers kept 24 months then deleted or reduced to totals; raw activity
      older than 13 months summarised.

# Plan: audience groups for an advertising business

Goal: brands pay to reach **groups** of Skyvult players with sponsored tournaments, offers and
surveys, and to learn what those groups think. Brands never get personal data: they choose groups,
we deliver, they get totals.

## What we know about a player (all optional beyond the basics)

| Kind | Fields | Source |
|---|---|---|
| Basics | age band (18–24, 25–34, 35–44, 45+), country, region/city, language | sign-up, profile |
| Activity | how often they play, time of day, streak, level, league tier, missions done, invites | the game (already tracked in Insights) |
| Skill style | accuracy band, uses the middle trick, crowd-follower or contrarian | the game |
| Device | Android or iPhone, phone or desktop, slow or fast connection | browser |
| Interests | finance, phones and data, betting-free sports, music, fashion, food, education, jobs, travel | surveys (opt-in) |
| Life stage | student / working / self-employed / looking for work, has bank account, uses mobile money | surveys (opt-in) |

## Groups (segments)

- [ ] **S1 Segment builder (Admin):** combine filters (e.g. "Ghana, 18–24, students, plays evenings,
      interested in phones") and see the group's size live.
- [ ] **S2 Minimum group size of 100 players** before a brand can target or see results; smaller groups
      are merged or hidden, so no one can be singled out.
- [ ] **S3 Ready-made groups** for sales: Students, Young professionals, Mobile-money users, Night owls,
      Weekend players, League champions, New this month, Football fans, Tech lovers, per country.
- [ ] **S4 Only players who opted in (D2)** are in targeted groups; others only see untargeted sponsors.

## Ad products (what brands buy)

- [ ] **P1 Sponsored tournament or league:** branded, shown to chosen groups; brand funds the Stars/rewards.
- [ ] **P2 Sponsored rewards:** "Airtime from MTN", vouchers from a brand, in the Stars store.
- [ ] **P3 Brand surveys (market research):** a brand asks questions to a chosen group; players earn Stars
      for completing; the brand gets totals and charts. Likely the most valuable product.
- [ ] **P4 Sponsored room skin or chart theme** for a week.
- [ ] **P5 Campaign report** for each brand: reach, plays, completion, results by group (totals only).
- [ ] **P6 Media kit page** (like the investor page): audience size by country and group, products, prices.

# Plan: surveys (optional)

- [ ] **Q1 Profile surveys** (ours): short (3–6 questions, under 2 minutes), one topic each: interests,
      life stage, phone and data use, money habits. Each earns a few Stars once.
- [ ] **Q2 Brand surveys** (P3): built in Admin, sent to a segment, paid by the brand.
- [ ] **Q3 Question types:** single choice, multiple choice, scale 1–5, short text (max 200 chars).
- [ ] **Q4 Answer quality:** one response per player, an attention-check question, drop answers finished
      too fast, cap surveys per player per week (e.g. 3) so nobody farms them.
- [ ] **Q5 Always optional:** "Skip" on every survey; skipping never affects the game; consent (D2) first.
- [ ] **Q6 Player view:** "Surveys" card in Play/Profile with Stars on offer; "My answers" to see or delete.
- [ ] **Q7 Results:** Admin charts per question, split by group, export totals for the brand (CSV/PDF).

# Phases

1. **Foundations:** countries and currencies; age gate A1–A3; privacy and consent D1–D2; delete/download D4.
2. **Profile and surveys:** Q1, Q3–Q6; segment builder S1–S2 (internal use first, to learn the audience).
3. **Sky Stars and rewards:** F1–F7, A4–A5, Admin → Rewards; launch in Ghana with a small weekly budget.
4. **Sell to brands:** media kit P6, first sponsored tournament P1, first brand survey P3 with reports P5.
5. **Grow:** Nigeria, Kenya, Côte d'Ivoire, Senegal; register D3 in each; French for CI and SN.
