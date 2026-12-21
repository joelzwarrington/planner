# plannerd

Syncs tasks and events between computers

```sh
go install joelw.dev/planner/cmd/plannerd@latest

export PLANNERD_SIGNUP_CODE=choose-a-secret
plannerd --db /var/lib/plannerd/plannerd.db --url https://planner.example.com --client-ip-header X-Forwarded-For
```

It serves HTTP on `localhost:8080`, so put a proxy that adds HTTPS in front of it. `--url` must be the address that users connect to, or they can't log in. Only use `--client-ip-header` if your proxy sets that header.

Without a signup code, anyone who can reach the server can create an account, up to `--max-users`.

Whoever runs the server can read its users' tasks and events. Use an encrypted disk, and encrypt backups.

## Syncing

```sh
planner sync login https://planner.example.com --code choose-a-secret
planner sync link personal
planner sync
```

Accounts are identified by SSH key. To use the same account on another computer, add its key **before** logging in there:

```sh
planner sync keys add laptop.pub                  # on the first computer
planner sync login https://planner.example.com    # on the laptop
```

Each directory syncs with one space, which has its own tasks and events:

```sh
planner sync spaces add work
cd ~/work && planner init && planner sync link work && planner sync
```

- Syncing adds an `id:` tag to each task and event. Lists don't show it.
- If something was changed in two places, both versions are kept.
- `planner sync --dry-run` shows what would change.

## Backups

```sh
plannerd backup --db /var/lib/plannerd/plannerd.db backup.db
```

This is safe while the server is running, unlike copying the file. To restore, stop the server, replace the database and delete any `-wal` and `-shm` files next to it. Computers then send back what the backup doesn't have, which can bring back a few deleted items.

## Telemetry

Logs go to stderr. Traces, metrics and logs are also exported with OpenTelemetry if the [standard environment variables](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/) say where to. To try it with a collector that prints them:

```sh
docker run --rm -p 4318:4318 -v "$PWD/docs/telemetry/collector.yaml:/etc/otelcol/config.yaml" otel/opentelemetry-collector
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 plannerd
```

Metrics are sent every minute, or as often as `OTEL_METRIC_EXPORT_INTERVAL` says, in milliseconds. Besides those for HTTP requests, there are `plannerd.logins`, `plannerd.signups`, `plannerd.items.written` and `plannerd.items.conflicts`.

Telemetry has the IDs of users, spaces and items, but not their contents.

## API

Requests need an `Authorization: Bearer <token>` header, except to log in.

| Request                                                   | Purpose                                                 |
| --------------------------------------------------------- | ------------------------------------------------------- |
| `POST /api/challenge`, `POST /api/login`                  | Exchange an SSH signature for a token                   |
| `GET`, `POST /api/keys`                                   | List or add keys                                        |
| `GET`, `POST /api/spaces`                                 | List or create spaces                                   |
| `PATCH /api/spaces/{space}`                               | Rename a space                                          |
| `GET /api/spaces/{space}/tasks?cursor=`                   | List changes since a cursor, or everything without one  |
| `GET`, `PUT`, `DELETE /api/spaces/{space}/tasks/{id}`     | Read, write or delete a task                            |

Events are the same, with `events` instead of `tasks`. Writes need `If-Match` with the item's revision, or `If-None-Match: *` to create one. They fail with status 412 if it has changed, and listing changes fails with 410 if the server doesn't know the cursor.
