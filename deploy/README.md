# Hosting Skyvult on a VPS

One Linux server runs everything at **https://skyvult.com**:

```
players ──HTTPS──▶ Caddy ──┬─ /api/*, /ws/* ──▶ Go server (127.0.0.1:8080) ──▶ /var/lib/skyvult/skyvult.db
                           └─ everything else ─▶ the built front end (/opt/skyvult/current/web)
```

- **Caddy** gets and renews the HTTPS certificate itself, serves the website files (already
  compressed by the build), and passes the API and live feeds to the Go server.
- **The Go server** is one self-contained program (no Go or Node needed on the server). systemd
  starts it on boot and restarts it if it stops. It only listens on 127.0.0.1, so it can't be
  reached except through Caddy.
- **Only one copy runs at a time.** The rounds' clock lives in memory and the data in one SQLite
  file. Grow by moving to a bigger server, not by adding servers.
- **Backups:** every night at 03:30 GMT a copy of the database is saved in `/var/lib/skyvult/backups`
  (kept 14 days). Those are on the same disk, so also turn on your provider's backups (step 1).

| On the server | What |
|---|---|
| `/etc/skyvult/skyvult.env` | settings and secret keys (root and the service only) |
| `/var/lib/skyvult/skyvult.db` | the database: every account, point and message |
| `/var/lib/skyvult/backups/` | nightly copies |
| `/opt/skyvult/releases/…` | the last 5 releases; `/opt/skyvult/current` points at the live one |
| `/etc/caddy/Caddyfile` | from `deploy/Caddyfile` |

## First time

### 1. Make an SSH key (on your computer, once)
```sh
ssh-keygen -t ed25519 -C "skyvult deploy"      # press Enter to accept the file name; set a passphrase
cat ~/.ssh/id_ed25519.pub                       # this public line is what you paste into the provider
```

### 2. Rent the VPS
- **Image:** Ubuntu 24.04 LTS. **Size:** 2 GB RAM, 1–2 CPUs, 20 GB+ disk is plenty to start.
- **Location:** London, Paris or Frankfurt (closest common locations to Ghana, Senegal and Côte d'Ivoire).
- **SSH key:** paste the public key from step 1. Choose key login, not a password.
- **Backups:** turn on the provider's automatic backups/snapshots (a small extra charge).
  This is your off-site copy if the disk or server is lost.
- Note the server's **IPv4 address** (and IPv6 if it has one).
- If you pick an **ARM** server (e.g. Hetzner CAX), add `GOARCH=arm64` in step 4.

### 3. Point the domain at it
At the company where you bought skyvult.com, in its DNS settings:

| Type | Name | Value |
|---|---|---|
| A | `@` (skyvult.com) | the server's IPv4 |
| A | `www` | the server's IPv4 |
| AAAA | `@` and `www` | the server's IPv6 (only if it has one) |

Remove any other A/AAAA records for `@` and `www` (parking pages). Changes can take from minutes
to a few hours; `dig +short skyvult.com` shows the server's address once it's done. Caddy can only
get the certificate after this.

### 4. Tell the deploy script where the server is
Create `deploy/.env.deploy` (git ignores it):
```sh
SKYVULT_HOST=root@203.0.113.10       # your server's IP
# GOARCH=arm64                        # only for an ARM server
# VITE_GOOGLE_CLIENT_ID=…             # once Google sign-in is set up (see below)
```
Log in once by hand so your computer learns the server's fingerprint: `ssh root@203.0.113.10`,
answer `yes`, then `exit`.

### 5. Set up the server
```sh
./deploy/deploy.sh setup
```
This updates the system and turns on automatic security updates. It also opens only SSH, HTTP and
HTTPS in the firewall, installs Caddy, creates the `skyvult` service user and folders, writes the
settings file with a freshly generated `SKYVULT_SECRET`, and installs the services. It's safe to run again.

### 6. Fill in the settings
```sh
ssh root@203.0.113.10
nano /etc/skyvult/skyvult.env
```
At least set `SKYVULT_ADMIN_EMAILS` to the email you'll sign up with. Add the email (Emailit or
Resend), BMS and Google keys when you have them. Anything left empty is simply switched off.
Never put these keys in the repo (`.env.example` stays empty).

### 7. Ship it
```sh
./deploy/deploy.sh release
```
This runs the tests and lint, builds the front end and the server, uploads them, and switches over.
If the new release doesn't start within 10 seconds, it switches back to the previous one by itself.
Then open **https://skyvult.com** and create your account with the admin email.

## Every day

| Command | Does |
|---|---|
| `./deploy/deploy.sh release` | ship the current code (about 2 s of downtime; picks in an unfinished round are refunded) |
| `./deploy/deploy.sh rollback` | go back to the previous release |
| `./deploy/deploy.sh status` | is it running, plus the last log lines |
| `./deploy/deploy.sh logs` | follow the log live |
| `./deploy/deploy.sh backup` | take a backup now and download it to `backups/` (git ignores it; it holds player data) |

After editing `/etc/skyvult/skyvult.env` on the server: `systemctl restart skyvult`.

## Connecting the outside services
- **Google sign-in:** in Google Cloud Console → APIs & Services → Credentials, create an *OAuth
  client ID* of type *Web application*. Under *Authorized JavaScript origins* add `https://skyvult.com`
  (and `http://localhost:5173` for development). Put the ID in `GOOGLE_CLIENT_ID` on the server
  and in `VITE_GOOGLE_CLIENT_ID` in `deploy/.env.deploy`, then `release`.
- **Emailit:** verify the sending domain `mail.skyvult.com` (Emailit gives you DNS records to add).
  Set the webhook URL to `https://skyvult.com/api/webhooks/emailit` and copy its signing secret into
  `EMAILIT_WEBHOOK_SECRET`. Send a test from Admin → Notifications.
- **Or Resend** instead of Emailit: set `RESEND_API_KEY` and `RESEND_FROM` (on a domain verified
  in Resend) and leave `EMAILIT_API_KEY` empty. Resend's bounce webhook isn't connected yet, so
  bounced addresses aren't blocked automatically.
- **Telegram alerts:** put `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID` in the settings, restart,
  then check it with the same settings the service uses:
  `systemd-run --pipe --wait -p EnvironmentFile=/etc/skyvult/skyvult.env -p User=skyvult /opt/skyvult/current/skyvult alert-test`.
  You'll get support messages, investor
  enquiries, reported messages, server errors, "server started" after each release, and a summary
  at 07:00 GMT.
- **BMS:** the sender ID `Skyvult` has to be approved before texts go out.

## Restoring a backup
```sh
ssh root@203.0.113.10
systemctl stop skyvult
cd /var/lib/skyvult
mv skyvult.db skyvult.db.broken; rm -f skyvult.db-wal skyvult.db-shm
gunzip -c backups/skyvult-YYYYMMDD-HHMM.db.gz > skyvult.db      # pick the file
chown skyvult:skyvult skyvult.db && chmod 600 skyvult.db
systemctl start skyvult
```
Anything after that backup's time is lost, so restore the most recent good one.

## Security checklist
- Log in with SSH keys only. Most providers set this up when you add a key at creation; check
  that `sshd -T | grep passwordauthentication` says `no`.
- Port 8080 isn't open to the internet (the firewall allows 22, 80 and 443 only, and the server
  binds to 127.0.0.1).
- The settings file is readable only by root and the service. Don't copy it anywhere else.
