# Deploying plannerd

Runs [plannerd](../cmd/plannerd/README.md) on a Hetzner Cloud server, with [Caddy](https://caddyserver.com) for HTTPS and [Litestream](https://litestream.io) to back up the database to Cloudflare R2 every second. Telemetry can go to Grafana Cloud.

- `task infra` creates or changes the server, its addresses, firewall and DNS records, and the bucket for backups. It shows what it will do, and asks first.
- `task deploy` runs the checks, then builds plannerd and installs it with its settings on the server. plannerd is briefly unavailable while it restarts. If the new version doesn't start, the previous one comes back.

To use a Linux computer that you already have, see [On your own computer](#on-your-own-computer). The rest of this page is about the server on Hetzner.

## On your own computer

```sh
task deploy -- my-server
```

This installs plannerd on any Linux computer with systemd that you can connect to with `ssh my-server`, and prints its address. You don't need `.env` or to log in as root. The first time, it asks for your password for `sudo`, to keep plannerd running while you're logged out.

plannerd needs an address with HTTPS. Passkeys belong to it, so choose one that you'll keep.

- **With [Tailscale](https://tailscale.com)**, which is the default, it's the computer's name there, and only devices in your Tailscale network can reach it. Turn on MagicDNS and HTTPS certificates in Tailscale's settings.
- **With your own proxy**, such as Caddy, nginx or Cloudflare Tunnel, add the address the first time: `task deploy -- my-server https://planner.example.com`. Have the proxy on that computer forward it to `localhost:8080` and set `X-Forwarded-For`.

Then:

- Anyone who can reach the address can create an account. To need a signup code, put `PLANNERD_SIGNUP_CODE=choose-a-secret` in `~/.config/plannerd/plannerd.env` on the computer and deploy again.
- The database is in `~/.local/state/plannerd`, with backups from before each of the last 5 deploys. Nothing copies them to another computer.

For its logs, run `ssh my-server journalctl --user -u plannerd -f`.

## First time

You need [Task](https://taskfile.dev), Go and [OpenTofu](https://opentofu.org) (`brew install opentofu`), and a domain that uses Cloudflare's DNS.

1. Copy `.env.example` to `.env`. Everything below goes in there.
2. In Hetzner Cloud, create a project and a read and write API token.
3. In Cloudflare, create an API token with the permissions _Zone, DNS, Edit_ for your domain and _Account, Workers R2 Storage, Edit_.
4. In Cloudflare R2, create a bucket for OpenTofu's state, and an R2 API token that can read and write objects in only that bucket.
5. In Grafana Cloud, find the OpenTelemetry endpoint and headers for your stack. The headers look like `Authorization=Basic%20...`.
6. Choose a signup code and a key to encrypt backups with. **Save a copy of `.env` in your password manager**, as backups can't be read without that key.
7. Run `task infra`.
8. In Cloudflare R2, create another R2 API token, for only the bucket for backups. The server gets this one.
9. Run `task deploy -- --new-database`. Later deploys are just `task deploy`, which refuses to start with an empty database.

10. Run `gh variable set PLANNER_SERVER --body https://planner.example.com` with your domain. Releases of planner then log in to it by default, and can't be made without it.

If the domain isn't found yet, wait a few minutes for DNS and try again.

## Looking at it

```sh
ssh root@planner.example.com journalctl -u plannerd -f
```

plannerd's logs, traces and metrics are also in Grafana Cloud. Those of Caddy (`-u caddy`) and Litestream (`-u litestream`) are only on the server. Each deploy checks that backups work, but nothing warns you if they stop in between.

## Restoring

To go back to how the database was at some time in the last 30 days, or to a backup file:

```sh
ssh root@planner.example.com plannerd-restore 2027-01-06T15:04:05Z
ssh root@planner.example.com plannerd-restore /var/lib/plannerd/backups/20270106T150405Z.db
```

There's a backup file from before each of the last 5 deploys. The database that was replaced is kept in `/var/lib/plannerd`, so delete it once you don't need it. Computers send back what the restored database doesn't have when they sync.

## Replacing the server

If the server is lost, or to move to a new one:

1. Make sure that the old server is off, as two of them can't back up to the same place.
2. On Hetzner's website, turn off the server's protection and delete it. Its addresses stay.
3. Run `ssh-keygen -R planner.example.com`, as the new server has another host key.
4. Run `task infra`, then `task deploy`, which restores the database.

OpenTofu refuses to delete the server, its addresses or the backups itself.

## Changing settings

Change `.env` and run `task deploy`, or `task infra` for what's about Hetzner or Cloudflare. Don't change `BACKUP_ENCRYPTION_KEY` without also using a new bucket, as existing backups couldn't be read. See [plannerd's README](../cmd/plannerd/README.md) before changing the domain.
