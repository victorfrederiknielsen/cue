# CUE-33 engineering design: item counters and steps without a run

## Summary

**Finding about the task:** "an item has named counters" does not fit the build gate. Each fix
round and each conflict round is a new item (`<task>:fix@<sha12>`, `contrib/dev-cue/build.gate.ts:284`;
`<task>:merge@<sha12>`, `:259`), so a counter on one item never passes 1. This design keys a
counter by a **scope** that the gate names, such as `CUE-33#212` (task and PR number).

1. A new store table, `counters`, holds named counts per job and scope. A check reply raises a
   counter through an item that it reports, in the transaction that creates the item. A
   repeated check and a dry check raise nothing.
2. An **action** is a new gate hook, `action`, next to `prepare`, `ended`, and `progress`. It is
   not a row in `runs`. cue runs it as the gate, with the gate's secrets and outside the guard,
   like every hook today. It adds no access.
3. An action item never gets a Claude Code run. A stored flag, `items.action`, keeps it so
   across `prepare`, retry, and reopen. It has one new open status, `acting`.
4. A paused or held job starts no action, as with `prepare`. This removes the reason that
   `auto-merge` and `build` write inside `check`.
5. After the migration, `check` in both gates only reads and lists, so a dry check needs no
   special flag.

## Design

### `internal/store`

**Counters.** A new table (see "Data and state") and two functions:

- `Counters(job)`: every counter row of the job, for the check request.
- `raiseCounters(tx, job, raises)`: called where the check commit inserts a new source ID or
  reopens one (the transaction of rule 5, `docs/design.md:172-175`). Each raise adds 1. An item
  that deduplication ignores (rule 4, `docs/design.md:167-171`) raises nothing.

**Actions.** `items.hook` (`internal/store/store.go:174`) gets a new value, `action`. An action
uses the hook columns that exist: `hook_seq` for the compare-and-swap (`store.go:176`, trigger
at `:207`), `hook_attempts`, `hook_next_at`, and `hook_error` (`:177-179`). New columns:

- `items.action`: 1 when the check reply marked the item `action: true`. `commitGate` sets it
  on insert and reopen. `items.hook` is not enough: `PrepareDone` clears it
  (`internal/store/hooks.go:56`), and one build job mixes run items and action items.
- `items.hook_started_at`: set in the write that claims the action. A reply, a failure, or a
  timeout clears it.
- `items.hook_cutoffs`: the count of cut-off tries in a row. A reply or a failure clears it.
- `items.result`: the one-line result of the last action, at most 300 bytes, cleaned with
  `store.Clean`.

**Eight places read `items.action`.** Today they choose a status from the gate bit
`HookPrepare` only. Each gets an `action` case and a test:

1. `commitGate`, new item and reopen (`internal/store/items.go:241-244`, `:263-266`): `acting`.
2. The queue count in `commitGate` (`items.go:210`): adds `acting`.
3. `PrepareDone` (`internal/store/hooks.go:56`), which always sets `ready` today: `acting`.
4. `EndedDone`, the next generation (`internal/store/hooks.go:148-151`): `acting`.
5. `retryHooked` (`items.go:766-768`, `:781-784`): `acting`.
6. `DismissItem` (`items.go:692`): accepts `acting`.
7. `CleanItem` (`internal/daemon/hooks.go:272`): refuses `hook = 'action'`, as for `prepare`.
8. `sweepItemFolders` (`internal/daemon/hooks.go:307`): dismisses an action item of a removed
   job, as for `prepare`. Without this, the item stays `acting` forever.

`ActionDone(id, gen, seq, status, result)` and `ActionFailed(id, gen, seq, msg, max)` follow
`PrepareDone` and `PrepareFailed` (`internal/daemon/hooks.go:181`, `:192`). Both commit only when
`hook_seq` and `gen` are unchanged, so a dismiss during an action wins.

`NextHook(job, prepare bool)` (`internal/store/hooks.go:18-29`) returns an action only when
`prepare` is true: the job has no pause and no hold. A new SQL clause skips an action whose key
has a running run in the same job. This is new code; `NextHook` has no key check today.

### `internal/gate`

- `gateHooks` (`internal/daemon/hooks.go:20-32`) gets the bit `store.HookAction`.
- `CheckReply` (`internal/gate/v2.go:483`) accepts two item fields. It refuses `action` when the
  gate does not list the hook:
  - `action: true`: the item is an action item.
  - `count: [{scope, name}]`: at most 4 entries, all with one scope, which cue stores in
    `items.scope`. `scope` matches `^[A-Za-z0-9._#:@-]{1,100}$`, `name` matches
    `^[a-z][a-z0-9_]{0,31}$`. A reply cannot lower or set a count.
- The check request gets `counters: {<scope>: {<name>: n}}` with **every** counter row of the
  job, and `limits` from the job file. The scopes of open items alone would not do: a second fix
  round starts on a new head after the first fix item is `done`, so the gate would read 0 every
  time.
- The action request is the `prepare` request (`item`, `dir`, `attempt`), plus `resumed: true`
  on every try after the first: after a failure, a timeout, or a cut-off.
- **An action reads the truth before it writes, on every try**, not only when `resumed` is
  set. A failed try can have written: an auto-merge action can merge and then throw while it
  posts its comment. A timeout kills only `node` (`internal/gate/v2.go:443-457`), so a `gh` or
  `git push` child can still finish.
- The action reply: `{status: "done" | "gone", result: "<one line>"}`. A thrown error is a
  failure. The reply goes through the secret refusal (`v2.go:467`).
- **Kit 9** (`internal/gate/kit`): `c.counters.get(scope, name)` and `c.limits` in `check`;
  `item({..., action: true, count: [...]})`; a hook `action(ctx)` with `ctx.resumed`. A kit 8
  gate sees none of this.

### `internal/daemon`

`runHook` (`internal/daemon/hooks.go:96-203`) gets a `case "action"`. It uses the same
`gate.Hook` call (`hooks.go:167`), `gateSecrets` (`hooks.go:106`), timeout (`gate.hook_timeout`,
default 10 minutes, `internal/job/job.go:323-324`), and gate log row (`logHook`,
`hooks.go:99-104`) with `hook = 'action'`. There is no second runner.

**A cut-off action.** Today a hook that a restart cuts off runs again, with no record
(`docs/design.md:692`). At start-up, before the first `runHooks` (`hooks.go:39`), cue finds the
action items with `hook_started_at` set. For each, one write raises `hook_cutoffs` and clears
`hook_started_at`:

- `hook_cutoffs` 1: the action runs again with `resumed: true`.
- `hook_cutoffs` 2: the item goes to `unsure`, reason "cut off during an action" (rule 3,
  `docs/design.md:164-166`). A daemon in a crash loop runs a merge action at most twice.

**A running action is not cancelled.** `runHook` uses `context.Background()` (`hooks.go:97`).
A pause, a hold, or a dismiss stops the next action. The running one ends within
`gate.hook_timeout`. After a dismiss, its result does not commit, but its GitHub write stays.

**Counter limits.** When a raise passes the job limit, cue creates the item as `stuck`, reason
"counter <name> for <scope> reached <limit>". The gate checks `c.counters` first, as
`build.gate.ts:282` checks `round > MAX_FIXES` today. The store limit is the backstop.

### `internal/tui` and the inbox

- The item list shows `acting` and the attempt count.
- The item detail shows `result`, `hook_error`, attempts against `max_attempts`, the cut-off
  count, `next_at`, and the counters (`scope name n/limit`).
- An action item that is `stuck` or `unsure` is an inbox row with the last stderr line, as for
  `prepare` (`docs/design.md:669-673`). `R` retries, `d` dismisses.
- `cue logs item:<id>` shows each `action` row. `cue show item:<id>` prints the counters and the
  last result.
- The label is "action (gate, not sandboxed)", so nobody takes it for a guarded run.

### `contrib/dev-cue`

**`build.gate.ts`, slice 1.** `check` reads `c.counters.get(\`${task}#${pr}\`, "fixes")` in place
of the commit titles (`build.gate.ts:273-281`), and `"merges"` in place of `:250-256`. Each fix
item carries `count: [{scope: \`${task}#${pr}\`, name: "fixes"}]`; each merge item the same with
`"merges"`. `build.yaml` sets `limit.counters: {fixes: 3, merges: 3}`. A new PR has a new scope
and starts at 0, as the commit count does today.

**`build.gate.ts`, slice 2.** The clean merge of main (`build.gate.ts:293-315`) moves into an
action item, `<task>:mainmerge@<sha12>`. The action calls `mergeMain` with the lease at the
item's head. When the head moved, it replies `gone`. The `dry` branch at `:300-304` goes.

**`auto-merge.gate.ts`, slice 2.** `check` applies the cheap rules (1 to 5 and 7: base, draft,
fork, writer, `cue-stop`, approval, CI). It reports one action item, `pr#<n>@<sha12>`, per PR
that passes, and writes nothing. The action re-reads the PR at the pinned head, applies every
rule again (with the deny list, 6b, 6c, and Jev), posts the decision comment, and merges with the
expected SHA. A rule that now fails replies `done` with "held: <rule>". `limit.max_items: 1`
keeps one merge at a time. The `c.dry` branches at `auto-merge.gate.ts:455-459` go. The job
keeps `harness: exec` and `command: ["true"]` (`auto-merge.yaml:19-20`) because `LoadFile`
needs a harness.

## Data and state

**New table**, with `CREATE TABLE IF NOT EXISTS` in `schema` (`store.go:20-138`):

```sql
CREATE TABLE IF NOT EXISTS counters (
  job TEXT NOT NULL, scope TEXT NOT NULL, name TEXT NOT NULL,
  value INTEGER NOT NULL DEFAULT 0, updated INTEGER NOT NULL,
  PRIMARY KEY (job, scope, name)
);
```

**The counter prune.** cue deletes a counter row only when no item of its job has its scope, in
the transaction of `PruneEnded` (`internal/store/items.go:718-731`). A counter lives as long as
its items. A time-based prune would be a runaway: a PR open for 30 days, with its last fix item
`stuck` at the limit, would lose its count, and the next check would start three paid runs. A
counter never resets on a reopen.

**New columns**, in `columns` (`store.go:168-201`), added by `addColumns` at start:
`items.action INTEGER NOT NULL DEFAULT 0`, `items.scope TEXT NOT NULL DEFAULT ''`,
`items.hook_started_at INTEGER NOT NULL DEFAULT 0`, `items.hook_cutoffs INTEGER NOT NULL DEFAULT 0`,
`items.result TEXT NOT NULL DEFAULT ''`. The defaults make every existing item a run item.

**New status** `acting`: open, not dispatched, takes room in `max_queue`, like `preparing`
(`docs/design.md:98`). The `items_ended` trigger (`store.go:213-218`) needs no change.

**Job file:** `limit.counters: {<name>: <n>}`, optional. The JSON Schema (`schema/`) gets it.

**Transition table.** These rows join the table of items of a gate with hooks
(`docs/design.md:141-153`):

| Event | Before | After |
|---|---|---|
| The gate reports a new source ID with `action` | — | `preparing` (gate with `prepare`) or `acting`, generation 1 |
| `prepare` succeeds for an action item | `preparing` | `acting`, attempts reset |
| The action replies `done` | `acting` | `done`; `ended` runs |
| The action replies `gone` | `acting` | `gone`; `ended` runs |
| The action fails or times out, attempts left | `acting` | `acting`, attempt + 1, backoff |
| The action fails or times out, no attempts left | `acting` | `stuck`; `ended` runs (reason `stuck`) |
| A restart cuts off the action, `hook_cutoffs` becomes 1 | `acting` | `acting`; the action runs again with `resumed` |
| A restart cuts off the action, `hook_cutoffs` becomes 2 | `acting` | `unsure` |
| A raise passes a counter limit | — | `stuck`, counter reason |
| The job is paused or held | `acting` | the status stays; no new action starts |
| The gate reports it gone, or you dismiss it | `acting` | `gone` or `dismissed`; `ended` runs; a running action's result does not commit |
| The job file is removed | `acting` | `dismissed` by `sweepItemFolders` |
| `cue item clean` | `acting` | refused: "dismiss it first" |
| You retry, `ended` has not run | `unsure` action item | `acting`, same generation, attempts reset (`items.go:766`) |
| You retry, `ended` has run | `stuck` or `unsure` action item | next generation as `preparing` or `acting` (`items.go:781-784`) |
| The gate reopens it | `unsure`, `stuck`, terminal | the reopen rule that exists, then `preparing` or `acting` |

Every `acting` row ends in `done`, `gone`, `dismissed`, `stuck`, or `unsure`, which have exits
today. `acting` is reachable from a new source ID, `prepare`, a retry, and a reopen. Each reads
`items.action`, so an action item never becomes `ready`.

**Upgrade.** An existing store gets the table and columns at the next start, with no step for
you. Open items finish as before. A kit 8 gate gets no counters and sends no `action`.
**Downgrade** is not supported: an older binary does not know `acting`. The release notes say
so.

## Security

An action runs as the gate: `node .cue/run.ts`, outside the sandbox and the guard, with the
`gate.env` secrets, the stderr redaction (`v2.go:588`), and the reply refusal (`v2.go:467`). It
can do what `check`, `prepare`, and `ended` can do today, and no more. `gate.hosts` stays
declared, not enforced (`docs/design.md:741-747`).

The design narrows two things:

- **Pause holds.** An action never starts on a paused or held job. Today a merge in `check`
  stops on pause only because a paused job runs no check.
- **One action at a time per job** (the hook slot, `hooks.go:61`), and none while a run of the
  same job holds the key.

The design does not narrow three things:

- **A running action finishes** after a pause, a hold, or a dismiss, within `gate.hook_timeout`.
- **Across jobs, only the SHA pin guards.** `runs_one_per_key` covers `(job, key)`
  (`store.go:86`), so an `auto-merge` action and a `build` run on one PR can overlap, as today.
  The expected SHA and the lease refuse a write on a moved head.
- **A timeout can leave a child running** (`v2.go:443-457`). Read-before-write on every try
  stops a repeat.

**Counters belong to the gate.** The guard allows every `cue report <verb>`
(`internal/guard/bash.go:49`); the CLI (`internal/cli/inrun.go:84`) and the journal reader
(`internal/daemon/runs.go:703`) check the verb. The design adds no verb, so a run cannot change
a counter. Only a check reply that `CheckReply` validates can.

**The `out/` folder is hostile input.** An action item of these gates has no run, so `out/` is
empty. A gate with `prepare` and an action reads `out/` with the rules of `ended`
(`docs/design.md:675-681`).

**Text.** `result` and `hook_error` are cleaned of control characters and cut to 300 bytes.
No model reads them.

**Attack inputs.**

- `internal/guard/attacks_test.go`: `cue report counter item:i1 fixes 0`, `cue report counter
  set`, `cue report reset item:i1`. The test proves that the counters do not change.
- `internal/daemon` journal test: a forged entry with the verb `counter` changes nothing.
- `internal/gate`: an action reply with a `gate.env` value; a `count` with 5 entries, two
  scopes, a bad scope, or a negative value; `action: true` from a gate without the hook. Each is
  refused.

## Tests

- `internal/store`: one test per new transition row; a dismiss during an action wins; a
  repeated check raises a counter once; a dry check raises nothing; a raise past the limit makes
  the item `stuck`; a counter whose scope has an item survives the prune, one without is
  deleted; for each of the eight places, an action item becomes `acting`, never `ready`.
- `internal/store`, upgrade: open a store from before the change (`testdata`); the table and
  columns exist and an open item finishes.
- `internal/daemon/hooks_test.go`: a paused or held job starts no action; an action waits while
  a run of its job holds its key; cut off once runs with `resumed`; cut off twice is `unsure`;
  the start-up scan runs before `runHooks`; a failure writes a gate log row and counts an
  attempt; `sweepItemFolders` dismisses an `acting` item; `CleanItem` refuses one.
- `internal/gate`: `CheckReply` and the action reply, with the refusals above; kit 8 and kit 9
  `--describe`.
- `internal/tui`: view tests for `acting`, the result, and the counters.
- `contrib/dev-cue/build.test.ts`: rounds come from `c.counters`; a squash leaves the count
  right; two fix rounds on different heads report rounds 1 and 2. `auto-merge.test.ts`: `check`
  makes no GitHub write (the fake records every call); the action merges at the pinned SHA; a
  moved head replies `gone`; an action that merged and then threw does not merge again; a head
  that moves between `check` and the action gives `gone` and no merge.

## Rollout

- CI: the existing Go and Node jobs. No new dependency.
- Release: kit 8 becomes kit 9 (`internal/gate/kit/gate.ts:16`). Run
  `contrib/dev-cue/install.sh review build auto-merge` after the upgrade, as the README says.
- Docs: `docs/design.md` (status table `:96-107`, transition table `:141-153`, hooks table
  `:645-650`, `dry` text `:611-616`, "A gate that writes to the repository" `:724-740`, store
  `:1391-1403`); `contrib/dev-cue/README.md`; the headers of both gates.
- An existing user: nothing breaks. `c.dry` stays in the kit for gates that write in `check`.

## Alternatives

- **An action as a run of kind `gate`** (maintainer). Rejected: `runs` readers assume a shim.
  The shim-lost path (`internal/daemon/runs.go:769-798`) would make every action `unsure` after
  a reboot. `RunningCount` (`internal/store/runs.go:229-237`) has no kind filter, so an action
  would take a model slot. Usage (`internal/daemon/usage.go:17`) would need a filter. The hook
  route has its own cost: the eight places above.
- **Counters in the gate's cursor** (maintainer). Rejected: the TUI cannot show the cursor, and
  the store cannot enforce a limit in it.
- **Counters on the item.** Rejected: each round is a new item, so the count resets.
- **Cancel a running action on pause or dismiss** (security). Rejected: a cancel in the middle
  of a merge makes a cut-off on purpose. See Open question 4.
- **An action reply `run`**, which hands the item to Claude Code. Not needed: the build gate
  reports a conflict as its own `merge` item.
- **A separate `gate.action_timeout`** (operator). Not needed: `gate.hook_timeout` bounds every
  hook, and a job can set it lower.

## Slices

1. **Counters.** The table, `items.scope`, the prune rule, `CheckReply` `count`, `counters` and
   `limits` in the check request, `limit.counters`, kit 9 `c.counters`, the TUI counters, and
   `build.gate.ts` on counters. No dependency on slice 2.
2. **Actions.** The `action` hook, `acting`, the columns `action`, `hook_started_at`,
   `hook_cutoffs`, and `result`, the eight places, the start-up scan, the transition rows, the
   TUI and inbox, and the move of `auto-merge.gate.ts` and the clean merge of `build.gate.ts`.

## Open questions

1. **Limits in the job file or the gate?** The task says "a job sets their limits". The
   maintainer wants constants in the gate. Suggestion: `limit.counters` in the job file, because
   only then can the store enforce the limit.
2. **Waiting PRs in auto-merge.** A PR that waits for approval or CI gets no item, so only the
   check summary answers "why isn't auto-merge merging". Suggestion: keep it so in this task; a
   waiting PR as an item would fill the queue.
3. **Can `c.dry` leave the kit?** Suggestion: not in this task. Other gates may still write in
   `check`. cue cannot stop that; "check only lists" is a rule that code review checks.
4. **Does a pause or a dismiss cancel a running action?** Security wants a cancel, then the
   cut-off path. Suggestion: no cancel. The action ends within `gate.hook_timeout`, which a job
   that merges can set lower. A person who pauses expects no new merge, and the design gives
   that.
