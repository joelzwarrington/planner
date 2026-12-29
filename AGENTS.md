# AGENTS.md

`planner` manages tasks and events in plain text `todo.txt` and `calendar.txt`. It provides a CLI, a terminal UI, and a web UI that can sync with the CLI.

## conventions

- Implement logic that is useful to all consumers, and isn't specific to planner, in public packages with the minimum necessary functionality exported
- Implement logic that is specific to planner in `internal/planner`, and keep `cmd/planner` to flags, output and logging

## commands

| cmd          | use                                 |
| ------------ | ----------------------------------- |
| `task check` | check tests, formatting and modules |
| `task test`  | run test suite                      |
| `task build` | builds `planner` and `plannerd`     |
| `task`       | list supported tasks                |

- Commits follow `.gitmessage`: conventional commits, scope = package, lowercase imperative subject ≤50 chars; body only for non-obvious why.

## packages

| pkg           | purpose                            |
| ------------- | ---------------------------------- |
| `calendartxt` | tools to parse calendar.txt format |
| `todotxt`     | tools to parse todo.txt format     |
