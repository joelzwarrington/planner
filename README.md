# planner

Manage tasks and events in plain text files.

```
todo.txt
(A) Book flights for the trip +Travel @computer due:2027-01-08
(B) Call the dentist to reschedule @phone due:2027-01-07
Water the plants @home
x 2027-01-06 Set up planner +Planner
```

```
calendar.txt
2027-01-06 09:00-09:15 Daily standup +Launch every:mon,tue,wed,thu,fri
2027-01-07 14:00-15:30 Roadmap review +Launch @office
2027-01-09 Dad's birthday every:year
2027-01-10..2027-01-13 Trip to Quebec City +Travel
```

![Adding a task in a terminal, then completing another in planner](internal/server/web/static/planner.gif)

![Adding a task on the website, then completing another](demo/website.gif)

```sh
go install joelw.dev/planner/cmd/planner@latest

planner init
planner tasks add "Call Mom +Family @phone" --due tomorrow
planner tasks
planner tasks done 1
planner tasks remove call mom
planner events add "Team sync" --start "tomorrow 10:30" --every week
planner events
planner events export -o calendar.ics
planner events import calendar.ics
```

`planner init` fills the files with example tasks and events to show what they can have; pass `--empty` to start without them.

Commands tell what they did on stderr, so that stdout only has output such as lists and exports. Pass `--log-level debug` to see more, such as each change that `planner sync` made.

`planner logs` shows what you did in this directory, with commands or in the terminal UI, and what went wrong. Pass `-f` to follow new entries, or `--log-level error` to only see errors. They're kept in `.planner/logs`.

Remove a task or event by its number in the list, or by some of its text, such as `planner events remove team sync`. The words can be abbreviated, and if they match more than one, planner lists them instead of removing any.

Run `planner` by itself to see your tasks and upcoming events, and to add, edit and delete them or complete tasks. Press `/` to search tasks and events, which you can filter with `type:`, `project:`, `context:` and `priority:`, or `>` to run a command. It updates when the files change, and syncs automatically once you've pressed `ctrl+s` to set that up.

You add and edit an item as its line in the file. Type `/` to add something to it, such as a due date, or `+`, `@`, `due:` or `every:` to pick from your projects, contexts, a calendar or common repeats. The website works the same way.

## Themes

`planner theme` lists the themes for commands and the terminal UI: `vivid`, the default, which has colors for priorities, projects and contexts, and `mono`, which only has black, white and grays.

```sh
planner theme mono          # for all directories
planner theme vivid --here  # only for this one
planner theme --reset --here
```

You can also press `>` in the terminal UI and choose one, which changes this directory's own theme if it has one. Your choice for all directories is kept in `planner/settings.json` in your user configuration directory, such as `~/.config` on Linux or `~/Library/Application Support` on macOS.

The website has the same themes. Choose one under Preferences in its settings, where you can also choose if weeks start on Monday or Sunday, 24-hour or 12-hour times, and if the list is sorted by date or priority. Those are for all browsers that you sign in with, but not for commands and the terminal UI.

## Syncing

To sync between computers, run your own [plannerd](cmd/plannerd/README.md) server. Then, on each computer:

```sh
planner sync login https://planner.example.com
planner sync link
planner sync
```

Or run `planner` and press `ctrl+s`, which does all three and then keeps the directory synced.

Logging in opens the server's website, where you sign in or sign up with a passkey. Only authorize the computer if the page shows the same code as your terminal.

Without an address, `planner sync login` uses the server that the directory syncs with. Otherwise, that's the one that the release was built for, or `http://localhost:8080` if you built planner yourself.

Each directory syncs with one space, `personal` by default. Use `planner sync link work` for another one, which is created if it doesn't exist.

To share the space that a directory syncs with, make an invite, which works for one person:

```sh
planner sync invite
```

They run `planner sync join` with its link or, if they're already logged in, just its code. That also links their directory to the space and syncs it. Everyone in a space can see and change everything in it. You can also make invites, join and remove members on the website.

Syncing adds an `id:` tag to each task and event. If something was changed in two places, both versions are kept.

## Packages

| Package                    | Purpose                            |
| -------------------------- | ---------------------------------- |
| [todotxt](todotxt)         | Reads and writes `todo.txt`        |
| [calendartxt](calendartxt) | Reads and writes `calendar.txt`, and converts it to and from `.ics` |
