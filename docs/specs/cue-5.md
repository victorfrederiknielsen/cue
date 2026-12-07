# CUE-5: Give the ended hook the run's ID and cost

## Problem

A gate's `ended` hook gets the item, the vars, the reason, and the item folder
(`internal/gate/v2.go:61-77`, `internal/gate/kit/gate.ts:186`). It does not get the runs
that did the work. So a PR that a dev-cue gate opens names only the job and the item
(`contrib/dev-cue/lib.ts:343`). A reviewer cannot find the run's log or judge the cost
from the PR.

The store cannot give that data today, for three reasons (engineering design, section 2):

1. **The store keeps no run history for an item.** `items.run_id` holds only the newest
   run. A retry clears it (`internal/store/items.go:546`, `:637`, `:714`). A reopen clears
   it (`items.go:257`, `:733`). An answer replaces it with the reply run (`items.go:661`).
2. **`ended` can start while a run of the item still runs.** A `done` report makes the item
   `done` at once. The `items_ended` trigger (`internal/store/store.go:174`) then queues
   `ended`. `NextHook` skips only items that are `in_flight` or `started`
   (`internal/store/hooks.go:18-20`). So the hook can run before `endRun` writes
   `runs.cost` (`internal/daemon/runs.go:778-780`). This breaks the rule in
   `docs/design.md:148` and `:357`: `ended` runs once no run holds the item.
3. **The usage record comes after the commit.** `endRun` commits the run's end in one
   transaction (`runs.go:770-788`), then calls `AddCost` and `SetUsage` after it
   (`runs.go:792-793`). After a crash in that gap, the run has no usage record until
   `backfillUsage` (`internal/daemon/usage.go:34`) writes it.

## Goal

- The `ended` request has a field `runs`: the item's runs in the current generation,
  oldest first, each with `id`, `status`, and `cost` in USD or `null`.
- The kit (version 5) gives `ctx.runs` to `ended`, and exports `totalCost(runs)`.
- `ended` starts only when no run of the item's generation is `running`.
- `endRun` writes the usage record and the daily cost in the same transaction as the
  run's end.
- Each dev-cue PR footer names the last run and its cost, such as
  `_Written by the cue job spec-draft for item iwmq3 · run:rat36 · $1.87._`
- A gate on kit 4 works with no change, and no item becomes stale.

## Not in scope

- A per-subagent cost breakdown. A later change can add it as an optional field on each
  run, with no breaking change.
- The cost of earlier generations of the item (open question 1).
- A notice in the item view that `ended` waits for a run (open question 3).
- A change to how `endRun` stores `runs.cost` when the harness sends no cost, so the daily
  budget is unchanged (open question 4).
- The archived kit copy in `council/gates/kit/gate.ts`. Nothing imports it.
- The symlink step for `contrib/dev-cue/.cue/`. A person does it before the build (see
  Design, "Before the build").

## Design

The design follows `docs/specs/cue-5/engineering.md`. This section lists the changes by
package.

### Before the build (a person, not the build job)

`contrib/dev-cue/.cue/gate.ts` and `run.ts` are copies of the kit, and `kit.sum` sits next
to them. The dev-cue tests import that copy (`contrib/dev-cue/build.test.ts:9`,
`contrib/dev-cue/lib.ts:5`). With the old copy, `run()` drops `runs`. The build gate
refuses every change under `contrib/*/.cue/` (`contrib/dev-cue/build.gate.ts:29`), so the
build cannot replace them.

1. Replace `contrib/dev-cue/.cue/gate.ts` with a symlink to
   `../../../internal/gate/kit/gate.ts`.
2. Replace `contrib/dev-cue/.cue/run.ts` with a symlink to
   `../../../internal/gate/kit/run.ts`.
3. Delete `contrib/dev-cue/.cue/kit.sum`.
4. Merge this to `main` before the build job takes CUE-5.

`contrib/dev-listen/.cue/` already uses these symlinks. The build gate keeps symlinks that
the start commit has (`build.gate.ts:74-83`). The worktree at this spec's base still has
the copies.

### `internal/store`

- **New table `item_runs`** in `schema` (`store.go:20`): `item TEXT NOT NULL`,
  `gen INTEGER NOT NULL`, `run TEXT NOT NULL`, primary key `(item, run)`. Use
  `CREATE TABLE IF NOT EXISTS`.
- **Trigger `items_run`** in `triggers` (`store.go:167`), next to `items_ended`:

  ```sql
  CREATE TRIGGER IF NOT EXISTS items_run AFTER UPDATE OF run_id ON items
  WHEN NEW.run_id != '' AND NEW.run_id != OLD.run_id
  BEGIN
    INSERT OR IGNORE INTO item_runs(item, gen, run) VALUES (NEW.id, NEW.gen, NEW.run_id);
  END;
  ```

  It covers `ClaimItems` (`items.go:486`), `AnswerItems` (`items.go:661`), and any later
  path that sets `run_id`.
- **Trigger `items_runs_gone`** `AFTER DELETE ON items` deletes the item's `item_runs`
  rows. `PruneEnded` (`items.go:674`) needs no change.
- **One-time insert in `Open`** (`store.go:120`), after `addColumns`:
  `INSERT OR IGNORE INTO item_runs(item, gen, run) SELECT id, gen, run_id FROM items
  WHERE run_id != ''`. It is idempotent.
- **New query `ItemRuns(id string, gen int) ([]RunCost, error)`.** It joins `item_runs`
  with `runs`, with `LEFT JOIN run_usage`. It orders by `runs.started, item_runs.rowid`.
  `RunCost` has `ID string`, `Status string`, and `Cost *float64`. The cost rule:
  1. `runs.cost` when it is greater than 0. The daily budget uses the same number.
  2. Else `run_usage.cost` when a usage row exists and its `source` is not `"none"`. This
     can be a real 0.
  3. Else `nil`.
- **`NextHook`** (`hooks.go:17-26`) holds an `ended` hook while a run of the generation
  runs. Add this condition, with `RunRunning` as a bound parameter:

  ```sql
  AND NOT (hook = 'ended' AND EXISTS (SELECT 1 FROM item_runs ir JOIN runs r ON r.id = ir.run
    WHERE ir.item = items.id AND ir.gen = items.gen AND r.status = ?))
  ```

  The condition applies to `ended` only. A `prepare` hook is not held.
- **Transaction functions.** Add `InsertUsage(tx *sql.Tx, run string, u …)` and
  `AddJobCost(tx *sql.Tx, job string, cost float64)`, in the style of `EndRun` and
  `SetRunField` (`internal/store/runs.go`). The methods `SetUsage` and `AddCost`
  (`internal/store/usage.go`) call them.

### `internal/daemon`

- **`endRun`** (`runs.go:755-795`): call `InsertUsage` and `AddJobCost` inside the
  transaction at `runs.go:770`, and return their errors. Remove the calls after the commit
  (`runs.go:792-795`). `readUsage` at `runs.go:766` already runs before the transaction.
- **`runHook`** (`internal/daemon/hooks.go:129-136`): in the `ended` case, call
  `Store.ItemRuns(it.ID, it.Gen)`. Convert the result to `[]gate.RunInfo`, and set
  `req.Runs` to a non-nil slice. On a query error, call `DeferHook` and return, as the
  `Describe` error does (`hooks.go:99-103`).
- **Logs.**
  - The `run … ended` line (`runs.go:796`) adds the cost and the usage source, such as
    `run rat36 ended: done (item) · $1.87 (events)`.
  - The `ended` hook's summary names the last run and its cost, such as
    `done · run:rat36 · $1.87`.
- **`backfillUsage`**: no change.

### `internal/gate`

- **`Request`** (`v2.go:61-77`): add `Runs []RunInfo \`json:"runs"\`` under the comment
  `// ended`. No `omitempty`. Other hooks leave it `nil`; `ended` always sends a list, so an
  item with no runs gets `"runs": []`.
- **`RunInfo`**: `ID string \`json:"id"\``, `Status string \`json:"status"\``,
  `Cost *float64 \`json:"cost"\``. A `nil` cost is JSON `null`.
- **`kit.Version`** goes from 4 to 5. **`kit.MinVersion`** stays at 4
  (`internal/gate/kit/kit.go:14`).

### The gate kit (`internal/gate/kit/gate.ts`)

- Next to `EndedCtx` (`gate.ts:186`), add:

  ```ts
  /** One run of the item, in the current generation. cost is the run's cost in USD, not
   *  the item's share of it: a run with many items has one cost. null: cue does not know it. */
  export type EndedRun = { id: string; status: "done" | "failed" | "canceled"; cost: number | null };

  /** The sum of the runs' costs. null when a run's cost is null. 0 for no runs. */
  export function totalCost(runs: EndedRun[]): number | null;
  ```

- `EndedCtx` gets `runs: EndedRun[]`, oldest first.
- `EndedIn` (`gate.ts:295`) gets `runs?: EndedRun[]`.
- `run()` (`gate.ts:365-373`) checks `req.runs` when it is present: a list of objects with
  a string `id`, a string `status`, and a number or `null` `cost`. A bad shape throws a
  `GateError`. It accepts any status string. It passes `[]` when the key is missing.
- `KIT` goes from 4 to 5 (`gate.ts:12`).
- The `types` hash does not change, because it covers only the schemas
  (`gate.ts:219-220`).

### The dev-cue gates (`contrib/dev-cue/`)

- **`lib.ts`**: add `runFooter(runs: EndedRun[]): string`. It returns:
  - `""` for no runs;
  - ` · run:rat36 · $1.87` for one run;
  - ` · run:rat36 · $1.87 · 3 runs, $4.20 in total` for more than one run, where the first
    run is the last entry;
  - `cost unknown` in place of a dollar amount that is `null`.

  Amounts have two decimals. The total comes from `totalCost`.
- **`prBody`** (`lib.ts:339-344`) gets an optional `runs`. It puts `runFooter(runs)`
  before the final `._` of the footer.
- **The `ended` hooks** take `runs` from `ctx` and pass it to `prBody`:
  `spec.gate.ts:89` (call at `:101`), `council.gate.ts:107` (`:151`),
  `build.gate.ts:174` (`:220`), and `triage.gate.ts:85` (`:103`).

### Docs

- `docs/design.md:348-349` (the request): add `runs` for `ended`, and the cost rule.
- `docs/design.md:357-359` (the `ended` hook): say that `ended` gets the generation's runs.
  Lines 148 and 357 already say that `ended` waits for the run. No new text there.
- `contrib/dev-cue/SUMMARY.md:5` (the footer): add the run and the cost.

### Data in each case

| Case | `runs` |
|---|---|
| `done`, `gone`, or `dismissed` after one or more runs | Every run of the generation, oldest first. |
| The skill reported `done`, then the run hit `limit.timeout` | The last entry has status `canceled`. |
| `reopened` | The runs of the old generation. |
| `item.stale: true` | The same list. |
| No run started | `[]` |
| An item claimed before the upgrade | Its newest run only. |
| An old daemon sends no `runs` | `[]`, from `run()` in the kit |

An attach is not in `runs`: it claims no item, so the trigger writes no row.

## Security

No change to the guard, the policy, or the secrets. The `ended` request goes from the
daemon to the gate on stdin, and no run sees it. The gate gets the IDs, statuses, and
costs of its own item's runs only. `cue runs` and `cue stats` already show the same data.
`internal/guard/attacks_test.go` needs no new input.

## Tests

### `internal/store` (`hooks_test.go`, `lifecycle_test.go`, or a new `item_runs_test.go`)

- `item_runs` after a claim, a `failed` report and a second claim in the same generation,
  an answer (reply run), and a reopen to generation 2. Check the rows and their `gen`.
- `ItemRuns` returns the runs in claim order, also for two runs that started in the same
  second. Cost cases: `runs.cost > 0`; `runs.cost = 0` with source `events` and cost 0
  (gives 0); `runs.cost = 0` with source `events` and cost 1.20 (gives 1.20); no usage row
  (gives `nil`); source `none` (gives `nil`).
- `NextHook` returns no item while a run of its generation is `running`, also when
  `items.run_id` no longer names that run. It returns the item after `EndRun`. A due
  `prepare` hook is not held.
- `Open` on a store with items that have a `run_id` and no `item_runs` rows inserts the
  rows. A second `Open` changes nothing.
- `PruneEnded` deletes the item's `item_runs` rows.

### `internal/daemon` (`hooks_test.go`)

- A fake gate writes its stdin to a file. The `ended` request has `runs` with the run's
  ID, status, and cost. For an item with no run, it has `"runs": []`.
- An item that the skill reports `done` while its run still runs gets no `ended` until
  `endRun`.
- After `d.endRun` on a daemon from `hookDaemon`, the run has a `run_usage` row and the
  daily cost includes the run.

### Gate kit (`internal/gate/kit/testdata/kit.test.ts`)

- `run(g, "ended", req)` without `runs` gives `ctx.runs = []`.
- With `runs`, `ctx.runs` equals the input. An unknown status string passes. A string
  `cost` throws a `GateError`.
- `totalCost` for `[]` (0), for two known costs, and for a list with one `null` (`null`).

### dev-cue (`contrib/dev-cue/*.test.ts`)

- `runFooter` for no run, one run, two runs, and a `null` cost.
- `prBody` with and without `runs`.
- The `ended` helper in `build.test.ts:165` takes an optional `runs` and passes it to
  `run()`. Each gate's `ended` test passes `runs` and checks the footer.

`internal/gate/contrib_test.go` runs the dev-cue tests against the kit, so a kit change
that breaks a dev-cue gate fails CI.

## Open questions

1. **Does the total cover the current generation only, or every generation?** The task
   says "all the item's runs". Suggestion: the current generation. Each generation gets
   its own `ended` and its own PR. `item_runs` keeps `gen`, so a later change can widen it.
2. **Who does the symlink step, and when?** It must be on `main` before the build job
   takes CUE-5. Merging this spec PR moves CUE-5 to Ready, and the base of this spec still
   has the copies. Suggestion: the reviewer merges the symlink change first, as its own
   small commit, and then merges this PR.
3. **Should the item view say why `ended` waits?** For up to the job's `limit.timeout`
   (default 20 minutes, `internal/job/job.go:254-256`), a waiting hook looks stuck.
   Suggestion: a separate task, because it touches the TUI and the CLI.
4. **Should `endRun` store the events cost in `runs.cost` when the harness sends no
   cost?** A lost run has `runs.cost = 0`, and the daily budget misses it. This spec shows
   the events cost in the footer but does not change the budget. Suggestion: a separate
   task.
