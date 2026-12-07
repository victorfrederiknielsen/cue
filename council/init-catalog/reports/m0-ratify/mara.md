## Ratify: AGREE with 3 amendments

1. **Outcome 5 (A live, visual init):** Add that the TUI starts the audit with the same confirmation as the CLI. The CLI shows the snapshot, "no network, no secrets, at most 1.50 USD", and `Start? [y/N]` (internal/cli/initcmd.go:64-85). The screen must also show the run's cost and state, a cancel key, and the findings that cue rejected (initcmd.go:248-253).
2. **Open question 9 (Keys):** Add that a recipe with a tracker write shows each write in the detail block before its select key works. Select must be a confirm step for that recipe only. This joins Q5's "how does `--show` display them" to one TUI rule: only valid keys appear in the key bar (README.md:135).
3. **Statement and Outcome 5:** Add that the CLI (`--show`, `--select`, `--decline`, `--reset`, `--json`) stays and shares the same stored choices with the TUI. A choice made in one place then shows in the other, and scripts keep working.
