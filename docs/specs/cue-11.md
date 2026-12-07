# CUE-11: Start gate checks when a repository changes

This spec is slice 1 of CUE-11: **measurement**. Slice 2 (push) is in the task `CUE-11.2`.
The design is in `docs/specs/cue-11/engineering.md`.

## Problem

The dev-cue jobs poll. Seven jobs run a gate check on a fixed `every`: 2 minutes for
`triage` and `spec-draft`, and 5 minutes for the three councils, `build`, and `review`.
About 90% of the checks in 24 hours found nothing to do. A merge starts the next stage only
at the next check.

Nothing in cue measures this. `gate_checks` stores no trigger kind, no duration, and no
time of change (`internal/store/store.go:57`, `GateCheck` at `:455`). We cannot tell how
long a change waits, how many checks are quiet per job, or whether a later push path
(slice 2) is better than polling.

## Goal

After this slice, each check that `runCheck` logs carries four measurements. `cue stats`
shows them per job. Slice 2 compares against this baseline.

- The check log records the **trigger kind**: `interval`, `webhook`, `manual`, or another
  kind that `runCheck` receives.
- The log records the **start time** and the **duration** of the check in milliseconds.
- The log records the **change time**: when the work that the check found became known to
  cue, or an upper bound for it (see Design).
- The log records **announced**: 1 when at least one webhook delivery was part of the check.
- An old database upgrades at the next start, with no manual step. Old rows keep the
  defaults.
- `cue stats` shows, per job: checks by kind, the quiet share, the median duration, and the
  median time from change to start.

## Not in scope

- No push path, no forwarder, no new route, and no resync check. They belong to slice 2.
- No new trigger kind, no new job key, and no change to job files or gates.
- No change to the scheduler, to `dueGate`, or to when a check runs.
- No change to the guard, the policy, or secrets.
- The payload's own event time is not read. `change_at` uses cue's own clock.

## Design

### `internal/store`

- Add four columns to the list at `internal/store/store.go:186`, which `addColumns`
  (`:244`) applies at start:
  - `gate_checks.trigger TEXT NOT NULL DEFAULT ''`
  - `gate_checks.started_at INTEGER NOT NULL DEFAULT 0` (Unix seconds)
  - `gate_checks.duration_ms INTEGER NOT NULL DEFAULT 0`
  - `gate_checks.change_at INTEGER NOT NULL DEFAULT 0` (Unix seconds; 0 when unknown)
  - `gate_checks.announced INTEGER NOT NULL DEFAULT 0`
- Add the same five fields to `GateCheck` (`:455`), with JSON names `trigger`,
  `started_at`, `duration_ms`, `change_at`, and `announced`.
- `LogCheck` (`:469`) and the `SELECT` and `Scan` in `checks` (`:485`) take and return the
  new fields. `LogCheck` keeps `at` as the log time, as today.
- A hook row (`Hook` set) leaves the new fields at their defaults.

### `internal/daemon/runs.go`

- `runCheck` (`:78`) records `started := time.Now()` before it claims deliveries. Every
  `LogCheck` call in the function sets `Trigger` (the final `kind`, after the webhook
  override at `:111-113`), `StartedAt`, and `DurationMS`. This includes the failed and dry
  paths.
- `Announced` is 1 when `len(events) > 0`.
- `ChangeAt` is set only for a check that starts a run:
  - For a check with deliveries: the earliest `dl.At` of the claimed deliveries. This is
    the time cue received the event, not the time of the merge.
  - For a check without deliveries: the `started_at` of the job's previous non-dry check.
    This is an upper bound for the delay of a missed change. Add a store method
    `LastCheckStart(job string) int64` for it.
  - A check that starts nothing keeps 0.
- A manual check records the kind it gets today. Dry checks (`Dry` true) record their
  trigger but no `change_at`.

### `internal/stats`

- `stats.go` gets, per job, from the rows of the chosen period (the existing period
  option): count by trigger kind, the quiet share (`result = quiet` over all non-dry
  checks), the median `duration_ms`, and the median of `started_at - change_at` over rows
  with `change_at > 0`. `format.go` prints them as one block per job.
- Rows with `trigger = ''` (from before the upgrade) count under the kind `unknown` and do
  not enter the medians.

### `docs/design.md`

- In the gate check log description, list the five new fields and say how `change_at` is
  chosen. In the section on `cue stats`, add the new block.

## Security

No change. The slice adds columns that cue writes from its own clock and from its own
store. No guard rule, policy, secret, or network call changes.

## Tests

- `internal/store/store_test.go` (new test): create a database with the old `gate_checks`
  schema, run `addColumns`, call `LogCheck` with the new fields, and read them back with
  `Checks`. Old rows read as `''` and `0`.
- `internal/daemon` (the existing check tests): an interval check that starts a run logs
  kind `interval`, `change_at` equal to the previous check's `started_at`, and `announced`
  0. A webhook check logs kind `webhook`, `announced` 1, and `change_at` equal to the
  earliest delivery time. A quiet check logs `change_at` 0. A failed gate check logs its
  kind and a non-zero `duration_ms`. A dry check logs `change_at` 0. Use the fake clock
  that the daemon tests use.
- `internal/stats/stats_test.go`: counts by kind, the quiet share, the two medians, and
  the `unknown` bucket for old rows.
- `test/e2e.sh`: after one check on the sample daemon, `cue stats` prints the new block.

## Open questions

1. **`change_at` for a check without deliveries.** The spec uses the previous check's
   start. This overstates the delay when the change came late in the interval. A smaller
   bound would need a GitHub call, which this slice avoids. Suggestion: keep the upper
   bound, and name it "at most" in the `cue stats` output.
2. **Period for the medians.** Suggestion: use the period that `cue stats` already takes,
   and show the median only for 5 or more rows.
