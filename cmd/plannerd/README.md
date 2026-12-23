# plannerd

Syncs [planner](../../README.md#syncing)'s tasks and events between computers, and shows them on a website

![The calendar of a space, then adding a task and completing another](../../demo/website.gif)

```sh
go install joelw.dev/planner/cmd/plannerd@latest

export PLANNERD_SIGNUP_CODE=choose-a-secret
plannerd --db /var/lib/plannerd/plannerd.db --url https://planner.example.com --client-ip-header X-Forwarded-For
```

- It serves HTTP on `localhost:8080`, so put a proxy that adds HTTPS in front of it.
- `--url` must be the address that users connect to. Passkeys only work with its host, so changing the domain locks everyone out.
- Only use `--client-ip-header` if your proxy sets that header.
- Without a signup code, anyone who can reach the server can create an account, up to `--max-users`.
- Whoever runs the server can read its users' tasks and events. Use an encrypted disk, and encrypt backups.

To try it on your own computer, run `plannerd` and open <http://localhost:8080>. Passkeys don't work on `127.0.0.1`.

## Accounts

You get 10 recovery codes when you sign up. Without passkeys or recovery codes, there's no way back into the account.

Removing a passkey also signs out the browsers that used it, but not computers. Remove those separately. Computers that haven't synced for 90 days have to log in again.

## Backups

```sh
plannerd backup --db /var/lib/plannerd/plannerd.db backup.db
```

This is safe while the server is running, unlike copying the file. To restore, stop the server, replace the database and delete any `-wal` and `-shm` files next to it. Computers then send back what the backup doesn't have, which can bring back a few deleted items.

## Telemetry

Logs go to stderr, with one `CANONICAL-REQUEST-LINE` for each request for a page or the API. Traces, metrics and logs are also exported with OpenTelemetry if the [standard environment variables](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/) say where to. To print traces, for example:

```sh
OTEL_TRACES_EXPORTER=console plannerd
```

Telemetry has the IDs of users, spaces and items, but not their contents, names or codes.
