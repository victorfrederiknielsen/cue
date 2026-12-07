# CUE-33.2: Actions: steps without a run

## Decision page

This is slice 2 of CUE-33. Slice 1 (counters) is on main. This slice adds the **action** hook. An
action is a gate hook next to `prepare`, `ended`, and `progress`. cue runs it as the gate, with the
gate's secrets and outside the guard, as it runs every hook. An action item has no Claude Code run
and no row in `runs`. A paused or held job starts no action. Then `auto-merge` and the clean merge
of main in `build` move out of `check` into actions, so `check` only reads and lists. You see a new
status, `acting`, with its result, tries, and cut-off count in the TUI, `cue show`, and `cue logs`.
The design is approved (`docs/specs/cue-33/engineering.md`). This spec follows it.

Decisions, each with my suggestion. Merging the PR accepts them.

1. **Kit number.** The task says "raise the kit to 11". Main is at kit 11 already
   (`internal/gate/kit/gate.ts:17`, `kit.go:13`). Decision (orchestrator, 2026-11-11): kit **12**,
   shared with CUE-28.3, which also takes 12. The kit changes that merge before the next install
   share one number. If main is already at 12 when the build starts, keep 12 and do not raise it.
2. **A held PR is final for its head.** The `auto-merge` action replies `done` with "held: <rule>".
   cue does not report the same head again. Suggestion: accept. A person lifts a hold with a new
   commit, or with `cue retry --force item:<id>`.
3. **A failed clean merge of main.** Today `build` makes a `conflict@` ask item with the reason
   "the merge failed". Suggestion: the action throws instead. It retries with backoff, then the
   item is `stuck` and shows in the inbox. The `conflict@` ask stays for a real conflict.
4. **One PR for this slice.** The change is large: Go core, kit, TUI, two gates. Suggestion: keep one
   spec. The two gates are the proof that the hook works. A reviewer can ask for a split.
5. **`hook_timeout: 5m` in `auto-merge.yaml`.** A running action is not cancelled, so a short timeout
   bounds it (open question 4 of the design). Suggestion: set 5 minutes.
6. **The CI rerun stays in `build` `check`.** `ciLog(..., { rerun: true, dry })` writes to GitHub, so
   the `dry` guard stays there. Only the merge of main moves. Suggestion: leave the rerun for later.

Not in scope:

- A cancel of a running action on pause or dismiss. The design settles this: no cancel.
- A new `cue report` verb, a new job-file field, or a new gate secret.
- A change to the counters of slice 1, or the removal of `c.dry` from the kit.
- Waiting PRs as items in `auto-merge` (design open question 2).
- A gate sandbox. `gate.hosts` stays declared, not enforced.

What the guard still refuses: No change. The guard, the policy, and the secrets do not change. A run
still cannot set `items.action`, `items.result`, or any counter. `cue report` gets no new verb.

## Build appendix

### Problem

A gate item cannot reach `done` without a run. `auto-merge` (CUE-14) and `build` (CUE-18) need steps
that write to GitHub and need no model. They do them inside `check`
(`contrib/dev-cue/auto-merge.gate.ts:455-462`, `build.gate.ts:336-358`). Two things follow.

- A job that is paused still runs no check, so pause works by accident. A webhook, an interval, or
  `cue check` can all start a check. The `c.dry` flag is the only guard against a write in a dry
  check, and each gate must remember it (`auto-merge.gate.ts:455`, `:459`; `build.gate.ts:343`).
- A merge that fails leaves no item, no retry count, and no inbox row. cue cannot show "why did my PR
  not merge".

The design (`docs/specs/cue-33/engineering.md`) gives a gate a hook for such a step. A hook has a
retry count, backoff, a log row, and an item to show.

### Goal

- A gate lists the hook `action`. A check reply marks an item `action: true`. The item goes to the new
  status `acting`, never to `ready`, and no run takes it.
- cue calls the `action` hook for an `acting` item, one hook at a time for each job. It never starts an
  action on a paused or held job, or while a run of the same job holds the item's key.
- The action replies `done` or `gone` with a one-line result. A thrown error, a timeout, or a bad
  reply is a failure: backoff, then `stuck` after `limit.max_attempts`.
- A restart that cuts off an action runs it again once, with `resumed: true`. A second cut-off makes
  the item `unsure`.
- The TUI, `cue show`, `cue logs`, the inbox, and `cue why` show the status, result, error, tries,
  cut-offs, and next try. The label is "action (gate, not sandboxed)".
- `auto-merge.gate.ts` and the clean merge of main in `build.gate.ts` use actions. Their `check` writes
  nothing. A merge that a dry check would have made is only listed.
- An existing store and existing gates work with no step for the user. A kit 8 to 11 gate sends no
  `action`.

### Design

Slice 1 is on main. Main differs from the design text in three ways. The kit is 11. The counter
code uses `GateItem.Count` (`internal/store/items.go:160`), `CommitOptions` (`:247`), and
`raiseCounters` (`:861`). `HookProgress` is 4 (`items.go:266`), so the new bit is 8.

#### Store: `internal/store`

**Status and bit.** Add `Acting = "acting"` next to `Preparing` (`items.go:12-25`). Add
`HookAction = 8` to the hook bits (`items.go:263-267`). `Terminal` does not change.

**Columns.** Add four to `columns` (`store.go:179-216`). `addColumns` adds them at start. The defaults
make every existing item a run item.

| Column | Type | Meaning |
|---|---|---|
| `items.action` | `INTEGER NOT NULL DEFAULT 0` | 1 when the check reply marked the item `action: true` |
| `items.hook_started_at` | `INTEGER NOT NULL DEFAULT 0` | set in the write that claims the action; a reply, failure, or timeout clears it |
| `items.hook_cutoffs` | `INTEGER NOT NULL DEFAULT 0` | cut-off tries in a row; a reply or a failure clears it |
| `items.result` | `TEXT NOT NULL DEFAULT ''` | the one-line result of the last action, at most 300 bytes, cleaned with `store.Clean` |

`items.hook` is not enough. `PrepareDone` clears it (`internal/store/hooks.go:56`), and one `build`
job mixes run items and action items. `Item` gets `Action bool`, `HookStartedAt`, `HookCutoffs`, and
`Result`. Add the four columns to `itemCols` and `scanItem` (`items.go:120-138`). The trigger
`items_hook_seq` (`store.go:221`) watches `status`, `hook`, `hook_reason`, and the pending reopen. It
does not watch `hook_started_at`, so the claim does not change `hook_seq`.

**One helper picks the start state.** Add `startState(hooks int, action bool) (status, hook string)`:

- the gate has `prepare`: `preparing`, `prepare`;
- else the item is an action item: `acting`, `action`;
- else `ready`, `` (empty).

Every place below calls it, so no place forgets the action case.

**GateItem.** Add `Action bool` with `json:"action,omitempty"` to `GateItem` (`items.go:160`).
`CommitGateQueue` clears it, as it clears `Count` (`items.go:238-243`): a protocol 1 gate has no
actions.

**Places that read `items.action`.** Today each one picks a status from the gate bit `HookPrepare`
only. Each gets an action case and a test. The first eight are in the design. The last four are
places that main has and the design did not name.

1. `commitGate`, a new item and an immediate reopen (`items.go:321-326`, `:353-358`): use
   `startState`, and write `action`. A counter-limit raise still wins and gives `stuck`. A reopen
   that waits for `ended` (`items.go:341-352`) keeps the stored `action` value. A gate ID does not
   change its kind.
2. The queue count in `commitGate` (`items.go:291`): `status IN (ready, preparing, acting)`.
3. `PrepareDone` (`internal/store/hooks.go:50`): for an action item, set `acting` and `hook='action'`,
   and reset `hook_attempts`. Today it always sets `ready` and clears the hook.
4. `EndedDone`, the next generation (`hooks.go:148-155`): use `startState`.
5. `retryHooked` (`items.go:912-943`): `acting` runs now (`hook_next_at=0`, `hook_error=''`), as
   `preparing` does. The same-generation retry of a `stuck` or `unsure` item (`:920`) and the final
   next generation (`:935-941`) use `startState`. An action item never becomes `ready`. A retry of an
   action item clears `hook_attempts` and `hook_cutoffs`.
6. `DismissItem` (`items.go:785-798`): accept `acting`.
7. `CleanItem` (`internal/daemon/hooks.go:264`): refuse `hook == "action"` with "item <id> is acting;
   dismiss it first", as for `prepare`.
8. `sweepItemFolders` (`hooks.go:287`): dismiss an item whose hook is `action` when its job file is
   gone, as for `prepare` (`:307`). Without this the item stays `acting` forever.
9. `markGone` (`items.go:428-445`): `acting` becomes `gone` at once, as `ready`, `waiting`, and
   `preparing` do (`:439`). Without this, a gone report on an `acting` item only sets `gone=1`, and
   nothing ever ends the item.
10. `StuckForTypes` (`hooks.go:94`): match `hook IN ('prepare','action')`. An action item whose data
    does not fit the gate's new types is `stuck`, as a preparing item is.
11. `RemoveJob` (`internal/daemon/actions.go:395`): add `store.Acting` to the statuses that it
    dismisses.
12. `MarkUnprepared` and `SetItemHooks` (`hooks.go:175-190`) need no change. `SetItemHooks` writes the
    new `hooks` value, which includes `HookAction`.

**Functions.**

- `StartAction(id, gen, seq) (bool, error)`: `UPDATE ... SET hook_started_at=now WHERE id=? AND gen=?
  AND hook_seq=? AND hook='action'`. It reports whether it claimed the item.
- `ActionDone(id, gen, seq, status, result) (bool, error)`: `status` is `done` or `gone`. It commits only
  when `gen` and `hook_seq` are unchanged, so a dismiss during an action wins (the rule of
  `PrepareDone`, `hooks.go:48`). It sets the status, `ended`, `result`, and clears `hook_started_at`,
  `hook_cutoffs`, and `hook_attempts`. The trigger `items_ended` (`store.go:228`) queues `ended`.
- `ActionFailed(id, gen, seq, msg, max) (stuck bool, err error)`: follows `PrepareFailed` (`hooks.go:67`).
  It counts the try in `hook_attempts`. With tries left it stores `hook_error` and sets `hook_next_at =
  now + Backoff(n)`. At `max` it sets `stuck` with the error, `hook='ended'`, `hook_reason='stuck'`, and
  clears the action columns. Both functions clear `hook_started_at` and `hook_cutoffs` on a commit.
- `ClearActionStart(id, startedAt)`: clears `hook_started_at` when it still holds `startedAt`. The daemon
  calls it when `ActionDone` or `ActionFailed` lost the compare, so a dismissed item keeps no start mark.
- `CutOffActions() ([]Item, error)`: the items with `hook='action'` and `hook_started_at > 0`.
- `ActionCutOff(id)`: one write. `hook_cutoffs` goes from 0 to 1 and `hook_started_at` clears: the action
  runs again. At 1 it goes to 2: the item is `unsure` with `error` "cut off during an action",
  `hook=''`, and the action columns clear. `unsure` is open, so it has no `ended` hook (rule 3,
  `docs/design.md:164`).

**`NextHook`** (`hooks.go:18`). It returns an action only when `prepare` is true: the job has no pause
and no hold. The `!prepare` clause already limits a paused job to `hook='ended'` (`:24-26`). Keep it,
and add a test. Add one clause, which is new code:

```sql
AND NOT (hook='action' AND EXISTS (SELECT 1 FROM runs r WHERE r.job=items.job AND r.key=items.key AND r.status=?))
```

An action waits while a run of the same job and key is `running`. `NextHook` has no key check today.
The ended-hook clauses (`:20-22`) stay as they are.

#### Gate protocol: `internal/gate`

- Add `"action"` to `hooksReady` and `knownHooks` (`v2.go:390-393`).
- `Request` (`v2.go:65`) gets `Resumed bool` with `json:"resumed,omitempty"`. The action request is the
  `prepare` request: `item`, `dir`, `attempt`, plus `max_attempts`, plus `resumed: true` on every try
  after the first. The daemon sets it when `hook_attempts > 0 || hook_cutoffs > 0`: after a failure, a
  timeout, or a cut-off.
- `Reply` (`v2.go:161`) gets `Status string` with `json:"status"` and `Result string` with
  `json:"result"`.
- `CheckReply` (`v2.go:573`) refuses `action: true` when `!t.Has("action")`, with "check: items[i].action:
  this gate has no action hook". `action` may go with `count`.
- New `CheckActionReply(r *Reply)`, like `CheckProgressReply` (`v2.go:622`). It refuses a reply that has
  `items`, `gone`, `cursor`, `prepared`, or `link`. It refuses a `status` that is not `done` or `gone`.
  It cuts `result` to 300 bytes on a rune boundary and cleans it with `store.Clean`. `gate.Hook` already
  refuses a reply that holds a `gate.env` value (`v2.go:557`) and redacts the stderr tail.
- `internal/gate/fields.go:36`: the text "Each item's dir is its folder" applies to a gate with
  `action` too.
- An action reads the truth before it writes, on every try, not only when `resumed` is set. A failed try
  can have written, and a timeout kills only `node` (`v2.go:546`, `cmd.WaitDelay`). A `gh` or `git
  push` child can still finish.

#### Kit: `internal/gate/kit`

Main is at kit 11. This slice makes it **12** (or keeps 12, if CUE-28.3 put main at 12 first). Change `KIT` (`gate.ts:17`), the header of `gate.ts` and
`github.ts`, `Version` (`kit.go:13`), and the constants in `kit_test.go:45`, `testdata/jev.test.ts:36`.
Update `docs/design.md` where it names the current kit (`:420`, `:456`). The kit gets:

- `HOOKS` (`gate.ts:475`) adds `"action"`. The unknown-hook message names it (`:498`).
- `Status` (`:173`) adds `"acting"`.
- `NewItem` (`:193`) gets `action?: boolean`. `check` writes `action: true` into the reply item. A gate
  without an `action` hook that sets it gets `check: items[i].action: this gate has no action hook`.
- A hook `action?: (ctx: ActionCtx) => Promise<ActionOut> | ActionOut`, in `Hooks` (`:256`) and the job
  form (`:328`). `ActionCtx` is the `prepare` context plus `resumed: boolean` and `max_attempts`.
  `ActionOut` is `{ status: "done" | "gone"; result?: string }`. The `run()` overloads (`:494`) and the
  `describe()` hook list (`:296`) include it.
- A kit 8 to 11 gate sees none of this.

#### Daemon: `internal/daemon`

- `gateHooks` (`hooks.go:20`) sets `store.HookAction` when `t.Has("action")`.
- `runHook` (`hooks.go:96`) gets `case "action"`. It uses the same `gate.Hook` call (`:167`),
  `gateSecrets` (`:106`), timeout `gate.hook_timeout` (default 10 minutes), and gate log row (`logHook`)
  with `hook = 'action'`. There is no second runner. The case does these steps:
  1. If `!t.Has("action")`, call `ActionFailed` with `max` 1: the item is `stuck` with "the gate has no
     action hook". If `it.Types != t.Hash`, call `StuckForTypes`, as for `prepare` (`:135`).
  2. `MkdirAll` for `out` in the item folder, as `prepare` does (`:140`).
  3. Set `req.Attempt`, `req.MaxAttempts`, `req.Resumed`.
  4. `StartAction`. When it returns false, the item moved on: return.
  5. Call the hook. On an error or a bad reply, call `ActionFailed` and notify when the item is `stuck`
     (as `:183`). On a good reply, call `ActionDone`. When either lost the compare, call
     `ClearActionStart`.
  6. `logHook("acted", result, ...)` or `logHook("failed", ...)`.
- `runHooks` (`hooks.go:39`) does not change: it already runs one hook at a time for each job
  (`d.hooking`, `:61`) and passes `prepare` false for a paused or held job (`:59`).
- **A cut-off action.** Today a hook that a restart cuts off runs again with no record
  (`docs/design.md:834`). Add `recoverActions()` and call it in `Run` after `d.recover()`
  (`daemon.go:180`), before the first tick calls `runHooks` (`:220`). For each item of `CutOffActions`
  it calls `ActionCutOff`: the first cut-off runs the action again with `resumed: true`, and the second
  makes the item `unsure`. A daemon in a crash loop runs a merge action at most twice.
- **A running action is not cancelled.** `runHook` uses `context.Background()` (`:97`). A pause, a hold,
  or a dismiss stops the next action. The running one ends within `gate.hook_timeout`. After a dismiss,
  its result does not commit, but its GitHub write stays.
- `internal/daemon/why.go:286` (rule 11): an `acting` item has the cause `moving` and the text "the
  gate runs its action for the item", with the tries as evidence.

#### TUI, CLI, inbox

- `internal/tui/view.go`: `acting` gets a glyph (`:1325`), a place in `itemRank` (`:1278`, after
  `preparing`), a legend entry (`:2064`), and `statusWord`. The keys for `acting` are `R retry`,
  `d dismiss` (`:380`). The detail line (`:625`) shows `hook_error`, "try n of max", and the next try.
  The item detail (near `:605`, where slice 1 shows the counters) shows `result`, `hook_error`, tries
  against `max_attempts`, the cut-off count, `next_at`, and the label "action (gate, not sandboxed)".
  The gate log table (`:1177`) accepts the hook name `action`.
- An action item that is `stuck` or `unsure` is an inbox row with the last stderr line, as for `prepare`
  (`docs/design.md:669-673`). `hook_error` already holds that line. `R` retries and `d` dismisses.
- `cue show item:<id>` (`internal/cli/cli.go:737`) prints the same fields. `cue logs item:<id>` shows
  each `action` row of the gate log.
- The control API item JSON gets `action`, `result`, and `hook_cutoffs`.

#### Gates: `contrib/dev-cue`

**`auto-merge.gate.ts`.**

- The data type gets `head: t.string()`: the 40-character head SHA, next to `number`. The gate has no
  open items today, so no item is stale.
- Move the body of `handle` (`:365-465`) into `evaluate(c, ctx, pr, stage)`.
  - **Stage `check`.** It applies rules 1 to 5 and rule 7: base and draft, fork, cue branch or writer,
    `cue-stop`, approval, and CI. It skips 6, 6b, 6c, the marker replay, Jev, and the merge. A PR that
    passes is a candidate. A PR that waits for approval or CI, or is held, gets no item and a log line,
    as today.
  - `check` reports one item for each candidate: `id: pr#<n>@<sha12>`, `title` "PR #<n> <title>",
    `data: { number, head }`, `action: true`, in order of PR number. It writes nothing. `gone` is the
    open items that it did not report, so a closed PR or a red head ends its item. The `c.dry` branches
    (`:455`, `:459`, `:476`) go.
  - **Stage `action`.** `action(ctx)` calls `GET /pulls/<n>`. When the PR is closed or its head is not
    `data.head`, it replies `gone` with "the head moved" or "the PR is closed". Otherwise it applies every
    rule again at the pinned head, in the order of today's file (1 to 5, 6, 6b, 6c, 7), then the marker
    replay (`newestMarker`), Jev, the decision comment, and `mergePr` with the expected SHA.
  - **Replies.** A merge replies `done` "merged". A rule that now fails, a `hold` or `refused` marker, a
    Jev score at or above `MAX_RISK`, or a PR that waits again replies `done` with "held: <rule>". The
    result text is fixed text, never PR text. A GitHub read that fails, a budget that is used up
    (`MERGE_CALLS`), or a Jev failure throws, so the item retries with backoff.
  - The comment still comes before the merge, so a crash between them repairs on the next try (the
    marker replay).
- `auto-merge.yaml`: add `gate.hook_timeout: 5m`. Keep `max_items: 1` (it is there already), `harness:
  exec`, and `command: ["true"]`. One action at a time for each job gives one merge at a time.
- Update the header of the gate: the merge no longer happens in `check`. The merge order and the
  "at most one merge in each check" text change to "one action at a time".

**`build.gate.ts`.**

- New data kind `mainmerge` in the union (`:125`): `task`, `title`, `path`, `number`, `head`, `branch`
  (the PR's branch, matched by `BRANCH_RE`), and `main` (the commit of main that `check` read).
- `check` (`:296-299`, `:336-358`): for a verdict `merge`, report `<task>:mainmerge@<sha12>` with
  `action: true`, in order of PR number, in place of the loop that calls `mergeMain`. The `dry` branch
  (`:343-347`), the `MERGE_TRIES` loop, and the constant (`:76`) go. The summary counts "N to merge
  main". The `builds` sum (`:403`) subtracts that count. `ciLog(..., { rerun: true, dry })` (`:316`)
  keeps its `dry`. The `askMerge(..., "the merge failed")` call (`:356`) goes (decision 3).
- `action(ctx)`: for `kind === "mainmerge"`, call `mergeMain` (`lib.ts:1291`) with `branch`, `head`,
  `main`, and `taskPath` from the item. It pushes with a lease at `head` (`pushLease`, `lib.ts:1580`).
  `moved` replies `gone` ("the branch moved"). `pushed` and `done-before` reply `done` ("merged <main
  sha12> into #<n>"). Any other kind throws.
- `prepare` (`:418`) returns `{}` for `mainmerge`, as for `ask`. `ended` (`:538`) returns at once for
  `mainmerge`.
- The card (`:167-176`) gets the kind `mainmerge`, matching `^${TASK_ID}:mainmerge@[0-9a-f]{12}$`.
- The key of every item is the task (`:203`). A `mainmerge` action waits while a run of the same task
  runs. The reverse is not true: a run can start while the action pushes. The lease at `head` and the
  `ended` hook of the run, which pushes with a lease (`endMerge`), refuse a write on a moved head.

#### `docs/design.md`

- Status table (`:96-107`): the row `acting`: "The gate's `action` hook has not finished. Not
  dispatched. Not terminal."
- Transition table (`:141-154`): the rows below.
- The `check` request text (`:750-759`): `dry` is for gates that write in `check`. Say that `auto-merge`
  and `build` no longer do. Add `resumed` to the hook request text.
- Hooks table (`:785-792`): the `action` row. When: "an item with `action: true` is `acting` and the job
  has no pause and no hold". Result: `status` and `result`. On failure: "backoff; after `max_attempts` the
  item is `stuck` and `ended` runs; a restart that cuts it off runs it once more with `resumed`, then
  `unsure`".
- Life cycle (`:825-835`): `acting` is open, takes room in `max_queue`, and is not dispatched. Replace
  "A hook that a restart cuts off runs again" with the cut-off rule for an action. A running action is
  not cancelled.
- "A gate that writes to the repository" (`:866-881`): both gates write in actions. `check` only reads.
- "Why an item does not move" (`:1545`): rule 11 covers `acting`.
- The store section (`:1650-1703`): the four columns.

**Transition rows** (join the table at `:141-154`):

| Event | Before | After |
|---|---|---|
| The gate reports a new source ID with `action` | — | `preparing` (gate with `prepare`) or `acting`, generation 1 |
| `prepare` succeeds for an action item | `preparing` | `acting`, tries reset |
| The action replies `done` | `acting` | `done`; `ended` runs |
| The action replies `gone` | `acting` | `gone`; `ended` runs |
| The action fails or times out, tries left | `acting` | `acting`, try + 1, backoff |
| The action fails or times out, no tries left | `acting` | `stuck`; `ended` runs (reason `stuck`) |
| A restart cuts off the action; `hook_cutoffs` becomes 1 | `acting` | `acting`; runs again with `resumed` |
| A restart cuts off the action; `hook_cutoffs` becomes 2 | `acting` | `unsure` |
| The job is paused or held | `acting` | the status stays; no new action starts |
| The gate reports it gone, or you dismiss it | `acting` | `gone` or `dismissed`; `ended` runs; a running action's result does not commit |
| The job file is removed | `acting` | `dismissed` by `sweepItemFolders` |
| `cue item clean` | `acting` | refused: "dismiss it first" |
| You retry; `ended` has not run | `unsure` action item | `acting`, same generation, tries reset |
| You retry; `ended` has run | `stuck` or `unsure` action item | next generation as `preparing` or `acting` |
| The gate reopens it | `unsure`, `stuck`, terminal | the reopen rule that exists, then `preparing` or `acting` |

Every `acting` row ends in `done`, `gone`, `dismissed`, `stuck`, or `unsure`, which have exits today.
`acting` is reachable from a new source ID, `prepare`, a retry, and a reopen. Each reads `items.action`,
so an action item never becomes `ready`.

#### Upgrade and rollout

- An existing store gets the columns at the next start, with no step for you. Open items finish as
  before. A kit 8 to 11 gate sends no `action`.
- After the upgrade, run `contrib/dev-cue/install.sh review build auto-merge`, as the README says. The
  new gate files need kit 12. Update `contrib/dev-cue/README.md` and the gate headers.
- **Downgrade is not supported.** An older binary does not know `acting`. The release notes say so.
- CI: the existing Go and Node jobs. No new dependency.
- One-time effect: a PR that waits for a merge when you upgrade gets its action at the next check.

### Security

An action runs as the gate: `node .cue/run.ts`, outside the sandbox and the guard, with the `gate.env`
secrets, the stderr redaction (`v2.go:548`), and the reply refusal (`v2.go:557`). It can do what
`check`, `prepare`, and `ended` can do today, and no more. `gate.hosts` stays declared, not enforced
(`docs/design.md:883-889`). The change adds no access.

The change narrows two things:

- **Pause holds.** An action never starts on a paused or held job. Today a merge in `check` stops on
  pause only because a paused job runs no check.
- **One action at a time for each job** (the hook slot, `hooks.go:61`), and none while a run of the same
  job and key is `running`.

The change does not narrow three things. They are as today.

- **A running action finishes** after a pause, a hold, or a dismiss, within `gate.hook_timeout`. After a
  dismiss, its GitHub write stays, and its result does not commit.
- **Across jobs, and for a run that starts during an action, only the SHA pin and the lease guard.**
  `runs_one_per_key` covers `(job, key)` (`store.go:86`). A `check` can also run while an action runs. The
  expected SHA of `mergePr` and the lease of `pushLease` refuse a write on a moved head.
- **A timeout can leave a child running.** Read-before-write on every try stops a repeat. `auto-merge`
  re-reads the PR and the markers. `build` uses the lease and `done-before`.

**Counters, `items.action`, and `items.result` belong to cue and the gate.** The guard allows every `cue
report <verb>` (`internal/guard/bash.go:49`). The CLI (`internal/cli/inrun.go:84`) and the journal reader
(`internal/daemon/runs.go:703`) check the verb. This slice adds no verb, so a run cannot make an action
item, write a result, or change a counter. Only a check reply that `CheckReply` validates can mark an
item `action: true`.

**The `out/` folder is hostile input.** An action item of these gates has no run, so `out/` is empty. A
gate with `prepare` and an action reads `out/` with the rules of `ended` (`docs/design.md:675-681`).

**Text.** `result` and `hook_error` are cleaned of control characters and cut to 300 bytes. The result of
`auto-merge` is fixed text. No model reads either field.

**Attack inputs.**

- `internal/guard/attacks_test.go`: `cue report action item:i1 done`, `cue report result item:i1 merged`,
  `cue report acting item:i1`, `cue report counter item:i1 fixes 0`. Each is refused or is no verb, and
  the test shows that `items.action`, `items.result`, `items.status`, and the counters do not change.
- `internal/daemon` journal test: a forged entry with the verb `action` or `result` changes nothing.
- `internal/gate`: an action reply with a `gate.env` value; with `items`, `gone`, `cursor`, `prepared`, or
  `link`; with a `status` of `ready`, `stuck`, or `""`; with a `result` of 5,000 bytes or with control
  characters; `action: true` from a gate without the hook; `action: "yes"`. Each is refused or cut.
- `internal/daemon`: an item that the gate marks `acting` is never claimed by `dispatch`, also with
  `ManualRun`.
- `contrib/dev-cue/auto-merge.test.ts`: the action refuses a PR on the deny list, a fork, a draft, and a
  PR whose head differs from `data.head`, as `check` did before.

### Tests

- `internal/store` (`hooks_test.go`, `items_test.go`):
  - one test for each transition row above;
  - for each of places 1 to 11, an action item becomes `acting`, never `ready`;
  - a dismiss during an action wins: `ActionDone` returns false and the status stays `dismissed`;
  - `StartAction` sets `hook_started_at` and does not change `hook_seq`;
  - `ActionFailed` counts tries and ends `stuck` at `max`, and `ended` runs with reason `stuck`;
  - `ActionCutOff`: first call keeps `acting`, second gives `unsure`;
  - `NextHook`: a paused or held job returns no action; an action waits while a run of its job and key is
    `running`, and a run of another key does not block it; an `ended` hook still runs on a paused job;
  - a counter-limit raise on an action item gives `stuck`;
  - upgrade: open a store from before the change (`testdata`, slice 1's file): the columns exist, an open
    run item still finishes, and its `action` is 0.
- `internal/daemon/hooks_test.go`:
  - a paused or held job starts no action;
  - an action runs with `attempt`, `max_attempts`, and `resumed` false on the first try, true on the next;
  - a failure writes a gate log row with `hook = 'action'` and counts a try; a timeout counts as a failure;
  - `recoverActions`: cut off once runs with `resumed`; cut off twice is `unsure`; it runs before the
    first `runHooks`;
  - a dismiss during a running action: its result does not commit, and `hook_started_at` clears;
  - `sweepItemFolders` dismisses an `acting` item of a removed job; `CleanItem` refuses one;
  - a gate that loses its `action` hook makes the item `stuck`;
  - `why.go`: an `acting` item has the text and evidence of rule 11.
- `internal/gate` (`v2_test.go`): `CheckReply` accepts `action: true` with the hook and refuses it
  without; `CheckActionReply` and each attack input above; `ParseTypes` accepts `action` in `hooks`; the
  request has `resumed`; kit 11 and kit 12 `--describe`.
- `internal/gate/kit` (`testdata/kit.test.ts`, `kit_test.go`): `Version` and `KIT` are 12; `run(g,
  "action", ...)` returns the reply; a gate with `action` lists it in `describe`; `item({ action: true })`
  serializes; a gate without the hook that sets `action` throws; `ctx.resumed` and `ctx.max_attempts`.
- `internal/tui` (`gate2_test.go`): view tests for `acting` in the list, the detail (result, error, tries,
  cut-offs, next try, the label), the legend, and an inbox row for a stuck action item.
  `internal/cli`: `cue show item:<id>` prints the action fields.
- `internal/guard/attacks_test.go` and the journal test: the attack inputs above.
- `contrib/dev-cue/auto-merge.test.ts`:
  - `check` makes no GitHub write: the fake records every call, and a `POST` or `PUT` fails the test;
  - a dry check lists the same items and writes nothing;
  - the action merges at the pinned SHA after the comment;
  - a moved head replies `gone` and does not merge;
  - a head that moves between `check` and the action gives `gone` and no merge;
  - an action that merged and then threw does not merge again on the next try (the PR is closed: `gone`);
  - a hold, a `hold` marker, and a Jev score at or above `MAX_RISK` reply `done` "held: ...";
  - a failed GitHub read throws.
- `contrib/dev-cue/build.test.ts`:
  - `check` reports `<task>:mainmerge@<sha12>` with `action: true` for a clean merge, and runs no
    `mergeMain`;
  - the action pushes with the lease at `head`; `moved` replies `gone`; `done-before` replies `done`;
  - a failed merge throws and `check` makes no `conflict@` ask for it;
  - `prepare` returns `{}` and `ended` does nothing for `mainmerge`;
  - the card matches the id of `mainmerge`;
  - the fix and merge rounds of slice 1 do not change.
- `docs/design.md` has no test. The build run updates it with the code.
