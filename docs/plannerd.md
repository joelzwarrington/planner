# plannerd

Syncs tasks and events between computers

```sh
go install joelw.dev/planner/cmd/plannerd@latest

export PLANNERD_SIGNUP_CODE=choose-a-secret
plannerd --db /var/lib/plannerd/plannerd.db --url https://planner.example.com --client-ip-header X-Forwarded-For
```

It serves HTTP on `localhost:8080`, so put a proxy that adds HTTPS in front of it. `--url` must be the address that users connect to. Passkeys only work with its host, so changing the domain locks everyone out. Only use `--client-ip-header` if your proxy sets that header.

Without a signup code, anyone who can reach the server can create an account, up to `--max-users`.

Whoever runs the server can read its users' tasks and events. Use an encrypted disk, and encrypt backups.

## Syncing

```sh
planner sync login https://planner.example.com
planner sync link
planner sync
```

Or run `planner` and press `ctrl+s`, which does all three, asks which space to use, and then keeps the directory synced.

Logging in opens the server's website, where you sign in or sign up with a passkey. Approve the computer if the page shows the same code as your terminal. If the computer has no browser, open the link on another device, such as your phone. It works for 10 minutes.

To use the same account on another computer, log in there and approve it with the same account.

`planner sync logout` logs a computer out. If you don't have it anymore, remove it on the website instead.

Each directory syncs with one space, which has its own tasks and events. That's `personal` unless you name another one, which is created if it doesn't exist:

```sh
cd ~/work && planner init --empty && planner sync link work && planner sync
```

- Syncing adds an `id:` tag to each task and event. Lists don't show it.
- If something was changed in two places, both versions are kept.
- `planner sync --dry-run` shows what would change.

The website shows the open and completed tasks of each space, and its events for the next 30 days. You can add spaces there, add and edit tasks, mark them as done, and add events. Computers get the changes when they next sync.

## Accounts

On the website, you can add and remove passkeys, remove computers and make new recovery codes. Removing a passkey also signs out the browsers that used it, but not computers.

You get 10 recovery codes when you sign up. If you lose your passkeys, use one to sign in and add a new passkey. Without passkeys or recovery codes, there's no way back into the account.

Computers that haven't synced for 90 days have to log in again.

## Backups

```sh
plannerd backup --db /var/lib/plannerd/plannerd.db backup.db
```

This is safe while the server is running, unlike copying the file. To restore, stop the server, replace the database and delete any `-wal` and `-shm` files next to it. Computers then send back what the backup doesn't have, which can bring back a few deleted items.

## Upgrading from SSH keys

Versions that used SSH keys to log in have another kind of database, so start with a new file. `todo.txt` and `calendar.txt` aren't affected. Then, in each directory:

```sh
planner sync login https://planner.example.com
planner sync link --replace
planner sync
```

## Testing locally

Passkeys work on `localhost` without HTTPS, but not on `127.0.0.1`.

```sh
plannerd --db /tmp/plannerd.db
planner sync login http://localhost:8080
```

1. Sign up, save the recovery codes, and check that the code matches before approving. The terminal should say that you're logged in.
2. In a private window, open <http://localhost:8080> and sign in with the passkey.
3. Sign out, use a recovery code, and check that you have to add a passkey before anything else.
4. Run `planner sync link` and `planner sync`, and check that the website shows your tasks and events. Add a task there, and check that `planner sync` receives it.
5. In the settings, remove the computer. `planner sync` should then say that you're not logged in.

## Telemetry

Logs go to stderr. Traces, metrics and logs are also exported with OpenTelemetry if the [standard environment variables](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/) say where to. To try it with a collector that prints them:

```sh
docker run --rm -p 4318:4318 -v "$PWD/docs/telemetry/collector.yaml:/etc/otelcol/config.yaml" otel/opentelemetry-collector
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 plannerd
```

Requests for pages and the API are each logged as one `CANONICAL-REQUEST-LINE`, with its `method`, `route`, `status` and `duration`, and the `user`, `space`, `reason` or `error` if there is one. The `route` is the pattern that matched, such as `/api/spaces/{space}/tasks`, not the path.

Metrics are sent every minute, or as often as `OTEL_METRIC_EXPORT_INTERVAL` says, in milliseconds. Besides those for HTTP requests, there are `plannerd.logins`, `plannerd.signups`, `plannerd.items.written` and `plannerd.items.conflicts`.

`plannerd.logins` has a `method`, which is `passkey`, `recovery` or `computer`.

Telemetry has the IDs of users, spaces and items, but not their contents. It doesn't have names or codes either.

## API

Requests need an `Authorization: Bearer <token>` header, except to log in.

| Request                                               | Purpose                                                |
| ----------------------------------------------------- | ------------------------------------------------------ |
| `POST /api/logins`                                    | Start a login, for the user to approve                 |
| `POST /api/logins/poll`                               | Get the token once it's approved                       |
| `DELETE /api/token`                                   | Log out                                                |
| `GET`, `POST /api/spaces`                             | List or create spaces                                  |
| `PATCH /api/spaces/{space}`                           | Rename a space                                         |
| `GET /api/spaces/{space}/tasks?cursor=`               | List changes since a cursor, or everything without one |
| `GET`, `PUT`, `DELETE /api/spaces/{space}/tasks/{id}` | Read, write or delete a task                           |

Events are the same, with `events` instead of `tasks`. Writes need `If-Match` with the item's revision, or `If-None-Match: *` to create one. They fail with status 412 if it has changed, and listing changes fails with 410 if the server doesn't know the cursor.
