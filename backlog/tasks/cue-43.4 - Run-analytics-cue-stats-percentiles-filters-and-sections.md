---
id: CUE-43.4
title: 'Run analytics: `cue stats` percentiles, filters, and sections'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-43.3]
---

## Description

Slice 4 of CUE-43: Run analytics: where runs spend turns, tokens, and errors. The approved documents are `docs/specs/cue-43/` and `docs/specs/cue-43.md`. Build on the code of the slices before this one, as it landed on main.

Slice 4 of CUE-43. It adds the numbers of the task to `cue stats` and to `/stats`.

In `internal/stats`, `Build` adds the median and p90 of cost, turns, tool calls, and wall
time per job and per group, from the runs that it already reads. Add `Filter.Lifecycle`,
which selects the jobs of a lifecycle (`internal/job/lifecycle.go`). Add the group `kind`.
Add three report parts, each one SQL query over `run_tools`: `Errors` (the top shapes by
error class, with calls and distinct runs), `Uses` (per job, the shapes that the most runs
use, with the share of runs), and `Outcomes` (runs by status, items by status, and runs per
item from `item_runs`). Add the startup tokens and the subagent share from the slice 3
columns. `/stats` (`internal/daemon/api.go`) gets the `lifecycle` parameter and returns the
new parts.

In `internal/cli/stats.go`, `cue stats` accepts `lifecycle:<name>` and `--by kind`, and
prints the new sections after the summary (`printSummary`). `--json` and `--csv` write the
new parts.

"Item kind" needs a decision, which the engineering document's open question 1 gives:
the gate's item data gets an optional `kind` field, and `--by kind` groups by it, with
`runs.kind` as the fallback. The slice spec must name the gate types and `internal/gate`
files that change, and must follow the existing item data types.

Covers these sections of `docs/specs/cue-43/engineering.md`: "`internal/stats`", the CLI
part of "`internal/cli` and `internal/tui`", and the `stats` rows of its test table.

Tests: p50 and p90 of known runs, the error and use queries with run counts, the lifecycle
filter, the `kind` group, golden output of `cue stats` in text, JSON, and CSV, and a run with
`Detail: none` that shows "no detail" and not zero.
