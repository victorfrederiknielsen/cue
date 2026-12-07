---
id: CUE-43.3
title: 'Run analytics: the store, the run-end write, and the backfill'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-43.2]
---

## Description

Slice 3 of CUE-43: Run analytics: where runs spend turns, tokens, and errors. The approved documents are `docs/specs/cue-43/` and `docs/specs/cue-43.md`. Build on the code of the slices before this one, as it landed on main.

Slice 3 of CUE-43. It stores the records and fills old runs.

Add the table `run_tools` and the new `run_usage` columns (`sub_input`, `sub_cache_write`,
`sub_cache_read`, `sub_output`, `sub_cost`, `parser`, `detail`, `skipped`) in
`internal/store/store.go`, through the existing `Open` and `addColumns` pattern. Add
`InsertRecord`. Change `readUsage` in `internal/daemon/usage.go` to `readRecord`, and write
the record in the transaction of `endRun` (`internal/daemon/runs.go`) that writes
`run_usage`. A failed parse writes `Detail: none` and does not change the run status. At run
end, copy the run's denials from `egress_log` into `run_tools` with the class `denied`, so
that the counts stay after slice 1's prune. Make `Run.Denied`, `Job.MostRefused`, and
`Refused` read `run_tools`. Change `backfillUsage` to `backfillRecords` and
`RunsWithoutUsage` to `RunsToRecord(parser)`, with the rules of the "Backfill" section.

Covers these sections of `docs/specs/cue-43/engineering.md`: "`internal/daemon`",
"`internal/store`", "Data and state" (store, backfill, retention), and "Rollout".

Tests: the canary test (secret strings in tool inputs, tool results, and a denial; dump every
store table except `egress_log` and the `/stats` JSON; no canary appears), a failed parse,
the backfill with one run with a folder and one without, a second start that reads
neither, a prune that keeps `run_tools`, `store_test.go` on an old store, and
`test/upgrade-check.sh` with old runs.

Open for the reviewer of this slice: `Refused` for runs that ended before this slice stays
0 after their `egress_log` rows are gone (an open question of slice 1).
