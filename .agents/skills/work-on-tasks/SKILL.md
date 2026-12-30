---
name: work-on-tasks
description: Pick a task from planner's todo.txt, implement it, check it, commit it and mark it as done. Use when asked to work on tasks, do the next task, or fix a task by its number or name.
---

1. **Pick.** List tasks with `go run ./cmd/planner tasks`. Unless told which, pick one that's clear, small and testable here, by priority, then bugs first.
2. **Implement.** Follow `AGENTS.md` and add tests.
3. **Check.** Run `task check`. Try web changes in a browser at phone and desktop sizes. To try `planner` or `plannerd`, build them into a temporary directory with `go build -o <dir> ./cmd/...` and run them there, to keep test data out of the repository.
4. **Finish.** Commit only the task's files, don't push, and run `go run ./cmd/planner tasks done <number>`. Ask first if the result is subjective or not fully tested.
5. **Report.** Briefly say what changed, any side effects and what wasn't tested.
