# CUE-32: Revisions as a feature of cue

## Decision page
Today the dev-cue gates run revisions. A revision is a separate item, and the count of
revisions lives in PR comment markers. This task moves the count and the request record into
the cue store. A request on a finished item starts the next generation of the same item. The
job setting `max_revisions` limits the count, and the daemon enforces it.

This spec is slice 1 of 4. It changes the daemon only: store, gate protocol, and job
settings. Slices 2 to 4 are separate tasks (kit and gates, deletion of the old code, and
`cue show` with the TUI). The design is in `docs/specs/cue-32/engineering.md`, and this spec
follows it.

Decisions (the engineering design settled each one; merging accepts them):
1. A request carries IDs only, never text. The kit keeps the trust rules (`requestFrom`).
2. After the old code goes away, a lost `cue.db` resets the counts. Accept it, because
   `before-on` still bounds the reviews.
3. `vars.max_revisions` works for one release with a `cue validate` warning. When both
   `vars.max_revisions` and `max_revisions` are set, `cue validate` fails.
4. cue never deletes `requests` rows in this task. A row is about 150 bytes.
5. A request on an `unsure` item starts the next generation, as a reopen does.
6. Two daemons on one repository are not supported.

Not in scope:
- The kit, the five gates, and the marker import (slice 2).
- Deletion of `pollRevisions` and the `revise` item kind (slice 3).
- `cue show`, `cue logs`, and TUI output (slice 4).
- A time limit on `requests` rows, and a command that rebuilds counts from comments.

What the guard still refuses: No change. A run gets no new command, path, secret, or egress.

## Build appendix
### Problem
The daemon has no model for a revision. Each gate keeps the count and the used requests in
HTML markers in PR comments, and it keeps a revised item alive by adding it again from its
`open` and `stale` lists. This is about 1,020 lines in `contrib/dev-cue/lib.ts` and 40 to 60
lines in each of five gates. The user also asked on 2026-11-06 how review feedback triggers
a build. A person can delete a marker comment and reset the count.

### Goal
- A gate reports a request on the item that opened the PR. The store starts the next
  generation of that item once, and counts it.
- `max_revisions` (0 to 10, default 3) stops a request over the limit. 0 turns revisions off.
- A crash, a restart, `cue item clean`, and a prune never run a request twice or reset the
  count.
- A revision keeps `pr_link`. A plain reopen still clears it.
- A request that arrives while the item runs is kept, and starts when the item ends.

### Design
Follow `docs/specs/cue-32/engineering.md`, sections `internal/store`, `internal/gate`,
`internal/job`, and Data and state. Line numbers there were taken when the design was
written, and some have moved: find each function by name. This slice builds:

**Store schema** (`internal/store/store.go`).
- Add the table `requests` with the columns and primary key `(job, source_id, request)` from
  the design. Create it with `CREATE TABLE IF NOT EXISTS`.
- Add the `items` columns `revision`, `request`, `pending_revision`, and `pending_request`
  through `addColumns` (`store.go:259`), with zero defaults.
- Replace the trigger `items_progress_gen` (`store.go:241`). The new trigger clears `pr_link`
  only when `NEW.request = ''`. At open, run `DROP TRIGGER IF EXISTS items_progress_gen`
  and create the new trigger in one transaction. `CREATE TRIGGER IF NOT EXISTS` alone never
  updates an existing `cue.db`.

**The transition** (`commitGate`, `internal/store/items.go`). For a `GateItem` with a
`Request` (type at `items.go:133`), after the queue check, apply the six steps of the design
in order: old request, queue full, reopen, limit, dismissed or gone, and open item
(`pending`). Follow the reopen path that exists in `items.go` (`becomesReady` branch and
the `pending_title`/`pending_data` branch).
- The `becomesReady` branch sets `request`, `revision`, and the row's `gen` in the same
  `UPDATE` that bumps `gen`.
- The branch that waits for `ended` sets `pending_request` and `pending_revision`.
  `EndedDone` (`internal/store/hooks.go:152`) copies them, sets the row's `gen`, and clears
  them where it clears `pending_data`.
- `markGone` and a dismiss that drop a waiting reopen set the row `refused`, reason `ended`.
- Each later gate commit of the job promotes the oldest `pending` row of each item that is
  now `done`, `unsure`, or `stuck`.
- No path writes a `used` row without the generation or the pending columns in the same
  transaction. A plain `reopen` and `cue retry` set `request` and `revision` to zero values
  and add no row.

**A refused prepare.** The prepare reply gets `refused: "<reason>"`, from the fixed list
`stopped`, `stale`, `not-writer`, `bad-review`, `bad-commit`, `hand-push`, `dismissed`.
The store sets the row `refused`, so it does not count. The item returns to `done` with
`ended` reason `refused`, keeps `pr_link`, and the attempt count does not change.

**Gate protocol** (`internal/gate`).
- `GateItem` gets `Request *Request` with the fields `id`, `from`, `by`, `scope`, `imported`.
  Validation, in `internal/gate` before the commit:

  | Field | Rule |
  |---|---|
  | `id` | `^[0-9]{1,20}$` |
  | `from` | `writer` or `review-job` |
  | `by` | GitHub login pattern, at most 44 bytes; empty only with `imported` |
  | `scope` | `^[a-z]{1,8}:[0-9]{1,10}$` |
  | `imported` | optional: `used` or `refused` |

  An unknown field is an error. A request from a gate that is not protocol 2 with hooks is
  an error.
- The check input gets `features: ["requests"]` and `notices` (at most 50 `refused` rows with
  `noticed = 0`). The check reply gets `noticed: [<request id>]`; the store sets
  `noticed = 1` in the commit.
- The prepare, ended, and progress inputs get `item.revision: {n, max, request, from, by}`
  for a revision generation.
- Imported rows (`imported` set) reopen nothing and use `INSERT OR IGNORE`.

**Job setting** (`internal/job/job.go`). Add `max_revisions` next to `MaxAttempts`
(`job.go:196`; default code at `job.go:338`): range 0 to 10, default 3. A check reply cannot
set it. When the job file has `vars.max_revisions` and no `max_revisions`, use the var, and
`cue validate` warns with the new key. When both are set, `cue validate` fails.

**docs/design.md.** Add one row to the item transition table for each numbered step and for
a refused prepare. Add `requests` to the store tables. Add the new gate protocol fields.
Update the revision section: the store holds the count, and the kit (slice 2) holds the trust
rules. Update `README.md` and `contrib/dev-cue/README.md` for `max_revisions`.

### Security
No change to the guard, the policy, or the secrets. `internal/guard/attacks_test.go` does not
change. The new input is the gate's request, which comes from third-party PR content.
- The request holds IDs and validated login text only. No review text enters an argument,
  an environment variable, or the "Item fields" table.
- The daemon checks the shape only. The trust rules stay in the kit (slice 2).
- `max_revisions` comes only from the job file.
- The `requests` key is the job and source ID, so a prune or a clean cannot reset the count.

The `internal/gate` tests below name the attack inputs: a login with `\x1b[`, a login with a
newline, a non-numeric ID, and a `from` outside the list.

### Tests
`internal/store` (one test per numbered step, and these):
- The same request twice makes one row and one generation.
- A full `maxQueue` writes no row; the next commit with room starts the request.
- A gone report before `EndedDone` refuses a waiting request.
- A `refused` prepare reply keeps the count and `pr_link`.
- `pr_link` survives a revision and clears on a plain reopen.
- A store from the previous release gets the new trigger at open (extend
  `progress_test.go:234`).
- A prune and a clean keep `requests` rows; an imported `refused` row does not count.
- `cue retry` of a revision generation adds no row.
- A request on a busy item stays `pending`, then starts when the item ends.

`internal/gate`: refuse each bad field from the table above, an empty `by` without
`imported`, an unknown field, and a request from a gate without hooks. A check reply cannot
set `max_revisions`. `notices` and `noticed` round-trip.

`internal/job`: the range 0 to 10, the var fallback with its warning, and both set fails.
