#!/usr/bin/env bash
# One-time setup of a fresh Ubuntu 24.04 VPS for Skyvult. Runs ON the server as root; deploy.sh
# copies it up and runs it for you (./deploy/deploy.sh setup). Safe to run again: it never
# overwrites /etc/skyvult/skyvult.env or the database.
set -euo pipefail

[ "$(id -u)" = 0 ] || { echo "Run as root"; exit 1; }
here=$(cd "$(dirname "$0")" && pwd)
export DEBIAN_FRONTEND=noninteractive

echo "== System updates, firewall, automatic security updates"
apt-get update -q
apt-get upgrade -yq
apt-get install -yq ufw unattended-upgrades curl gnupg debian-keyring debian-archive-keyring apt-transport-https
dpkg-reconfigure -fnoninteractive unattended-upgrades
ufw allow OpenSSH
ufw allow 80/tcp
ufw allow 443/tcp
ufw allow 443/udp   # HTTP/3
ufw --force enable

echo "== SSH: keys only, and ban addresses that keep failing"
# 10- sorts before the image's 50-cloud-init.conf, and sshd keeps the first value it reads.
cat > /etc/ssh/sshd_config.d/10-skyvult.conf <<'SSHD'
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin prohibit-password
MaxAuthTries 3
LoginGraceTime 20
X11Forwarding no
SSHD
sshd -t
systemctl reload ssh
apt-get install -yq fail2ban
cat > /etc/fail2ban/jail.d/skyvult.local <<'JAIL'
[sshd]
enabled  = true
backend  = systemd
maxretry = 5
findtime = 10m
bantime  = 1h
bantime.increment = true
JAIL
systemctl enable --now fail2ban
systemctl restart fail2ban

echo "== Caddy (HTTPS + web server), from Caddy's official package repository"
if ! command -v caddy >/dev/null; then
  curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor --yes -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
  curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' > /etc/apt/sources.list.d/caddy-stable.list
  apt-get update -q
  apt-get install -yq caddy
fi

echo "== Skyvult user and folders"
id skyvult >/dev/null 2>&1 || useradd --system --home /var/lib/skyvult --shell /usr/sbin/nologin skyvult
install -d -m 0755 /opt/skyvult /opt/skyvult/releases
install -d -m 0700 -o skyvult -g skyvult /var/lib/skyvult /var/lib/skyvult/backups
install -d -m 0750 -o root -g skyvult /etc/skyvult

if [ ! -f /etc/skyvult/skyvult.env ]; then
  echo "== Creating /etc/skyvult/skyvult.env (fill in the keys, then: systemctl restart skyvult)"
  umask 027
  cat > /etc/skyvult/skyvult.env <<EOF
# Skyvult settings. Readable only by root and the skyvult service. After editing: systemctl restart skyvult
SKYVULT_ADDR=127.0.0.1:8080
SKYVULT_DB=/var/lib/skyvult/skyvult.db
SKYVULT_PUBLIC_URL=https://skyvult.com
SKYVULT_TRUST_PROXY=1
# Signs unsubscribe links and phone codes. Generated here; keep it secret and don't change it.
SKYVULT_SECRET=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')
# Comma-separated emails that get the admin role when they sign up or sign in.
SKYVULT_ADMIN_EMAILS=

# Email (Emailit). Without a key, emails are skipped and shown as such in Admin → Notifications.
EMAILIT_API_KEY=
EMAIL_FROM=Skyvult <hello@mail.skyvult.com>
EMAIL_REPLY_TO=support@skyvult.com
EMAILIT_WEBHOOK_SECRET=

# SMS (BMS Africa / mNotify).
BMS_API_KEY=
BMS_SENDER_ID=Skyvult

# Google sign-in: the OAuth web client ID (the same value goes in VITE_GOOGLE_CLIENT_ID at deploy time).
GOOGLE_CLIENT_ID=
EOF
  chown root:skyvult /etc/skyvult/skyvult.env
  chmod 0640 /etc/skyvult/skyvult.env
fi

echo "== Services"
install -m 0644 "$here/skyvult.service" "$here/skyvult-backup.service" "$here/skyvult-backup.timer" /etc/systemd/system/
install -d -m 0755 /var/log/caddy
chown caddy:caddy /var/log/caddy
install -m 0644 "$here/Caddyfile" /etc/caddy/Caddyfile
caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
# validate runs as root and may create the log file as root: hand it back to Caddy.
chown -R caddy:caddy /var/log/caddy
systemctl daemon-reload
systemctl enable skyvult.service skyvult-backup.timer
systemctl start skyvult-backup.timer
systemctl reload-or-restart caddy

echo
echo "Setup done. Next:"
echo "  1. Fill in the keys:   nano /etc/skyvult/skyvult.env"
echo "  2. From your computer: ./deploy/deploy.sh release"
