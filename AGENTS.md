# AGENTS.md

- Implement logic that is useful to all consumers, and isn't specific to planner, in public packages with the minimum necessary functionality exported
- Implement logic that is specific to planner in `internal/planner`, and keep `cmd/planner` to flags, output and logging
