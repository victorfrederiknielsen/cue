# CUE-5 engineering design: give the ended hook the run's ID and cost

## 1. Summary

The `ended` request gets one new field, `runs`. It is a list of the item's runs in the
current generation, oldest first, each with its ID, status, and cost in USD. The last
entry is the item's last run, and the kit's `totalCost(runs)` gives the total. A new store
table, `item_runs`, records which runs an item had, because today `items.run_id` keeps only
the newest one. `ended` now waits until no run of the item still runs, and cue writes the
usage record in the transaction that ends the run, so the cost is in the store when the
hook runs. The dev-cue gates put the run and the cost in the PR footer, such as
`run:rat36 · $1.87`, after a person replaces the dev-cue kit copy with symlinks.

## 2. Design

### What the code does today

The council found three facts that the design must handle.

1. **The store keeps no run history for an item.** `items.run_id` holds only the newest
   run. A retry clears it (`internal/store/items.go:546`, `:637`, `:714`). A reopen clears
   it (`items.go:257`, `:733`). An answer replaces it with the reply run
   (`items.go:661`). So the current schema cannot give the total cost of an item's runs.
2. **`ended` can start while a run of the item still runs.** When a skill reports an item
   `done`, `ReportItem` sets the item to `done` at once (`items.go:511-516`). The
   `items_ended` trigger (`internal/store/store.go:174-179`) then queues `ended`.
   `NextHook` skips only items that are `in_flight` or `started`
   (`internal/store/hooks.go:18-20`). So the hook can run before `endRun` writes
   `runs.cost` (`internal/daemon/runs.go:778-780`). This breaks the rule in
   `docs/design.md:148` and `:357` that `ended` runs once no run holds the item. A
   `failed` report makes a second case: it clears `run_id` (`items.go:546`), so a second
   run can claim the item while the first run still runs.
3. **The usage record comes after the commit.** `endRun` commits the run's end, its cost,
   and its items in one transaction (`runs.go:770-788`). It calls `AddCost` and `SetUsage`
   after that commit (`runs.go:792-793`), and it ignores the error from `AddCost`. After a
   crash in that gap, the run has no usage record and the daily cost misses the run.
   `backfillUsage` (`internal/daemon/usage.go:34`) writes the record later, in a goroutine
   that starts with the daemon (`internal/daemon/daemon.go:122`). So a hook can run before
   it.

`runs.parent` does not mark a subagent. It marks a reply run after an answer, and an
attach (`internal/store/runs.go:38`). A council's subagents run in the same harness
process and have no run row. Their cost is in the run's cost already. `endRun` sets a reply
run's cost to the cost of its own tokens (`runs.go:764-769`). So a sum over an item's runs
counts each dollar once.

### `internal/store`

- **New table `item_runs`.** Columns: `item TEXT NOT NULL`, `gen INTEGER NOT NULL`,
  `run TEXT NOT NULL`, primary key `(item, run)`. Add it to `schema` with
  `CREATE TABLE IF NOT EXISTS` (`store.go:21-116`).
- **A trigger writes it.** Add to `triggers` (`store.go:167-179`), next to `items_ended`:

  ```sql
  CREATE TRIGGER IF NOT EXISTS items_run AFTER UPDATE OF run_id ON items
  WHEN NEW.run_id != '' AND NEW.run_id != OLD.run_id
  BEGIN
    INSERT OR IGNORE INTO item_runs(item, gen, run) VALUES (NEW.id, NEW.gen, NEW.run_id);
  END;
  ```

  This covers `ClaimItems` (`items.go:486`), `AnswerItems` (`items.go:661`), and any later
  path that sets `run_id`. The store already keeps item rules in triggers "from every
  path" (`store.go:172-173`).
- **A second trigger deletes the rows.** `items_runs_gone AFTER DELETE ON items` deletes
  the item's `item_runs` rows. `PruneEnded` (`items.go:674-677`) and every other delete
  path then need no change.
- **A one-time insert covers items from before the upgrade.** `Open` (`store.go:120-139`)
  runs `INSERT OR IGNORE INTO item_runs(item, gen, run) SELECT id, gen, run_id FROM items
  WHERE run_id != ''` after `addColumns`. The insert is idempotent. Such an item gets its
  newest run, but no runs that a retry cleared before the upgrade.
- **New query `ItemRuns(id string, gen int) ([]RunCost, error)`.** It joins `item_runs`
  with `runs`, and uses `LEFT JOIN run_usage` so that a run with no usage row still
  appears. It orders by `runs.started, item_runs.rowid`: `started` has whole-second
  resolution, and `rowid` breaks a tie in claim order. `RunCost` has `ID`, `Status`, and
  `Cost *float64`. The cost rule is in "Data and state".
- **`NextHook` holds an `ended` hook while a run of the generation runs**
  (`hooks.go:18`). Add, with `RunRunning` as a bound parameter, as `NextHook` already
  passes `InFlight` and `Started`:

  ```sql
  AND NOT (hook = 'ended' AND EXISTS (SELECT 1 FROM item_runs ir JOIN runs r ON r.id = ir.run
    WHERE ir.item = items.id AND ir.gen = items.gen AND r.status = ?))
  ```

  The condition applies to `ended` only. A `prepare` hook can be due while an old run
  still runs: a `failed` report sets the item to `ready`, and `MarkUnprepared` can then
  move it to `preparing`. This change makes the code match `docs/design.md:148` and
  `:357`, and covers the `failed` report case.
- **Transaction functions.** In the store, a write inside a transaction is a package-level
  function that takes `tx *sql.Tx` first, such as `EndRun` and `SetRunField`
  (`runs.go:254`, `:260`). Add `InsertUsage(tx, run, u)` and `AddJobCost(tx, job, cost)`.
  The methods `SetUsage` (`usage.go:6`) and `AddCost` call them.

### `internal/daemon`

- **`endRun`** (`runs.go:755-795`): call `InsertUsage` and `AddJobCost` inside the `Tx` at
  `runs.go:770`, and return their errors. Line 766 already reads the usage before the
  transaction, so the transaction does no new file reads. The insert fails only when the
  database fails, and then `EndRun` in the same transaction fails too.
- **`runHook`** (`internal/daemon/hooks.go:129-136`): for `ended`, call
  `Store.ItemRuns(it.ID, it.Gen)` and put the result in `req.Runs`. A query error defers
  the hook with `DeferHook`, as a `Describe` error does (`hooks.go:99-103`).
- **Logs.**
  - The `run … ended` line (`runs.go:796`) adds the cost and the usage source, such as
    `run rat36 ended: done (item) · $1.87 (events)`.
  - The hook's `gate_checks` summary (`hooks.go:172`) names the last run and its cost,
    such as `done · run:rat36 · $1.87`.
- **`backfillUsage`**: no change. It still fills records for runs from before the upgrade,
  and it logs how many it filled (`usage.go:49-51`).

### `internal/gate`

- **`Request`** (`internal/gate/v2.go:61-77`): add `Runs []RunInfo \`json:"runs"\`` with
  the comment "ended only". `RunInfo` is `{ID string; Status string; Cost *float64}` with
  the JSON names `id`, `status`, and `cost`. A `nil` cost is JSON `null`.
- **`runHook` sets `Runs` to a non-nil slice for `ended`.** An empty list is then JSON
  `[]`, not `null`. Other hooks leave `Runs` `nil`. The field has no `omitempty`, so the
  daemon always sends it for `ended`. See "The gate kit" for how the kit reads it.
- **`kit.Version`** goes from 4 to 5. **`kit.MinVersion`** stays at 4
  (`internal/gate/kit/kit.go:14`).

### The gate kit (`internal/gate/kit/gate.ts`)

- **New type and helper**, next to `EndedCtx` (`gate.ts:186`):

  ```ts
  /** One run of the item, in the current generation. cost is the run's cost in USD, not
   *  the item's share of it: a run with many items has one cost. null: cue does not know it. */
  export type EndedRun = { id: string; status: "done" | "failed" | "canceled"; cost: number | null };

  /** The sum of the runs' costs. null when a run's cost is null. 0 for no runs. */
  export function totalCost(runs: EndedRun[]): number | null;
  ```

  `totalCost` exists because a plain `reduce` treats `null` as 0 (`1 + null === 1`), so it
  would print a wrong total with no warning.
- **`EndedCtx`** gets `runs: EndedRun[]`, oldest first. It is `[]` when no run started.
- **`EndedIn`** (`gate.ts:295`) gets `runs?: EndedRun[]`. `run()` checks that `runs` is a
  list of objects with a string `id`, a string `status`, and a number or `null` `cost`, as
  it checks `item.data`. It accepts any status string, so a later run status does not
  break a gate. It passes `[]` when the key is missing (`gate.ts:365-373`).
- **`KIT`** goes from 4 to 5 (`gate.ts:12`).

The kit gives no `last` field. A gate reads `runs.at(-1)` for the last run.

`council/gates/kit/gate.ts` is part of an earlier council's archive. Nothing imports it,
and it is already older than the kit. The build leaves it alone.

### The dev-cue gates (`contrib/dev-cue/`)

The dev-cue tests import the kit copy in `contrib/dev-cue/.cue/gate.ts`
(`contrib/dev-cue/build.test.ts:9`, `lib.ts:5`). The build gate refuses every change under
`contrib/*/.cue/` (`contrib/dev-cue/build.gate.ts:29`). So the build cannot update that
copy, and with the old copy `run()` drops `runs`. The copy has also drifted already: it
lacks `failure()` (`internal/gate/kit/gate.ts:396`), and no test compares it with the kit.
`install.sh` writes the installed kit from the binary (`contrib/dev-cue/install.sh:31`), so
the copy serves only the tests. A person fixes this before the build (see "Slices"). After
that, the build changes:

- **`lib.ts`**: add `runFooter(runs: EndedRun[]): string`. It returns:
  - `""` when `runs` is empty;
  - ` · run:rat36 · $1.87` for one run;
  - ` · run:rat36 · $1.87 · 3 runs, $4.20 in total` for more than one run;
  - `cost unknown` in place of a dollar amount that is `null`.

  Dollar amounts have two decimals. The total comes from `totalCost`.
- **`prBody`** (`lib.ts:164-169`) gets an optional `runs`. It adds `runFooter(runs)`
  before the final `._`:
  `_Written by the cue job council-engineering for item iwmq3 · run:rat36 · $1.87._`
- **The `ended` hooks** add `runs` to the fields that they take from `ctx`, and pass it to
  `prBody`: `council.gate.ts:92`, `build.gate.ts:297`, `spec.gate.ts:88`, and
  `triage.gate.ts:84`.
- **The `ended` test helper** in `build.test.ts:162` takes an optional `runs` and passes it
  to `run()`.

## 3. Data and state

### The `runs` field in each case

| Case | `runs` |
|---|---|
| The item is `done`, `gone`, or `dismissed` after one or more runs | Every run of the generation, oldest first. The last entry is the last run, whatever its status. |
| The skill reported `done`, then the run hung until the job's `limit.timeout` | The last entry has status `canceled` and its cost by the cost rule. The item stays `done` (`items.go:562`). |
| `reopened` (the old generation ends) | The runs of the old generation. `ended` runs before the reopen raises `gen` (`items.go:241`, `:723`). |
| `item.stale: true` | The same list. Run data does not depend on the item's types. |
| No run started, such as when prepare used up its attempts, or a dismiss before a claim | `[]` |
| An item claimed before the upgrade | Its newest run, from the one-time insert. Runs that a retry cleared before the upgrade are missing. |
| An old daemon sends the request without `runs` | `[]`, from `run()` in the kit |

The last row is rare. `cue gate init` writes the kit from the cue binary
(`internal/cli/gatecmd.go:57`), so a kit 5 gate normally runs under a daemon that sends
`runs`.

`runs` holds only the current generation. A reopen writes a new PR, so the old
generation's costs do not belong in it. See open question 1.

An attach (`store.KindAttach`) is not in `runs`. It claims no item, so it never sets
`items.run_id`, and the trigger writes no row.

### The cost of one run

A run's `cost` is:

1. `runs.cost` when it is greater than 0. The daily budget counts the same number
   (`runs.go:792`, `:814`), so the footer and the budget agree.
2. Else `run_usage.cost` when the run has a `run_usage` row and its `source` is not
   `"none"`. This can be a real 0.
3. Else `null`: cue does not know the cost.

The `source` values are `events`, `transcript`, and `none` (`internal/usage/usage.go:27`).

Rule 2 matters for a lost run. Both restart paths end a lost run with a cost of 0:
`checkReboot` (`internal/daemon/daemon.go:172-181`), and `recover` → `watch` → `shimLost`
(`runs.go:828-835`, `:607-621`, `:742-751`). The usage that `endRun` reads from the run's
events then gives the cost. This works only because the usage write is now in the same
transaction.

### Order of events

After this change, `ended` for an item starts only when:

- the item is `done`, `gone`, or `dismissed` (the trigger, unchanged), or a reopen queued
  it; and
- no run in the item's generation is `running` (new in `NextHook`).

When a run ends, one transaction writes its status, `runs.cost`, `run_usage`, the daily
cost, and the items' outcome. So a pending `ended` always finds the cost in the store.

This holds after a crash too. Either the whole transaction committed, or the run is still
`running`. At start, `recover` calls `watch` for each `running` run (`runs.go:828-835`).
`watch` ends the run with `finish` when the shim wrote its exit record (`runs.go:596-605`),
or with `shimLost` when the shim is dead (`runs.go:607-621`). A live shim is adopted again,
and its run ends as normal.

The wait has a limit. The shim stops the harness at the job's `limit.timeout`
(`internal/shim/shim.go:422-425`), which defaults to 20 minutes
(`internal/job/job.go:254-256`).

### Upgrade

- `item_runs` and its two triggers are new. `CREATE TABLE IF NOT EXISTS` and
  `CREATE TRIGGER IF NOT EXISTS` add them to an existing store. The one-time insert fills
  `item_runs` from `items.run_id`. No manual step runs.
- The `types` hash covers only the vars, cursor, data, and prepared schemas
  (`gate.ts:219-220`). The new field does not change it, so no item becomes stale.
- A gate on kit 4 builds `EndedCtx` field by field (`gate.ts:373`), so it ignores `runs`.
  It keeps working with no change.

## 4. Security

The change gives a gate read access to data that cue already shows in `cue runs` and
`cue stats`: run IDs, statuses, and costs. It gives a run, a job, or a delivery no new
power. The gate gets the IDs and costs of its own item's runs only.

The guard checks the tool calls of a run. The hook request goes from the daemon to the
gate on stdin, and no run sees it. So `internal/guard/attacks_test.go` needs no new input.

## 5. Tests

### `internal/store`

- `item_runs` after a claim, a `failed` report and a second claim in the same generation,
  an answer (reply run), and a reopen to generation 2. Each case checks the rows and their
  `gen`.
- `ItemRuns` returns the runs in claim order, also for two runs that started in the same
  second, with the cost rule applied: `runs.cost > 0`;
  `runs.cost = 0` with a usage row of source `events` and cost 0 (a real 0); `runs.cost =
  0` with a usage row of source `events` and cost 1.20 (a lost run); no usage row
  (`null`); source `none` (`null`).
- `NextHook` returns no item while a run of its generation is `running`, also a run that
  `items.run_id` no longer names. It returns the item after `EndRun`. Without the new
  condition, this test fails. A due `prepare` hook is not held back by a running run.
- `Open` on a store with items that have a `run_id` and no `item_runs` rows inserts the
  rows. A second `Open` changes nothing.
- Deleting an item, such as with `PruneEnded`, deletes its `item_runs` rows.

### `internal/daemon` (`hooks_test.go`)

- A fake gate writes its stdin to a file. The `ended` request has `runs` with the run's
  ID, status, and cost. For an item with no run, it has `"runs": []`.
- An item that the skill reports `done` while its run still runs gets no `ended` until
  `endRun`.
- The test calls `d.endRun` on a daemon from `hookDaemon`. After it, the run has a
  `run_usage` row and the daily cost includes the run.

There is no test for a failed usage write. `Store` has no seam to make that write fail, and
a seam for one test is not worth it.

### Gate kit (`kit.test.ts`)

- `run(g, "ended", req)` without `runs` gives `ctx.runs = []`.
- With `runs`, `ctx.runs` equals the input. An unknown status string passes. A bad shape,
  such as a string cost, throws a `GateError`.
- `totalCost` for `[]` (0), for two known costs, and for a list with one `null` (`null`).

### dev-cue gate tests

- `runFooter` for no run, one run, two runs, and a `null` cost.
- `prBody` with and without `runs`.
- Each gate's `ended` test passes `runs` and checks the footer.

## 6. Rollout

- **CI**: no new job. The new tests run in the current Go and kit test jobs.
- **Release**: the release notes say two things:
  - The `ended` request has a new field, `runs`, the kit is version 5, and it exports
    `totalCost`.
  - `ended` now waits until no run of the item still runs. For dev-cue, the PR opens when
    the run ends, not when the skill reports the item done. The wait is at most the job's
    `limit.timeout`.
- **Upgrade**: no manual step. The daemon adds the table and the triggers at start.
- **Docs**:
  - `docs/design.md:348-349` (the request): add `runs` and the cost rule.
  - `docs/design.md:359` (the `ended` hook): say that `ended` gets the generation's runs.
  - `docs/design.md:148` and `:357` need no new text. The `NextHook` change makes the code
    match them.
  - `contrib/dev-cue/SUMMARY.md:5` (the footer): add the run and the cost.
    `contrib/dev-cue/README.md:45` only points to SUMMARY.md and needs no change.
- **What breaks for an existing user**: nothing. A gate that ignores `runs` works as
  before.

## 7. Alternatives

- **One `last` object plus `count` and `total`** (the gate author's first proposal). It is
  easier to read in a gate. The council chose the list and a `totalCost` function: the
  list is the one source of truth, a `total` field could disagree with it, and a gate gets
  the last run with `runs.at(-1)`. The gate author accepted this with `totalCost`. Both
  shapes leave room for a later per-subagent breakdown, as an optional field on each run.
- **`runs: EndedRun[] | null`, with `null` for "cue sent no run history"** (the gate
  author, round 2). It tells an old daemon from an item with no runs. The council rejected
  it: it adds a case to every gate for a rare mix of a new kit and an old daemon. The
  one-time insert covers items from before the upgrade.
- **Only the last run, no total, and no new table** (the maintainer's first question). This
  is the smallest change. The task asks for the total, so the council kept it.
- **Find an item's runs by `runs.job` and `runs.key`.** This needs no table. It can
  count the runs of other items with the same key, so the total can be wrong.
- **Write `item_runs` from `ClaimItems` and `AnswerItems`.** This works today, but a new
  path that sets `run_id` can forget the row. The trigger cannot.
- **Read the cost from `run_usage` only.** `run_usage.cost` comes from the events. The
  daily budget uses `runs.cost`, and the two can differ. The council chose `runs.cost`
  first, so the footer and the budget agree.
- **Leave the order as it is, and send `null` when the cost is missing.** This needs no
  change to `NextHook` or `endRun`. But most dev-cue PRs would then show "cost unknown",
  because the skill reports done before the run ends.
- **Keep the dev-cue kit copy and refresh it with `cue gate init --force`**
  (`internal/cli/gatecmd.go:57`) after each kit change. This is a manual step that nothing
  checks. The copy already lacks `failure()`, so this drift has happened before. The
  council chose symlinks.
- **Write a usage row with `source = "none"` when the usage write fails** (the operator,
  round 2). The operator feared that a failed write blocks the run forever, because
  `watch` retries `endRun` (`runs.go:600-603`). The write fails only when the database
  fails. In that case `EndRun` in the same transaction fails too, as it can today. So the
  change adds no new way to block a run.

## 8. Slices

One slice, after one step by a person.

1. **Before the build, a person** replaces `contrib/dev-cue/.cue/gate.ts` and `run.ts` with
   symlinks to `internal/gate/kit/`, as `contrib/dev-listen/.cue/` does, and deletes
   `contrib/dev-cue/.cue/kit.sum`. The person merges this to `main` before CUE-5 goes to
   Ready. The build cannot do it, because the build gate refuses changes under
   `contrib/*/.cue/` (`build.gate.ts:29`). The build gate keeps symlinks that the start
   commit already has (`build.gate.ts:74-83`).
2. **The build job** then builds all of CUE-5 in one PR: the store, the daemon, the
   request, the kit, the logs, the dev-cue footer, the docs, and their tests. In the same CI
   run, the dev-cue tests use the new kit (`internal/gate/contrib_test.go:69-81`). So a kit
   change that breaks a dev-cue gate fails CI.

Two slices with the symlink step between them do not work well. The build gate makes one
build item for each Ready task with a spec (`build.gate.ts:207-213`), and it does not read
task dependencies. So a second slice needs its own task and spec, and a person to set it to
Ready at the right time.

## 9. Open questions

1. **Does the total cover the current generation, or every generation of the item?**
   The task says "all the item's runs". The council suggests the current generation,
   because each generation gets its own `ended` and its own PR. `item_runs` keeps `gen`,
   so a later change can widen the scope.
2. **Who does the symlink step, and when?** The design needs it on `main` before CUE-5
   goes to Ready (see "Slices"). The council suggests that the reviewer of this PR does it
   as a small commit of its own, before CUE-5 moves on.
3. **Should the item view show why `ended` waits?** For up to the job's `limit.timeout`, a
   waiting hook looks like a stuck one: `NextHook` skips the item and records nothing. The
   operator asks for "ended waits for run rat36" in the item view. The council suggests a
   separate task, because it touches the TUI and the CLI.
4. **Should `endRun` store the events cost in `runs.cost` when the harness sends no
   cost?** Today such a run, such as a lost run, has `runs.cost = 0`, and the daily budget
   misses it. This design shows the events cost in the footer (rule 2) but does not change
   the budget. The council suggests a separate task.
