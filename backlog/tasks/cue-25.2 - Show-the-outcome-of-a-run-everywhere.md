---
id: CUE-25.2
title: 'Show the outcome of a run everywhere'
status: Ready
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-25]
---

## Description

Slice 2 of CUE-25: One short outcome for each run. The approved documents are `docs/specs/cue-25/` and `docs/specs/cue-25.md`. Build on the code of the slices before this one, as it landed on main.

Slice 2 of CUE-25. It builds on slice 1, which stores the outcome in `runs.summary` as a
first line and the optional fields `result:`, `not done:`, and `waits:`, with
`store.ParseOutcome` and `store.OutcomeLine` in `internal/store/outcome.go`, and gives each
run's outcome to the ended hook (`EndedRun.outcome` in the gate kit). Read
`docs/specs/cue-25/plan.md` and the spec of slice 1 (`docs/specs/cue-25.md`).

Scope: show the full outcome where a person looks for status. Each screen reads
`runs.summary` through `store.ParseOutcome`. None reads `out/summary.md`.

- **TUI runs view.** The detail block of a run (`runDock` in `internal/tui/runs.go`) shows the
  first line, then one line each for the result link, what the run could not do, and the
  waiting decisions. The runs list keeps its width rules (`fit`, no line wider than the
  screen). The block replaces the `OutcomeLine` stop-gap of slice 1.
- **`cue show`.** `printRun` (`internal/cli/cli.go:771`) prints the first line as `summary`
  and the fields under it, with the same labels.
- **The inbox.** An inbox row of a run that ended shows the first line, and its detail block
  (`inboxDetail`, `internal/tui/view.go:1683`) shows the fields. `cue inbox`
  (`cmdInbox`, `internal/cli/cli.go:1006`) prints the first line.
- **The PR body.** The outcome is the first line of the PR body's "What you need to know",
  and `out/summary.md` follows it as the detail. Change `prBody` in
  `contrib/dev-cue/lib.ts:432` to take the last run's outcome from `runs` (slice 1 adds it).
  The gate builds the PR link and the footer itself. It does not trust the `result:` field.
  Do not repeat the first line when `out/summary.md` starts with the same text.
- **Screenshots.** Capture 80x24 screens of the runs view, the inbox, and `cue show` with
  `TestDrive` (`internal/tui/drive_test.go`), and put them in the PR summary.

Tests: extend `internal/tui/view_test.go` for the runs view and the inbox with a four-line
outcome, an old one-line summary, and an empty one; add a `cue show` and a `cue inbox` test;
extend `contrib/dev-cue/lib.test.ts` and the gate tests for the PR body; check that no line is
wider than 80 columns.

Not in scope: new keys in the TUI, a new column, and `cue report done` with text.
