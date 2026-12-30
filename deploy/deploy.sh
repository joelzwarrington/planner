#!/usr/bin/env bash
# Builds plannerd and installs it on a server.
#
# Usage: deploy.sh [--new-database]
#        deploy.sh <ssh-host> [https://address]
#
# Without a host, it's the server that infra.sh made, with the settings in .env.
# --new-database is for its first deploy, when there's no backup to restore.
#
# With a host, it's any Linux computer that SSH can connect to. It runs as the user
# that SSH logs in as, and doesn't need .env. The address is where your own proxy
# serves plannerd. Without one, it's the address from the last deploy, or else
# Tailscale serves it to only your Tailscale network.
set -euo pipefail
cd "$(dirname "$0")"

fail() { echo "deploy: $*" >&2; exit 1; }

host= url=
case "$*" in
"" | --new-database) ;;
-*) fail "unknown arguments: $*" ;;
*)
  [[ $# -le 2 ]] || fail "unknown arguments: $*"
  host=$1 url=${2:-}
  [[ -z $url || $url =~ ^https://[a-z0-9.-]+(:[0-9]+)?$ ]] || fail "the address must be like https://planner.example.com"
  ;;
esac

if [[ -n $host ]]; then
  server=$host
else
  [[ -f .env ]] || fail "copy deploy/.env.example to deploy/.env and fill it in"
  source .env

  for name in DOMAIN SIGNUP_CODE CLOUDFLARE_ACCOUNT_ID BACKUP_BUCKET \
    BACKUP_ACCESS_KEY_ID BACKUP_SECRET_ACCESS_KEY BACKUP_ENCRYPTION_KEY; do
    [[ -n "${!name:-}" ]] || fail "$name isn't set in deploy/.env"
  done
  server="root@${SSH_HOST:-$DOMAIN}"
fi

remote() { ssh -o StrictHostKeyChecking=accept-new -o ConnectTimeout=15 "$server" "$@"; }

# upload copies $files to the server and runs its install.sh with the arguments.
upload() {
  COPYFILE_DISABLE=1 tar --no-xattrs -C "$files" -cf - . | remote "bash -c '"'
    set -e
    umask 077
    files=$(mktemp -d)
    trap "rm -rf \"$files\"" EXIT
    tar -C "$files" -xf - --no-same-owner
    bash "$files/install.sh" '"$*'"
}

echo "Connecting to $server"
if [[ -n $host ]]; then
  [[ "$(remote uname -s)" == Linux ]] || fail "couldn't connect to $server, or it isn't running Linux"
  tailscale=
  if [[ -z $url ]]; then
    url=$(remote 'sed -n "s/^ExecStart=.* --url \([^ ]*\).*/\1/p" ~/.config/systemd/user/plannerd.service 2>/dev/null || true')
    # Tailscale's address is looked up each time, to notice if it changed.
    if [[ -z $url || $url == *.ts.net ]]; then
      tailscale=1
      status=$(remote tailscale status --self --peers=false --json) ||
        fail "Tailscale isn't running on $server. To use your own proxy instead, add its address: deploy.sh $host https://planner.example.com"
      name=$(sed -n 's/^ *"DNSName": *"\([a-z0-9.-]*\)\.".*/\1/p' <<<"$status" | head -n 1)
      [[ -n $name ]] || fail "$server doesn't have a name in Tailscale, so turn on MagicDNS"
      url=https://$name
    fi
  fi
else
  # A new server is still installing packages.
  remote 'cloud-init status --wait >/dev/null || [ $? = 2 ]' || fail "the server isn't ready, see: ssh $server cloud-init status --long"
fi
case "$(remote uname -m)" in
aarch64) arch=arm64 ;;
x86_64) arch=amd64 ;;
*) fail "the server has an unknown architecture" ;;
esac

umask 077
files=$(mktemp -d)
trap 'rm -rf "$files"' EXIT
if [[ -n $host ]]; then cp user/* "$files"; else cp server/* "$files"; fi

echo "Building plannerd for linux/$arch"
(cd .. && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags="-s -w" -o "$files/plannerd" ./cmd/plannerd)

if [[ -n $host ]]; then
  upload "$url"

  # This and Tailscale Serve need root, but only the first time.
  if [[ "$(remote 'loginctl show-user "$(id -un)" --property=Linger')" != Linger=yes ]]; then
    echo "Letting plannerd run while you're logged out, which needs sudo"
    ssh -t "$server" 'sudo loginctl enable-linger "$(id -un)"'
  fi
  hint="Check that your proxy forwards it to localhost:8080 on $server"
  if [[ -n $tailscale ]]; then
    hint="Check that this computer is connected to Tailscale"
    serve=$(remote tailscale serve status)
    case "$serve" in
    *"proxy http://127.0.0.1:8080"*) ;;
    *"No serve config"*)
      echo "Adding plannerd to Tailscale Serve, which needs sudo"
      ssh -t "$server" sudo tailscale serve --bg 8080
      ;;
    *) fail "plannerd is running, but Tailscale Serve is already used for something else on $server, see: ssh $server tailscale serve status" ;;
    esac
  fi

  # The first time, there might not be a certificate yet.
  echo "Checking $url"
  curl -fsS -o /dev/null --retry 6 --retry-delay 5 --retry-all-errors --max-time 20 "$url/healthz" ||
    fail "plannerd is running, but $url doesn't work from here. $hint"
  echo "Deployed to $url"
  exit
fi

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

upload "$@"

# The first time, Caddy has to get a certificate.
echo "Checking https://$DOMAIN"
curl -fsS -o /dev/null --retry 12 --retry-delay 5 --retry-all-errors --max-time 10 "https://$DOMAIN/healthz" ||
  fail "plannerd is running, but https://$DOMAIN doesn't work, see: ssh $server journalctl -u caddy"
echo "Deployed to https://$DOMAIN"
