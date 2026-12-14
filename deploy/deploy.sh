#!/usr/bin/env bash
# Run from your computer, in the repo. Talks to the VPS over SSH.
#
#   ./deploy/deploy.sh setup      one-time: prepare a fresh Ubuntu 24.04 VPS (Caddy, firewall, service)
#   ./deploy/deploy.sh release    check, build and ship the current code; rolls back by itself if it won't start
#   ./deploy/deploy.sh rollback   go back to the previous release
#   ./deploy/deploy.sh status     service state and the last 30 log lines
#   ./deploy/deploy.sh logs       follow the server log (Ctrl-C to stop)
#   ./deploy/deploy.sh backup     take a backup now and download it to ./backups/
#
# Settings: deploy/.env.deploy (git ignores it), or the environment:
#   SKYVULT_HOST=root@203.0.113.10        the VPS (SSH key login)
#   VITE_GOOGLE_CLIENT_ID=…               optional; the same value as GOOGLE_CLIENT_ID on the server
#   GOARCH=amd64                          arm64 for ARM servers (e.g. Hetzner CAX)
#   SKIP_CHECKS=1                         skip tests and lint (not recommended)
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
[ -f "$root/deploy/.env.deploy" ] && . "$root/deploy/.env.deploy"
: "${SKYVULT_HOST:?Set SKYVULT_HOST (e.g. root@203.0.113.10) in deploy/.env.deploy}"
GOARCH=${GOARCH:-amd64}
export PATH="$HOME/.local/go/bin:$HOME/go/bin:$PATH"
[ -s "$HOME/.nvm/nvm.sh" ] && . "$HOME/.nvm/nvm.sh" >/dev/null
on_server() { ssh -o BatchMode=yes "$SKYVULT_HOST" "$@"; }

case "${1:-}" in
setup)
  tar -C "$root/deploy" -czf - setup-server.sh Caddyfile skyvult.service skyvult-backup.service skyvult-backup.timer |
    on_server 'set -e; d=$(mktemp -d); tar -xzf - -C "$d"; bash "$d/setup-server.sh"; rm -rf "$d"'
  ;;

release)
  if [ -z "${SKIP_CHECKS:-}" ]; then
    echo "== Checks"
    (cd "$root/server" && go vet ./... && go test ./...)
    (cd "$root/frontend" && npm run lint)
  fi
  [ -n "$(git -C "$root" status --porcelain)" ] && echo "Note: shipping uncommitted changes"
  name=$(date -u +%Y%m%d-%H%M%S)-$(git -C "$root" rev-parse --short HEAD)
  out=$(mktemp -d)
  trap 'rm -rf "$out"' EXIT

  echo "== Building $name"
  (cd "$root/frontend" && VITE_API_URL=same-origin VITE_GOOGLE_CLIENT_ID="${VITE_GOOGLE_CLIENT_ID:-}" npm run build >/dev/null)
  mkdir -p "$out/$name"
  cp -r "$root/frontend/dist" "$out/$name/web"
  (cd "$root/server" && CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" go build -trimpath -ldflags="-s -w" -o "$out/$name/skyvult" ./cmd/skyvult)

  echo "== Uploading"
  tar -C "$out" -czf - "$name" | on_server "tar -xzf - -C /opt/skyvult/releases"

  echo "== Switching over"
  on_server bash -s -- "$name" <<'REMOTE'
set -euo pipefail
name=$1; cd /opt/skyvult
prev=$(readlink current || true)
# Keep the previous release's hashed files: players with the old page open can still load them.
[ -n "$prev" ] && cp -rn "$prev/web/assets/." "releases/$name/web/assets/" 2>/dev/null || true
ln -sfn "releases/$name" current.new && mv -T current.new current
systemctl restart skyvult
for i in $(seq 1 20); do
  curl -fsS http://127.0.0.1:8080/api/health >/dev/null 2>&1 && { echo "Live: $name"; ls -1dt releases/* | tail -n +6 | xargs -r rm -rf; exit 0; }
  sleep 0.5
done
echo "The new release didn't start. Last log lines:"; journalctl -u skyvult -n 20 --no-pager
if [ -n "$prev" ]; then
  ln -sfn "$prev" current.new && mv -T current.new current && systemctl restart skyvult
  echo "Rolled back to $prev"
fi
exit 1
REMOTE
  ;;

rollback)
  on_server bash -s <<'REMOTE'
set -euo pipefail
cd /opt/skyvult
cur=$(readlink current)
prev=$(ls -1dt releases/* | grep -vx "$cur" | head -1)
[ -n "$prev" ] || { echo "No earlier release kept"; exit 1; }
ln -sfn "$prev" current.new && mv -T current.new current
systemctl restart skyvult
echo "Now running $prev (was $cur)"
REMOTE
  ;;

status)
  on_server 'readlink /opt/skyvult/current; systemctl --no-pager status skyvult | head -5; journalctl -u skyvult -n 30 --no-pager'
  ;;

logs)
  ssh -t "$SKYVULT_HOST" 'journalctl -u skyvult -f'
  ;;

backup)
  mkdir -p "$root/backups"
  on_server 'systemctl start skyvult-backup.service && ls -1t /var/lib/skyvult/backups/*.gz | head -1' | while read -r f; do
    scp "$SKYVULT_HOST:$f" "$root/backups/" && echo "Saved backups/$(basename "$f")"
  done
  ;;

*)
  sed -n '2,16p' "$0" | sed 's/^# \{0,1\}//'
  exit 1
  ;;
esac
