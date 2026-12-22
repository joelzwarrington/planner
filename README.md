# planner

Manages tasks and calendar events in plain text files, `todo.txt` and `calendar.txt`

```sh
go install joelw.dev/planner/cmd/planner@latest

planner init
planner tasks add "Call Mom +Family @phone" --due tomorrow
planner tasks list
planner tasks done 1
planner events add "Team sync" --start "tomorrow 10:30" --every week
planner events list
planner events export -o calendar.ics
planner events import calendar.ics
```

`planner init` fills the files with example tasks and events to show what they can have; pass `--empty` to start without them.

Run `planner` by itself to see your tasks and upcoming events, and to add, edit and delete them or complete tasks. It updates when the files change, and syncs automatically once you've pressed `ctrl+s` to set that up.

To sync between computers, run your own [plannerd](docs/plannerd.md) server.

## Packages

| Package                    | Purpose                            |
| -------------------------- | ---------------------------------- |
| [todotxt](todotxt)         | Reads and writes `todo.txt`        |
| [calendartxt](calendartxt) | Reads and writes `calendar.txt`    |
| [ics](ics)                 | Converts events to and from `.ics` |
| [syncer](syncer)           | Syncs items with a remote service  |
