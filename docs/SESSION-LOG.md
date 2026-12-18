# Session log

## 18 December 2026: launch day

Skyvult went live at **https://skyvult.com**. Plans and the full to-do list are in `docs/ROADMAP.md`.

### Where things are

| What | Where |
|---|---|
| Server | Hetzner Cloud CAX11 (ARM, 2 vCPU, 4 GB, 40 GB), Helsinki, Ubuntu 24.04, named `skyvult`, project "Default" on the Hetzner account. $8.99/mo excl. VAT incl. backups and IPv4 |
| Addresses | IPv4 5.222.80.209 · IPv6 2a01:4f9:c018:83b4::1 |
| SSH | `ssh skyvult` from the Linux machine (key `~/.ssh/skyvult_deploy`, entry in `~/.ssh/config`). Keys only, root |
| Deploy | `./deploy/deploy.sh release` (tests, ARM build, upload, switch). Settings in `deploy/.env.deploy` (git-ignored: host, `GOARCH=arm64`, Google client ID) |
| Server settings | `/etc/skyvult/skyvult.env` (secrets; mode 640). App at `/opt/skyvult/current`, database `/var/lib/skyvult/skyvult.db`, nightly copies in `/var/lib/skyvult/backups` |
| Web server | Caddy, `/etc/caddy/Caddyfile` (copy in `deploy/Caddyfile`; a release does not ship it, install by hand with `caddy validate` first; previous copy `Caddyfile.bak`) |
| Domain / DNS | Hostinger (nameservers dns-parking.com). A @ and www → 5.222.80.209, AAAA @ and www → IPv6, Google TXT kept. TTL 14400 |
| Google sign-in | Google Cloud project `skyvult` on the Elia Korsah Google account; OAuth client "Skyvult web", published (In production). Origins https://skyvult.com and https://www.skyvult.com. Only the client ID is used |
| Local dev | `server/.env.local` (git-ignored, real keys), dev DB `server/data/skyvult.db` |
| Alerts | Telegram bot: server start, morning summary, errors, watchdog |
| Email | **Sending:** Resend (team Wagent-Africa), from `no-reply@skyvult.com`; DNS `resend._domainkey` TXT, `send` MX + TXT. **Receiving:** ImprovMX free plan (account = the owner's Gmail), catch-all `*@skyvult.com` → that Gmail; DNS MX @ mx1/mx2.improvmx.com, TXT @ `v=spf1 include:spf.improvmx.com ~all`. Both tested 18 Dec 2026 |

### What was done today

1. Bought and set up the Hetzner server (firewall, auto updates, Caddy, service user, nightly backups).
   Fixed a setup bug: Caddy's log file was created by root (commit `4631a16`, pushed).
2. Copied keys from `.env.local` to the server (admin email, Resend, Telegram, BMS, Google). Supabase,
   Upstash and Moolre were left off on purpose.
3. Pointed skyvult.com at the server in Hostinger; HTTPS certificate issued after old DNS caches expired.
4. Google sign-in: 2-step verification turned on (Elia Korsah account), project, consent screen,
   web client, published. Live button checked.
5. Privacy policy page `/#/privacy` (required by Google), linked from the sign-in page.
6. Security hardening:
   - Hetzner Cloud Firewall `skyvult-web` (22, 80, 443 TCP, 443 UDP, ping) + ufw on the server
   - SSH keys only, MaxAuthTries 3, fail2ban (5 failures in 10 min → 1 h ban, growing)
   - Per-IP rate limit on every request (20/s, bursts of 400; loopback exempt) and live-connection
     caps (100 open, 60 new/min per IP) in `server/internal/api/gate.go`; tested live (429s past the limit)
   - Content-Security-Policy in Caddy (tested on every page, Google sign-in allowed)
   - Server idle timeout and header size limit
7. Monitoring:
   - Admin → System dashboard: status, players online, CPU, memory, disk, database, last backup,
     traffic, server errors and response time for the last hour / 24 h (`AdminSystem.tsx`, `metrics.go`)
   - Watchdog Telegram alerts: disk ≥ 85 %, memory < 10 %, ≥ 10 server errors in 5 min, slow
     responses, no backup in 36 h
   - Outside uptime check written (`deploy/uptime-github-workflow.yml.example`) but **not active**: the repo is
     going private, so use a free UptimeRobot or Better Stack monitor instead (see ROADMAP)
8. Planning in `docs/ROADMAP.md`: countries (Ghana main, Nigeria, Kenya, Côte d'Ivoire, Senegal),
   how Skyvult makes money, Sky Stars rewards, flaws as tasks (F1–F7), 18+ (A1–A6), data protection
   (D1–D5), audience groups and ad products (S1–S4, P1–P6), surveys (Q1–Q7), five phases.

### Decisions

- Licences parked for now (owner's decision).
- Players must be 18+. Age gate at sign-up; ID check only before a first reward.
- Points are never sold or cashed out. Rewards use Sky Stars earned by effort and skill, from a
  fixed weekly budget.
- Direction: advertising and audience business on opt-in data; brands see totals only, groups of
  at least 100.
- Off-site backups parked (planned).

### State of the code

- Branch `go-backend`. Last pushed commit `4631a16`.
- **Not committed yet** (all of it is live on the server): hardening, privacy page, System dashboard
  and watchdog, uptime workflow file, `docs/`.
- All checks passed before release: gofmt, go vet, staticcheck, gosec, `go test -race`, eslint,
  `tsc -b`, frontend tests (9), Vite build.
- Live release: `20261218-113958-4631a16` (deploy names use the last commit; the extra changes
  were shipped uncommitted).

### Open items for the owner

- [ ] Turn on 2FA on the Hetzner and Hostinger accounts
- [ ] Gmail → Settings → Accounts → "Send mail as" support@skyvult.com (SMTP smtp.resend.com, port 465, user `resend`, password = the Resend API key)
- [ ] Create a free uptime monitor account (UptimeRobot or Better Stack)
- [ ] Commit and push today's work; later merge `go-backend` into `main`
- [ ] Read the privacy page once (it promises data requests handled within 30 days)

### Next build (Phase 1)

Country and currency setting for the 5 countries, then the 18+ age gate, privacy rewrite and consent
screen, then "Download my data" / "Delete my account".
