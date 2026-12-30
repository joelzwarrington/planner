#!/usr/bin/env bash
# Installs or updates plannerd as a service of the user that runs this, without
# root. deploy.sh uploads this directory and plannerd, then runs it with the
# address that users connect to.
set -euo pipefail
cd "$(dirname "$0")"

url=$1
bin=$HOME/.local/bin/plannerd
unit=$HOME/.config/systemd/user/plannerd.service
data=$HOME/.local/state/plannerd
db=$data/plannerd.db
backups=$data/backups
previous=$data/previous

# It's not always set over SSH, and systemctl --user needs it.
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"

fail() { echo "install: $*" >&2; exit 1; }

healthy() {
  for _ in {1..20}; do
    sleep 1
    systemctl --user is-active --quiet plannerd &&
      curl -fsS -o /dev/null --max-time 5 http://127.0.0.1:8080/healthz 2>/dev/null && return
  done
  return 1
}

if [[ -e $unit ]]; then
  old=$(sed -n 's/^ExecStart=.* --url \([^ ]*\).*/\1/p' "$unit")
  [[ -z $old || $old == "$url" ]] ||
    fail "plannerd is at $old, not $url. Passkeys only work with the old address. To change it anyway, edit --url in $unit"
fi
if ! systemctl --user is-active --quiet plannerd && curl -s -o /dev/null --max-time 5 http://127.0.0.1:8080; then
  fail "something else is using port 8080"
fi

install -d -m 0755 "$(dirname "$bin")" "$(dirname "$unit")"
install -d -m 0700 "$data" "$backups"

# What's needed to go back, if the new version doesn't start.
rm -rf "$previous"
backup=
if [[ -e $bin && -e $unit ]]; then
  if [[ -s $db ]]; then
    backup=$backups/$(date -u +%Y%m%dT%H%M%SZ).db
    echo "Backing up to $backup"
    "$bin" backup --db "$db" "$backup"
    find "$backups" -name '*.db' | sort -r | tail -n +6 | while read -r file; do rm -- "$file"; done
  fi
  install -d -m 0700 "$previous"
  cp -p "$bin" "$unit" "$previous"
fi

echo "Starting plannerd"
# Renamed into place, as a program that's running can't be written to.
install -m 0755 plannerd "$bin.new"
mv "$bin.new" "$bin"
sed "s|@URL@|$url|" plannerd.service >"$unit"
systemctl --user daemon-reload
systemctl --user enable --quiet plannerd
systemctl --user restart plannerd || true
if ! healthy; then
  journalctl --user -u plannerd -n 20 --no-pager >&2 || true
  [[ -d $previous ]] || fail "plannerd didn't start"
  echo "Going back to the previous version" >&2
  cp -p "$previous/plannerd" "$bin.new"
  mv "$bin.new" "$bin"
  cp -p "$previous/plannerd.service" "$unit"
  systemctl --user daemon-reload
  systemctl --user restart plannerd || true
  healthy || fail "the previous version doesn't start either.${backup:+ If the new one changed the database, restore $backup}"
  fail "the new version didn't start, so the previous one is running again"
fi
