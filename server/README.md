# Skyvult server (in progress)

The backend is written in Go (1.25+) and follows `frontend/API.md`. Built so far: sign-up / sign-in /
sessions, profile, rooms, live rounds (`/ws/rooms/:id`), picks, history, round log, wallet + daily
points, invite bonus and reward, live balance (`/ws/me`), leaderboard, and tournaments (join,
standings, admin create, badge prizes for the top players once a tournament ends), the avatar shop
(buy, wear), the invite page, team chat (private thread per player, admin inbox and replies) and
the community chat (links refused, rate limits, reports, admin removal), each with its live feed,
sticker reactions, the admin tools (overview, players, points, suspend, pause rooms, investor leads)
and the public investor form, and notifications: email (Emailit, or Resend) and SMS (BMS Africa), player settings,
phone check, password-reset links, one-click unsubscribe, the Emailit bounce webhook, admin test /
announcement / outbox, and Google sign-in (`internal/google` checks Google's ID tokens against its
published keys; set `GOOGLE_CLIENT_ID` here and `VITE_GOOGLE_CLIENT_ID` in the front end). Every endpoint in `frontend/API.md` is built; unknown paths answer 404.

### Hosting
See [`deploy/README.md`](../deploy/README.md): one VPS with Caddy in front, `./deploy/deploy.sh setup` once,
then `./deploy/deploy.sh release` for every update. `skyvult backup <file>` copies the live database safely.

### Load testing
`go run ./cmd/loadtest` simulates many players; results and how to run it are in [`LOADTEST.md`](LOADTEST.md).

### Checks
Run these before a release (install once with `go install honnef.co/go/tools/cmd/staticcheck@latest`
`golang.org/x/vuln/cmd/govulncheck@latest github.com/securego/gosec/v2/cmd/gosec@latest`; they land in `~/go/bin`):

```sh
go vet ./... && go test -race ./...
staticcheck ./...          # bugs and dead code (staticcheck.conf: player-facing errors are sentences)
govulncheck ./...          # known security holes in Go or our dependencies that our code reaches
gosec -exclude=G104 -exclude-dir=cmd/loadtest ./...  # security patterns; G104 (ignored errors) are deliberate here
```
Each `#nosec` comment says why that line is safe. The front end has `npm run lint` (ESLint, type-aware).

### Notifications
`internal/notify` is the Go port of `notifications/` (Emailit + BMS clients) and of
`frontend/src/notifications/templates.ts`. A test renders every template with both and fails on any
difference, so change the two together. Messages go through a queue (`notify_queue`) with one key
per (template, player, event, channel), so a retry never sends twice; player settings are checked
again at send time; non-account texts wait out quiet hours (21:00–08:00 GMT). Phone codes and reset
links are sent directly, never queued or logged, and blanked in the outbox. Without provider keys a
channel is skipped and noted in the outbox (with `SKYVULT_DEV=1`, phone codes are printed to the
server log instead). With `SKYVULT_DEV=1` and no email provider, password-reset links are printed to the log the same way.
A dev server ignores the email and SMS keys unless `SKYVULT_DEV_SEND=1`, so test sign-ups never send real
messages. Settings come from the environment, then `.env.local`, then `.env`.

## Run it

```sh
cd server
go test -race ./...                                   # Go tests
SKYVULT_DEV=1 SKYVULT_DB=data/skyvult.db go run ./cmd/skyvult    # API on :8080

# front end against it (second terminal)
cd frontend
VITE_API_URL=same-origin BACKEND=http://localhost:8080 npm run dev -- --host
```

Settings (environment): `SKYVULT_ADDR` (default `:8080`), `SKYVULT_DB` (default `skyvult.db`),
`SKYVULT_DEV=1` (session cookie without `Secure`, for plain-http dev only), `SKYVULT_ADMIN_EMAILS`
(comma-separated; those accounts get the admin role), `SKYVULT_TRUSTED_ORIGINS`, `SKYVULT_TRUST_PROXY=1`,
`SKYVULT_PUBLIC_URL` (where players open the app, used in invite links; set it in production).

Layout: `cmd/skyvult` (main), `internal/store` (SQLite: users, sessions, ledger, rounds, picks; points
stored in hundredths), `internal/game` (round engine, server clock decides lock and values),
`internal/api` (HTTP + WebSocket handlers, auth, rate limits, leaderboard, tournaments).

A round cut short by a restart is cancelled and its stakes are refunded on the next start.

## notifications/ (TypeScript original, now ported to Go in internal/notify)
Email through **Emailit** and SMS through **BMS Africa**, using the same templates the app previews
(`frontend/src/notifications/templates.ts`). No packages: Node 22.6+ runs it directly.

- `emailit.ts`: `sendEmail()` (POST https://api.emailit.com/v2/emails), `verifyEmailitWebhook()`, `emailEventAction()`
- `bms.ts`: `sendSms()` (POST https://api.mnotify.com/api/sms/quick), `smsBalance()`, `toBmsNumber()`
- `notify.ts`: `deliver()` renders a template, sends it, and returns a masked, secret-free log line; `configFromEnv()`
- `npm test`: unit tests with a fake network (nothing is sent)

Setup: copy `.env.example` to `.env` on the server and fill it in. See "Notifications" in `frontend/API.md`
for when each message is sent and the rules the server must keep.

### Before going live
1. Emailit: verify the sending domain (SPF, DKIM, DMARC); create a "sending" key limited to that domain;
   add a webhook to `/api/webhooks/emailit` for `email.bounced`, `email.complained`, `email.delivered`.
2. BMS: register the sender ID "Skyvult" and wait for approval (an OTP sender ID too, if BMS requires one for `sms_type: "otp"`).
3. Send one real test of each (Admin → Notifications → Send me a test) to your own address and phone,
   and confirm BMS accepts numbers in the `233XXXXXXXXX` form (its docs show `0241234567` in examples and `233…` in reports).
