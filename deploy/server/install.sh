#!/usr/bin/env bash
# Installs or updates everything on the server. deploy.sh uploads this directory,
# plannerd and the settings, then runs it as root.
set -euo pipefail
cd "$(dirname "$0")"

litestream_version=0.5.21
litestream_sha256_arm64=4cba95357dfc752e85cc2a1346246553aa8a9c23031e9cf6b5ba0fd610fd6a4f
litestream_sha256_x86_64=af7f16bf7d5783e464c4d52375c46081ad0b91dd69430f2defeae30fb96c26fd

data=/var/lib/plannerd
db=$data/plannerd.db
backups=$data/backups
previous=/usr/local/lib/plannerd/previous

fail() { echo "install: $*" >&2; exit 1; }

# as_litestream runs a program with Litestream's user and settings.
as_litestream() {
  systemd-run --quiet --wait --pipe --collect -p User=plannerd -p UMask=0077 \
    -p EnvironmentFile=/etc/plannerd/litestream.env "$@"
}

healthy() {
  for _ in {1..20}; do
    sleep 1
    curl -fsS -o /dev/null --max-time 5 http://127.0.0.1:8080/healthz 2>/dev/null && return
  done
  return 1
}

exec 9>/run/lock/plannerd-install
flock -n 9 || fail "another deploy is running"

id plannerd &>/dev/null || useradd --system --home-dir "$data" --shell /usr/sbin/nologin plannerd
install -d -m 0755 /etc/plannerd /etc/systemd/system/caddy.service.d
install -d -m 0755 /usr/local/lib/plannerd
install -d -m 0700 -o plannerd -g plannerd "$data" "$backups"

if [[ "$(dpkg-query -W -f '${Version}' litestream 2>/dev/null)" != "$litestream_version" ]]; then
  echo "Installing Litestream $litestream_version"
  case "$(uname -m)" in
  aarch64) arch=arm64 sha256=$litestream_sha256_arm64 ;;
  x86_64) arch=x86_64 sha256=$litestream_sha256_x86_64 ;;
  *) fail "there's no Litestream for $(uname -m)" ;;
  esac
  curl -fsSL --retry 3 -o litestream.deb \
    "https://github.com/benbjohnson/litestream/releases/download/v$litestream_version/litestream-$litestream_version-linux-$arch.deb"
  echo "$sha256  litestream.deb" | sha256sum --check --quiet
  dpkg --install litestream.deb >/dev/null
fi

(set -a && . ./caddy.env && caddy validate --config Caddyfile --adapter caddyfile &>caddy.log) || { cat caddy.log >&2; fail "the Caddyfile is wrong"; }

install -m 0600 litestream.env caddy.env /etc/plannerd
install -m 0644 litestream.yml Caddyfile /etc/plannerd
install -m 0644 litestream.service /etc/systemd/system
install -m 0755 plannerd-restore /usr/local/sbin
install -m 0644 caddy.conf /etc/systemd/system/caddy.service.d/plannerd.conf

if [[ ! -e $db ]]; then
  echo "Restoring the database"
  systemctl stop plannerd litestream 2>/dev/null || true
  options=() hint=" If there's no backup yet, run: task deploy -- --new-database"
  [[ "${1:-}" == --new-database ]] && options=(-if-replica-exists) hint=
  as_litestream litestream restore -config /etc/plannerd/litestream.yml -integrity-check quick "${options[@]}" "$db" ||
    fail "the database couldn't be restored.$hint"
  if [[ ! -e $db ]]; then
    echo "There's no backup, so starting with a new database"
    install -m 0600 -o plannerd -g plannerd /dev/null "$db"
  fi
fi

# What's needed to go back, if the new version doesn't start.
files=(/usr/local/bin/plannerd /etc/systemd/system/plannerd.service /etc/plannerd/plannerd.env)
rm -rf "$previous"
backup=
if [[ -e ${files[0]} ]]; then
  backup=$backups/$(date -u +%Y%m%dT%H%M%SZ).db
  echo "Backing up to $backup"
  runuser -u plannerd -- "${files[0]}" backup --db "$db" "$backup"
  find "$backups" -name '*.db' | sort | head -n -5 | xargs -r rm --
  install -d -m 0700 "$previous"
  cp -a "${files[@]}" "$previous"
fi

echo "Starting plannerd"
# Renamed into place, as a program that's running can't be written to.
install -m 0755 plannerd /usr/local/bin/plannerd.new
mv /usr/local/bin/plannerd.new "${files[0]}"
install -m 0644 plannerd.service "${files[1]}"
install -m 0600 plannerd.env "${files[2]}"
systemctl daemon-reload
systemctl enable --quiet plannerd litestream caddy
systemctl restart plannerd || true
if ! healthy; then
  journalctl -u plannerd -n 20 --no-pager >&2
  [[ -n $backup ]] || fail "plannerd didn't start"
  echo "Going back to the previous version" >&2
  for file in "${files[@]}"; do
    cp -a "$previous/$(basename "$file")" "$file.new"
    mv "$file.new" "$file"
  done
  systemctl daemon-reload
  systemctl restart plannerd || true
  healthy || fail "the previous version doesn't start either. If the new one changed the database, run: plannerd-restore $backup"
  fail "the new version didn't start, so the previous one is running again"
fi

systemctl restart litestream
systemctl restart caddy

echo "Checking backups"
for attempt in {1..10}; do
  sleep 1
  as_litestream litestream sync -wait -timeout 60 -socket /run/litestream/litestream.sock "$db" >sync.log 2>&1 && break
  if [[ $attempt == 10 ]]; then
    cat sync.log >&2
    journalctl -u litestream -n 20 --no-pager >&2
    fail "plannerd is running, but its database isn't being backed up"
  fi
done
