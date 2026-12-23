#!/usr/bin/env bash
# Builds plannerd and installs it on the server, with the settings in .env.
#
# Usage: deploy.sh [--new-database]
#
# --new-database is for the first deploy, when there's no backup to restore.
set -euo pipefail
cd "$(dirname "$0")"

fail() { echo "deploy: $*" >&2; exit 1; }

case "$*" in
"" | --new-database) ;;
*) fail "unknown arguments: $*" ;;
esac
[[ -f .env ]] || fail "copy deploy/.env.example to deploy/.env and fill it in"
source .env

for name in DOMAIN SIGNUP_CODE CLOUDFLARE_ACCOUNT_ID BACKUP_BUCKET \
  BACKUP_ACCESS_KEY_ID BACKUP_SECRET_ACCESS_KEY BACKUP_ENCRYPTION_KEY; do
  [[ -n "${!name:-}" ]] || fail "$name isn't set in deploy/.env"
done

server="root@${SSH_HOST:-$DOMAIN}"
remote() { ssh -o StrictHostKeyChecking=accept-new -o ConnectTimeout=15 "$server" "$@"; }

echo "Connecting to $server"
# A new server is still installing packages.
remote 'cloud-init status --wait >/dev/null || [ $? = 2 ]' || fail "the server isn't ready, see: ssh $server cloud-init status --long"
case "$(remote uname -m)" in
aarch64) arch=arm64 ;;
x86_64) arch=amd64 ;;
*) fail "the server has an unknown architecture" ;;
esac

umask 077
files=$(mktemp -d)
trap 'rm -rf "$files"' EXIT
cp server/* "$files"

echo "Building plannerd for linux/$arch"
(cd .. && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags="-s -w" -o "$files/plannerd" ./cmd/plannerd)

# setting prints a line for systemd's EnvironmentFile.
setting() {
  case "$2" in *"'"* | *$'\n'*) fail "the value for $1 can't have quotes or more than one line" ;; esac
  printf "%s='%s'\n" "$1" "$2"
}
{
  setting PLANNERD_URL "https://$DOMAIN"
  setting PLANNERD_PASSKEY_DOMAIN "${PASSKEY_DOMAIN:-}"
  setting PLANNERD_SIGNUP_CODE "$SIGNUP_CODE"
  if [[ -n "${OTLP_ENDPOINT:-}" ]]; then
    setting OTEL_EXPORTER_OTLP_ENDPOINT "$OTLP_ENDPOINT"
    setting OTEL_EXPORTER_OTLP_HEADERS "${OTLP_HEADERS:-}"
  fi
} >"$files/plannerd.env"
{
  setting BACKUP_ENDPOINT "${BACKUP_ENDPOINT:-https://$CLOUDFLARE_ACCOUNT_ID.r2.cloudflarestorage.com}"
  setting BACKUP_BUCKET "$BACKUP_BUCKET"
  setting BACKUP_ACCESS_KEY_ID "$BACKUP_ACCESS_KEY_ID"
  setting BACKUP_SECRET_ACCESS_KEY "$BACKUP_SECRET_ACCESS_KEY"
  setting BACKUP_ENCRYPTION_KEY "$BACKUP_ENCRYPTION_KEY"
} >"$files/litestream.env"
setting PLANNERD_DOMAIN "$DOMAIN" >"$files/caddy.env"

COPYFILE_DISABLE=1 tar --no-xattrs -C "$files" -cf - . | remote '
  set -e
  umask 077
  files=$(mktemp -d)
  trap "rm -rf \"$files\"" EXIT
  tar -C "$files" -xf - --no-same-owner
  bash "$files/install.sh" '"$*"

# The first time, Caddy has to get a certificate.
echo "Checking https://$DOMAIN"
curl -fsS -o /dev/null --retry 12 --retry-delay 5 --retry-all-errors --max-time 10 "https://$DOMAIN/healthz" ||
  fail "plannerd is running, but https://$DOMAIN doesn't work, see: ssh $server journalctl -u caddy"
echo "Deployed to https://$DOMAIN"
