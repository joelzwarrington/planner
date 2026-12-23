#!/usr/bin/env bash
# Runs OpenTofu with the settings in .env, to create or change the server, its
# address and the bucket for backups.
set -euo pipefail
cd "$(dirname "$0")"

[[ -f .env ]] || { echo "infra: copy deploy/.env.example to deploy/.env and fill it in" >&2; exit 1; }
source .env

for name in DOMAIN HCLOUD_TOKEN SERVER_TYPE SERVER_LOCATION SSH_PUBLIC_KEY_FILE SSH_ALLOWED_IPS \
  CLOUDFLARE_API_TOKEN CLOUDFLARE_ACCOUNT_ID CLOUDFLARE_ZONE_ID \
  STATE_BUCKET STATE_ACCESS_KEY_ID STATE_SECRET_ACCESS_KEY BACKUP_BUCKET; do
  [[ -n "${!name:-}" ]] || { echo "infra: $name isn't set in deploy/.env" >&2; exit 1; }
done

export HCLOUD_TOKEN CLOUDFLARE_API_TOKEN
export AWS_ACCESS_KEY_ID="$STATE_ACCESS_KEY_ID" AWS_SECRET_ACCESS_KEY="$STATE_SECRET_ACCESS_KEY"
unset AWS_PROFILE AWS_SESSION_TOKEN
TF_VAR_ssh_public_key=$(cat "$SSH_PUBLIC_KEY_FILE")
export TF_VAR_ssh_public_key
export TF_VAR_domain="$DOMAIN"
export TF_VAR_server_type="$SERVER_TYPE"
export TF_VAR_server_location="$SERVER_LOCATION"
export TF_VAR_ssh_allowed_ips="$SSH_ALLOWED_IPS"
export TF_VAR_cloudflare_account_id="$CLOUDFLARE_ACCOUNT_ID"
export TF_VAR_cloudflare_zone_id="$CLOUDFLARE_ZONE_ID"
export TF_VAR_state_bucket="$STATE_BUCKET"
export TF_VAR_backup_bucket="$BACKUP_BUCKET"

tofu init -input=false
tofu "${@:-apply}"
