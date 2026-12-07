# CUE-32 engineering design: revisions as a feature of cue

## Summary

Three facts about today's code come first:

- A revision today is a separate item, with the source ID `<task>:revise@<review>`
  (`contrib/dev-cue/lib.ts:1804`). It is not a new generation of the item that opened the
  PR.
- The trigger `items_progress_gen` (`internal/store/store.go:234-238`) clears `pr_link` on
  every new generation. That is wrong for a revision, which keeps its PR. The trigger is
  created with `CREATE TRIGGER IF NOT EXISTS`, so a change to it never reaches an existing
  `cue.db` unless the store drops it first.
- The reopen of an item whose `ended` hook has not run yet does not start a generation. It
  stores `pending_title` and `pending_data` (`internal/store/items.go:253-260`), and
  `EndedDone` starts the generation later (`internal/store/hooks.go:148-155`).

The design: a revision is a reopen that carries a **request**: an ID, a kind, a login, and
a scope, and no text. The gate reports it on the item that opened the PR. The store
records it in a new table, `requests`, in the transaction that starts the generation, and
enforces `max_revisions`, a new job setting. The trust rules move unchanged into the kit.
For one release, the kit imports the PR markers, so open PRs keep working.

## Design

### `internal/store`

**The transition.** The reopen path already starts the next generation of a terminal item
(`items.go:231-278`). A request uses that path. In `commitGate`, for a `GateItem` with a
`Request`, after the queue check (`items.go:232-235`):

1. When a row for the request exists, the request is old: update `last_seen`, as the
   `default` case does (`items.go:279-284`).
2. When the item does not fit the queue, write no row. The item is `Deferred`, the cursor
   stays (`items.go:308`), and the gate reports the request again.
3. When the item is `done`, `unsure`, or `stuck`, and the count of `used` rows for its
   job, source ID, and scope is below `max_revisions`: insert the row as `used` and reopen
   the item.
   - When the item takes the `becomesReady` branch (`items.go:261-278`), the same
     `UPDATE` sets `request` and `revision` on the item, and the row's `gen`.
   - When the reopen waits for `ended` (`items.go:253-260`), the `UPDATE` sets
     `pending_request` and `pending_revision`. `EndedDone` (`hooks.go:152-155`) copies
     them to `request` and `revision`, sets the row's `gen`, and clears them where it
     clears `pending_data`. A gone report or a dismiss that drops the waiting reopen
     (`markGone`, `items.go:326-347`) sets the row `refused`, reason `ended`.
4. When the count is at `max_revisions`: insert the row `refused`, reason `limit`. The item
   does not change.
5. When the item is `dismissed` or `gone`: insert the row `refused`, reason `ended`. A
   dismiss is the user's stop, so a request does not undo it.
6. When the item is open (`preparing`, `ready`, `in_flight`, `started`, `waiting`): insert
   the row `pending`. Each later gate commit of the job takes the oldest `pending` row of
   each item that is now `done`, `unsure`, or `stuck`, through step 2, 3, or 4. A request
   that arrives while a run works is not lost.

No path writes a `used` row without, in the same transaction, the generation or the
pending columns. A plain `reopen` sets `request` and `revision` to zero values.

**A refusal in `prepare`.** The kit checks the request again in `prepare` (see below). A
refusal there is not a failure. The prepare reply gets `refused: "<reason>"`, with a reason
from a fixed list (`stopped`, `stale`, `not-writer`, `bad-review`, `bad-commit`,
`hand-push`, `dismissed`). The store sets the row `refused` with the reason, so it does not
count against `max_revisions`. The item goes back to `done`, with `ended` reason
`refused`, and keeps `pr_link`. The attempt count does not change.

**The `pr_link` trigger.** `items_progress_gen` clears `pr_link` only when the new
generation has no request: `WHEN NEW.gen != OLD.gen AND NEW.request = ''`. The `UPDATE`
that bumps `gen` also sets `request`, so the trigger sees it. At open, the store runs
`DROP TRIGGER IF EXISTS items_progress_gen` and creates the new trigger in one
transaction, so an existing `cue.db` gets it.

**Recovery.** A revision generation is a normal generation, and the transition table
(`docs/design.md:116-153`) applies:

- A crash before the commit loses nothing: the cursor did not advance
  (`docs/design.md:172`), so the next check reports the request again.
- A crash after the commit cannot run it twice: the primary key refuses a second row.
- A crash before `EndedDone` keeps the request in `pending_request`; `ended` runs again.
- A run that dies mid-revision makes the item `unsure` or `ready`, as today. `cue retry`
  runs the same generation (`items.go:758-777`) and uses no second request. A failed
  revision still counts (`lib.ts:622`).

### `internal/gate`

`GateItem` (`items.go:133-141`) gets `Request *Request`. `internal/gate` validates it
before the commit. It refuses the item for any bad field, and for a request from a gate
that is not protocol 2 with hooks: a gate with no hooks gets no new generation on a reopen
(`items.go:267-270`).

| Field | Rule |
|---|---|
| `id` | `^[0-9]{1,20}$` (`REVIEW_RE`, `lib.ts:599`) |
| `from` | `writer` or `review-job` |
| `by` | `GH_LOGIN_RE` (`lib.ts:597`), at most 44 bytes with `[bot]`; empty only with `imported` |
| `scope` | `^[a-z]{1,8}:[0-9]{1,10}$`, such as `pr:42` |
| `imported` | optional: `used` or `refused` |

The request has no text field. An unknown field is an error.

The check input gets `features: ["requests"]`. The prepare, ended, and progress inputs get
`item.revision: {n, max, request, from, by}` for a revision generation. The check input
also gets `notices`: at most 50 `refused` rows with `noticed = 0`, each with its source ID,
request ID, scope, and reason. The check reply gets `noticed: [<request id>]`, and the
store sets `noticed = 1` for those rows in the commit.

### `internal/job`

`max_revisions` is a job setting next to `max_attempts` (`internal/job/job.go:179`), range
0 to 10 (the range of `lib.ts:1821`), default 3 (`MAX_REVISIONS`, `lib.ts:593`). 0 turns
revisions off for the job. The check reply cannot set it.

For one release, when a job file has `vars.max_revisions` and no `max_revisions`, cue uses
the var, and `cue validate` warns with the new key. When both are set, `cue validate`
fails. Slice 3 removes the fallback.

### The kit: `internal/gate/kit/github.ts`

These move without change from `contrib/dev-cue/lib.ts`, with their tests from
`lib.test.ts` and `review.test.ts`: `requestFrom` (`lib.ts:1338-1366`), `canWrite`,
`cueMade`, `cueMadeHead`, `isPerson`, `prCounts`, `stopLifted`, the ledger
(`lib.ts:917-983`), `readComments`, and `readReviews`. `BudgetError` is there already
(`github.ts:95`).

Three new functions:

- **`requests(ctx, prs, cursor)`**: the rewrite of `findRequests` (`lib.ts:1382-1470`). It
  keeps every rule of today, each with a test:
  - only PRs that `prCounts` accepts (`lib.ts:1387`);
  - the cursor on `updated_at`, and the call budget (`REVISION_CALLS`);
  - the `revisions on` marker (`lib.ts:1423`), and `before-on` (`lib.ts:1434`), so a
    review from before revisions started is never a request;
  - the review state and ID filters (`lib.ts:1428-1431`);
  - `requestFrom`, and the `cue-stop` check (`lib.ts:1451-1453`);
  - one log line per changed decision (`lib.ts:1407`), with no review text.

  It returns typed `Request` values. It does not count the limit: the store does. Without
  `requests` in `features`, it returns nothing, logs "revisions need a newer cue", and
  keeps the old cursor.
- **`revisionInput(ctx, item)`**: the input half of `startRevision` (`lib.ts:1850-1945`),
  for `prepare`. It reads the review again, runs `requestFrom` again, and checks the stop
  label and a moved head (`lib.ts:1866-1904`). Hours can pass between the check and
  `prepare`. A refusal returns the typed `refused` reason. Otherwise it posts the
  `started` comment and writes `revision.md` through the fenced `revisionInput`
  (`lib.ts:1500`).
- **`postNotice(ctx, notice)`**: posts the `limit` or `stopped` comment for a `notices`
  row, through `postOutcome` (`lib.ts:998`), which posts once.

**The import**, for one release. Before `requests` judges reviews on a PR, it reports:

- each trusted `started` marker (`ledger.used` with kind `started`, `lib.ts:962`) as
  `imported: "used"`, which counts;
- each trusted `refused` marker (`lib.ts:967`) as `imported: "refused"`, which does not
  count;
- the review ID of each open `:revise@` item of the job (from `open` and `stale`) as
  `imported: "used"`. Such an item may be `ready` with no `started` marker yet, so without
  this the same review would run twice.

Imported rows reopen nothing, have `by` empty (markers hold no login, `lib.ts:666`), and
only add to the store. `INSERT OR IGNORE` makes the import safe to run twice.

### The gates

Each of the five gates drops `pollRevisions`, the keep-alive of `open` and `stale` revise
items (`build.gate.ts:336-370`, `council.gate.ts:120-150`, and the same in `spec` and
`triage`), and, in slice 3, the `revise` item kind. A gate calls `requests`, adds each
request to its base item (`${task}:build` at `build.gate.ts:193`, `${task}:${stage}` at
`council.gate.ts:180`), and posts each notice. `prepare` and `ended` branch on
`item.revision`.

`reviseDocument` (`lib.ts:2040-2117`) and `commitRevision` stay in `lib.ts`: they push the
job's document, and hold no revision state.

### `cmd/cue` and the TUI

`cue show item:<id>` prints one line under the status: `revision 2 of 3: writer vic,
review 2381234567`, and one line per refused row: `request 2381234599 refused: limit`. The
TUI item detail shows the same lines, and the item row shows `r2`. The lines hold only
validated fields, so no review text or terminal escape reaches the screen. `cue logs
item:<id>` gets one line per request decision: `n/max`, the request ID, the login, and the
state.

## Data and state

**New table.**

```sql
CREATE TABLE IF NOT EXISTS requests(
  job TEXT NOT NULL, source_id TEXT NOT NULL, request TEXT NOT NULL,
  scope TEXT NOT NULL, from_kind TEXT NOT NULL, by TEXT NOT NULL,
  state TEXT NOT NULL,         -- pending, used, refused
  reason TEXT NOT NULL DEFAULT '', gen INTEGER NOT NULL DEFAULT 0,
  imported INTEGER NOT NULL DEFAULT 0, noticed INTEGER NOT NULL DEFAULT 0,
  at INTEGER NOT NULL, last_seen INTEGER NOT NULL,
  PRIMARY KEY(job, source_id, request));
```

The key is the job and source ID, not the item's uid. `cue item clean` and `PruneEnded`
delete item records (`docs/design.md:1948`, `items.go:718-730`), but neither deletes
`requests` rows, so a prune cannot reset the count. A row is about 150 bytes.

**New columns on `items`**, through `addColumns` (`store.go:252`): `revision`, `request`,
`pending_revision`, and `pending_request`, with zero defaults.

**The markers.** Until slice 3, the kit keeps posting the `started`, `refused`, and outcome
markers in its comments (`lib.ts:664-683`), so a cue one release older still works. Slice 3
deletes the import and stops the `started`, `refused`, and outcome markers; the comments
stay, without the marker. After slice 3, the store is the only record of the count. The
`revisions on` marker stays, because `before-on` reads it. The `cue:review` and
`cue:automerge` markers stay, because `requestFrom` and `auto-merge` trust them
(`docs/design.md:1983-1998`).

**`docs/design.md`.** The item transition table (`141-153`) gets one row for each numbered
step of the transition and for a refusal in `prepare`. The store tables (`1485`) get
`requests`. The gate protocol gets the new fields. The revision section (`1939-1998`) says
that the store holds the count and the kit holds the trust rules, and names the release of
slice 3. `README.md:190` and `contrib/dev-cue/README.md` change for `max_revisions`.

## Security

A run gains nothing new: no command, path, secret, or egress.
`internal/guard/attacks_test.go` does not change.

The new input is the gate's request. The gate is trusted code, but its input is a third
party's PR. So:

- The request carries IDs only. Review text goes only to `revision.md`, fenced with a
  nonce (`lib.ts:1500-1517`). Item data reaches the prompt's "Item fields" table without a
  fence, so text there would be an injection path.
- The daemon checks the shape; the kit checks the trust. The daemon cannot see a gate bug
  that labels any review `writer`, so the rules stay in one kit function with one test per
  rule.
- The import trusts only markers that `ledger` accepts: by the App, by a Bot, and never
  edited (`lib.ts:940`, `953`). A writer who deletes an App comment cannot reset the
  count, because the store keeps it.
- `max_revisions` comes only from the job file.

## Tests

**`internal/store`**, one test for each numbered step of the transition, and these:

- The same request twice makes one row and one generation.
- A full `maxQueue` writes no row; the next commit with room starts the request.
- A gone report before `EndedDone` refuses a waiting request.
- A `refused` prepare reply keeps the count and `pr_link`.
- `pr_link` survives a revision and clears on a plain reopen.
- A store of the previous release gets the new trigger at open.
- A prune and a clean keep `requests` rows; an imported `refused` row does not count.
- `cue retry` of a revision generation adds no row.

**`internal/gate`**: a request with a non-numeric ID, a `from` outside the list, a login
with `\x1b[` or a newline, an empty `by` without `imported`, a bad scope, an unknown field,
and a request from a gate without hooks are each refused. A check reply cannot set
`max_revisions`.

**`internal/job`**: the range 0 to 10; the var fallback with its warning; both set fails.

**Kit (`internal/gate/kit/testdata`)**: the moved tests from `lib.test.ts:188-813`,
unchanged; one test for each rule of `requests`; a forged marker in a person's comment; an
edited App marker; a marker from another Bot; no `requests` feature; the import twice; an
open `:revise@` item in `ready` whose review is not reported as new.

**`test/upgrade-check.sh`**: a store and PRs from the previous release, with an open
`:revise@` item in `ready` and one `in_flight`, upgrade with no manual step. A second run
changes nothing. A revision after the upgrade keeps `pr_link`.

## Rollout

1. **Daemon and kit first.** A new daemon adds the table, the columns, and the trigger at
   start. A gate on the old kit sends no request, so nothing changes for it.
2. **The gates next**, through `cue update` (CUE-37). On the first check, the kit imports
   the markers and the open `:revise@` items. No step needs a person.
3. **Open `:revise@` items finish on the old path.** The gates of slice 2 keep the old
   `revise` code for items that exist, and report no new ones. `cue upgrade-check` lists
   the open `:revise@` items.
4. **Slice 3 ships one release later.** It deletes `pollRevisions`, `startRevision`,
   `findRequests`, the keep-alive in five gates, the `revise` item kind, the import, the
   `started`, `refused`, and outcome markers, and the `vars.max_revisions` fallback.
5. **What breaks.** A job file with `vars.max_revisions` gets a warning for one release,
   then an error. A new gate on an old daemon starts no revision and logs why. After
   slice 3, a lost `cue.db` loses the revision counts (see Open questions).

## Alternatives

- **The trust rules in the daemon.** The daemon would need a GitHub client and a token.
  All four personas rejected it.
- **The count on the item row.** A prune or a clean deletes the row and resets the count.
- **Keep the markers and the import forever.** The operator wanted them as a rebuild after
  a lost `cue.db`. The maintainer showed that two records of one count drift. The chair
  adopted one release of overlap.
- **Keep the revision as its own item.** It keeps the keep-alive code that the task asks
  to remove.
- **A new item status `revising`.** It adds a column to every crash row. A reopen does the
  same with no new status.

## Slices

1. **Store and transition** (daemon only): everything under `internal/store`,
   `internal/gate`, and `internal/job` above. Tested with fake gate replies.
2. **The kit and the gates**: the moved trust rules, `requests`, `revisionInput`,
   `postNotice`, and the import. The gates keep the old path for existing `:revise@` items.
3. **Delete the old code**, one release after slice 2, as Rollout step 4 says.
4. **`cue show`, `cue logs`, and the TUI** line.

## Open questions

1. **A rebuild after a lost `cue.db`.** After slice 3, a lost store resets the counts, and
   an old review could start again. The chair suggests: accept it, because `before-on`
   still bounds the reviews, and a lost store already loses all item state. The operator's
   alternative is an explicit command that imports the comments; it would need the
   markers to stay.
2. **`vars.max_revisions`: warn or fail?** The chair suggests a warning for one release,
   so that the upgrade needs no manual step. The maintainer prefers that the load fails at
   once, with a message that names the new key.
3. **When does cue delete `requests` rows?** The chair suggests never in this task: the
   rows are small. A later task can add a time limit.
4. **A request on an `unsure` item** starts the next generation, as `reopen` does. The
   run may have pushed part of a change. The chair suggests keeping it; a person may
   prefer that it waits.
5. **Two daemons on one repository** each count alone. The chair suggests: not supported.
