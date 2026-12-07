# CUE-33: Item counters and steps without a run

This spec is slice 1 of 2: **counters**. Slice 2 (**actions**) is task CUE-33.2. The design
is in `docs/specs/cue-33/engineering.md`. It is approved. This spec follows it.

## Problem

The build gate limits CI fix rounds and merges of main (`MAX_FIXES`, `MAX_MERGES`,
`contrib/dev-cue/build.gate.ts:71-73`). The daemon has no place to keep a count. The gate
counts commit titles instead: "Fix CI for <task>, round " (`build.gate.ts:288-289`) and
"Resolve conflicts with main for <task>, round " (`build.gate.ts:263-264`). A commit with
another title, or a squash, breaks the count. The gate also reads up to 100 commits from
GitHub on every check to get the number.

The task asks for a counter on an item. That does not work for the build gate. Each fix
round and each merge round is a new item (`<task>:fix@<sha12>`, `build.gate.ts:295`;
`<task>:merge@<sha12>`, `build.gate.ts:267`), so a counter on one item never passes 1. The
design keys a counter by a **scope** that the gate names, such as `CUE-33#212` (task and PR
number).

## Goal

- A job has named counters in the store, kept by job and scope.
- A check reply raises a counter through an item that it reports. A repeated check, a dry
  check, and an item that deduplication ignores raise nothing.
- The check request gives the gate every counter of its job, and the limits from the job
  file.
- A job file sets limits with `limit.counters`. When a raise passes a limit, cue creates the
  item as `stuck` with a reason that names the counter, the scope, and the limit.
- `build.gate.ts` reads its fix and merge rounds from counters. It no longer reads commit
  titles.
- The TUI and `cue show` show the counters of an item.
- An existing store and existing job files keep working, with no step for the user.

## Not in scope

- Actions: the `action` hook, the status `acting`, and the move of `auto-merge.gate.ts` and
  the clean merge of main out of `check`. That is slice 2 (CUE-33.2).
- A way to lower, set, or reset a counter. A reply and a run cannot do it. No `cue report`
  verb changes.
- A time-based prune of counters.
- Removal of `c.dry` from the kit.

## Design

### Store: `internal/store`

**New table**, added with `CREATE TABLE IF NOT EXISTS` in `schema` (`store.go:20-138`):

```sql
CREATE TABLE IF NOT EXISTS counters (
  job TEXT NOT NULL, scope TEXT NOT NULL, name TEXT NOT NULL,
  value INTEGER NOT NULL DEFAULT 0, updated INTEGER NOT NULL,
  PRIMARY KEY (job, scope, name)
);
```

**New column**, in `columns` (`store.go:168-201`): `items.scope TEXT NOT NULL DEFAULT ''`.
`addColumns` adds it at start. The default leaves every existing item without a scope.

**New functions:**

- `Counters(job)` returns every counter row of the job, for the check request.
- `raiseCounters(tx, job, raises, limits)` runs in `commitGate` (`items.go:193`) in the same
  transaction that inserts a new source ID (`items.go:240-250`) or reopens one
  (`items.go:253-278`). Each raise adds 1. The `default` case of the switch
  (`items.go:279-285`, an item that deduplication ignores) raises nothing. An item that does
  not fit in the queue (`res.Deferred`, `items.go:232-235`) raises nothing.
- When a raise makes a value pass its limit, the item is written with status `stuck` and
  `error` "counter <name> for <scope> reached <limit>". The value still goes up, so the
  limit stays a backstop for a gate that forgets to check.

`GateItem` (`items.go:133`) gets `Scope string` and `Count []string`: the counter names. The
scope goes to `items.scope`.

**Prune.** `PruneEnded` (`items.go:718-731`) also deletes a counter row, in the same
transaction, when no item of its job has its scope. A counter lives as long as its items.
A time-based prune would lose the count of a PR that stays open for 30 days, and the next
check would start new paid runs. A reopen never resets a counter.

### Gate: `internal/gate`

- `Request` (`v2.go:61-88`) gets two check fields:
  - `Counters map[string]map[string]int` (`json:"counters"`): `{<scope>: {<name>: n}}`, every
    counter row of the job. Open items alone would not do: a second fix round starts on a new
    head after the first fix item is `done`, so the gate would read 0 every time.
  - `Limits map[string]int` (`json:"limits"`): `limit.counters` from the job file.
- The item type of the check reply gets `count: [{scope, name}]`. `CheckReply`
  (`v2.go:492-530`) checks it:
  - at most 4 entries;
  - all entries of one item have one scope;
  - `scope` matches `^[A-Za-z0-9._#:@-]{1,100}$`;
  - `name` matches `^[a-z][a-z0-9_]{0,31}$`;
  - a reply cannot lower or set a count.
- `internal/daemon/gate2.go:47` fills `Counters` and `Limits` when it builds the check
  request. A dry check sends them too, and stores nothing.

### Job file: `internal/job`, `schema/job.v1.json`

`Limit` (`job.go:175-190`) gets `Counters map[string]int` with `yaml:"counters"` and
`json:"counters,omitempty"`. The JSON schema (`schema/job.v1.json`, next to `max_queue`
at line 139) gets `limit.counters`: an object whose keys match the counter name pattern and
whose values are integers of at least 1. `Validate` (`job.go:448-461`) refuses a bad name or
a value below 1.

### Kit: `internal/gate/kit/gate.ts`

`KIT` is 9 on main (`gate.ts:17`). This slice makes it **10**. The kit gets:

- `c.counters.get(scope, name)`: the count, or 0.
- `c.limits`: the limits from the job file.
- `item({ ..., count: [{ scope, name }] })`.

A gate that was written for kit 9 sees no change.

### TUI and CLI: `internal/tui`, `internal/cli`

- The item detail shows the counters of the item's scope as `scope name n/limit`. It shows
  `n` alone when the job sets no limit.
- `cue show item:<id>` prints the same lines.

### `contrib/dev-cue`

**`build.gate.ts`.**

- A fix item carries `count: [{ scope: "<task>#<pr>", name: "fixes" }]`. A merge item
  (conflict resolution) carries the same scope with `name: "merges"`.
- The round of a fix is `c.counters.get(scope, "fixes") + 1`. This replaces the commit title
  filter at `build.gate.ts:288-289`. The round of a merge is
  `c.counters.get(scope, "merges") + 1`. This replaces `build.gate.ts:263-264`.
- The checks `round > MAX_MERGES` (`:265`) and `round <= MAX_FIXES` (`:290`) stay, and read
  the limit from `c.limits` with `MAX_FIXES` and `MAX_MERGES` as the fallback. The gate
  checks first, and the store limit is the backstop.
- The two commit reads (`:258-262` and `:281-282`) go, with the 100-commit guard.
  The conflict check no longer needs `GhCommit`. Remove the type if nothing else uses it.
- A new PR has a new scope and starts at 0, as the commit count does today.

**`build.yaml`** sets `limit.counters: {fixes: 3, merges: 3}`.

**Docs.** `docs/design.md` gets the counters (see below). `contrib/dev-cue/README.md` and
the header of `build.gate.ts` say where the rounds come from.

### `docs/design.md`

- The store section (`:1391-1403`): the `counters` table and `items.scope`.
- The check section: the `counters` and `limits` request fields, `count` in the reply, and
  the rule "a check reply raises a counter only when it inserts or reopens an item".
- The job file reference: `limit.counters`.
- The item transition table (`:141-153`) gets one row: "A raise passes a counter limit",
  before none, after `stuck`, with the counter reason.

### Upgrade

An existing store gets the table and the column at the next start. Open items finish as
before. A kit 9 gate gets the new request fields and ignores them.
After the upgrade, run `contrib/dev-cue/install.sh review build auto-merge`, as the README
says. A downgrade keeps working: an older binary ignores the table and the column.

**One-time effect on open PRs.** A PR that already has fix commits starts with the counter at
0. It can get up to the limit again. The release notes say so.

## Security

The change adds no access. Counters belong to the gate: only a check reply that `CheckReply`
validates can raise one. The guard allows every `cue report <verb>`
(`internal/guard/bash.go:49`). The CLI (`internal/cli/inrun.go:84`) and the journal reader
(`internal/daemon/runs.go:703`) check the verb. This slice adds no verb, so a run cannot
change a counter.

The guard, the policy, and the secrets do not change. Attack inputs for
`internal/guard/attacks_test.go`: `cue report counter item:i1 fixes 0`,
`cue report counter set`, and `cue report reset item:i1`. The test shows that the counters
do not change.

Other attack inputs:

- `internal/daemon` journal test: a forged entry with the verb `counter` changes nothing.
- `internal/gate`: a `count` with 5 entries, with two scopes, with a bad scope, with a bad
  name, or with a negative or non-integer value. Each is refused.

`scope` and `name` are checked against fixed patterns, so they carry no control characters.
The reason text goes through `store.Clean`.

## Tests

- `internal/store`:
  - a new item with `count` raises the counter by 1;
  - a repeated check (the item is ignored) raises nothing;
  - a reopen raises it again;
  - a deferred item (no room in the queue) raises nothing;
  - a raise past the limit makes the item `stuck`, with the counter reason;
  - the prune keeps a counter whose scope has an item, and deletes one without;
  - upgrade: open a store from before the change (`testdata`); the table and the column
    exist, and an open item finishes.
- `internal/gate`: `CheckReply` refuses each attack input above and accepts a good `count`.
  The check request has `counters` and `limits`. Kit 9 and kit 10 `--describe`.
- `internal/gate/kit`: `c.counters.get` and `c.limits`; `item({ count })` serializes.
- `internal/daemon`: a dry check sends `counters` and `limits`, and raises nothing; a check
  commit raises the counter once.
- `internal/job`: `limit.counters` loads, and the schema and `Validate` refuse a bad name or
  a value below 1.
- `internal/tui`: a view test for the counter lines. `internal/cli`: a test for
  `cue show item:<id>`.
- `internal/guard/attacks_test.go` and the journal test: the attack inputs above.
- `contrib/dev-cue/build.test.ts`: rounds come from `c.counters`; a squash leaves the round
  right; two fix rounds on different heads report round 1 and round 2; the round at the
  limit gives an ask item; the gate reads no commit list.

## Open questions

None. The engineering design settles the open questions of this slice:

- The limits live in the job file as `limit.counters`, so the store can enforce them.
- `c.dry` stays in the kit in this task.
