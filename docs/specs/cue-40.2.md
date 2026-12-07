# CUE-40.2: A gate says why it does not list work

This spec is slice 2 of CUE-40. Slice 1 (`docs/specs/cue-40.md`, landed as `internal/daemon/why.go`)
names every cause that the daemon knows. This slice lets a gate say why it left work out of a check.

## Problem

The daemon sees only the items that a gate lists. When a gate sees work and does not list it, `cue why`
cannot say so. Two cases cost a person time today:

- A task waits for another task or a dependency. `spec.gate.ts:205` and `council.gate.ts:165` skip it with
  `continue`, and `build.gate.ts:189` does the same. The skip leaves no trace.
- A PR is not ready for the job. `review.gate.ts:276`-`285` skips a PR with red CI, a PR that a
  `cue:review` marker already names, and a PR with `cue-stop`. Each skip writes a log line at most.

For a job with no items, slice 1 shows only the last check's time, trigger, and summary
(`unlisted`, `internal/daemon/why.go:405`). The person still reads the gate's log or the code.

## Goal

- A protocol 2 check reply can carry an optional list `waiting`. Each entry names a piece of work
  and the reason that the gate did not list it. A reply without the field stays valid.
- The daemon stores the list with the check, so the list survives a restart.
- `cue why job:<name>` shows the reasons of the last check that gave them. `cue why item:<id>` shows the
  reason for an open item that the gate names.
- A new cause `dependency` says that the work waits for another item.
- The four dev-cue gates fill the field for the cases above.
- `cue why` and the TUI show a reason as data: cleaned, cut, and never run.

## Not in scope

- The build job's own code. It needs no change.
- Any reason for work that the gate does not see at all.
- A new route or a new command. `GET /why` and `cue why` stay as slice 1 made them.
- Protocol 1 gates. They cannot fill the field.
- A list of waiting work in the inbox, or a new TUI screen.
- A change to which work a gate lists. Only the explanation is new.

## Design

### The reply

`gate.Reply` (`internal/gate/v2.go:150`) gets a field, and so does `gate.Output` (`internal/gate/gate.go:47`),
which carries the reply into the daemon:

```go
// Waiting is work that the gate saw and did not list.
type Waiting struct {
	ID     string `json:"id"`           // the source ID that the work would have
	Reason string `json:"reason"`       // one line for a person
	On     string `json:"on,omitempty"` // the ID of the item or task that it waits for, or ""
}
```

`Waiting` lives in `internal/store` (as `store.Waiting`), next to `store.GateItem`, so that the store and the
gate package both use it.

```go
Waiting    []store.Waiting `json:"waiting"`
WaitingSet bool            `json:"-"` // the reply had the field, even as []
```

The meaning of the field follows the cursor (`Reply.UnmarshalJSON`, `internal/gate/v2.go:559`):

- A reply without `waiting` keeps the stored list. A gate that returns early with "no change"
  (`spec.gate.ts:192`) does not erase its own reasons.
- A reply with `"waiting": []` clears the list.
- A reply with entries replaces the list.

`UnmarshalJSON` sets `WaitingSet` when the key is present. `check2` copies both fields into `gate.Output`
(`internal/daemon/gate2.go:82`).

The field `on` is new. The task text suggests that cue read the reason for a name. A text match is fragile and
a gate can word a reason in any way. A separate field is exact. See "Decisions made".

### The types check

`gate.CheckReply` (`internal/gate/v2.go:483`) validates `waiting` after the items, in the style of the item loop:

| Rule | Limit |
|---|---|
| number of entries | `MaxWaiting = 100`; more is an error: `check: 120 waiting entries; the limit is 100` |
| `id` | required, at most `MaxIDLen`, unique in the list |
| `reason` | required; `store.Clean`, then `cut` to `MaxReason = 200` bytes |
| `on` | at most `MaxIDLen`; `store.Clean` |

The cut must not split a rune. `cut` (`internal/gate/v2.go:551`) cuts bytes, so the build adds a rune-safe cut
for the reason, as `cutLine` does (`internal/daemon/why.go:51`), and uses it for `Reason` only. The existing
`cut` stays as it is.

`CheckProgressReply` (`internal/gate/v2.go:529`) rejects a progress reply that has `waiting`: the field belongs to
checks. It checks `r.WaitingSet`.

### The kit

`internal/gate/kit/gate.ts`:

- `CheckOut` gets `waiting?: Waiting[]`, with `export type Waiting = { id: string; reason: string; on?: string }`.
- `CheckCtx` gets a helper `wait: (w: Waiting) => Waiting`. It returns its argument, as `item` does
  (`internal/gate/kit/gate.ts:187`), so a gate writes `waiting.push(wait({ id, reason, on }))` and the types
  catch a wrong field.
- `LIMITS` (`gate.ts:439`) gets `waiting: 100` and `reason: 200`.
- `run` (`gate.ts:503`-`509`) checks the same rules as the Go check, with `GateError` messages in the same words,
  and copies `waiting` to the reply. A gate that returns no `waiting` sends no field. A gate that returns `[]`
  sends `[]`. The kit cuts `reason` at `LIMITS.reason`.
- `CheckReply` (`gate.ts:455`) gets `waiting?: Waiting[]`.

`kit.Version` goes from 8 to 9 (`internal/gate/kit/kit.go:13`). `MinVersion` stays 4: a gate on kit 8 still works,
because the field is optional. Change the `KIT` constant and the header line of `gate.ts`
(`TestVersionMatchesTheTypeScriptKit`, `internal/gate/kit/kit_test.go:44`). Copy the new `gate.ts` to
`contrib/dev-cue/.cue/gate.ts`; the two files stay equal.

### Storage

**Decision: a new column `gate_checks.waiting`.** The reasons belong to a check, and a check row already holds
what the last check returned. Add to `columns` (`internal/store/store.go:186`, after the `announced` line):

```go
{"gate_checks", "waiting", "TEXT NOT NULL DEFAULT ''"}, // JSON list of store.Waiting; '' when the reply had no field
```

- `store.GateCheck` gets `Waiting []Waiting` with `json:"waiting,omitempty"`. `LogCheck` writes `''` for a nil list
  and `'[]'` or the JSON list for a set one. A reply that cleared the list must differ from a reply with no field,
  so `GateCheck` also gets `WaitingSet bool`, with `json:"-"`; `LogCheck` writes the column only when it is true.
- `checks()` (`internal/store/store.go:539`) reads the column into `Waiting`. The control API then also shows the
  list in `GET /jobs/{job}/checks`. That route already shows the check's summary and error, so it shows no new
  kind of fact.
- New method:

  ```go
  // LastWaiting returns the list of the job's latest real check that set it, and when that check began.
  func (s *Store) LastWaiting(job string) (ws []Waiting, at int64, ok bool)
  ```

  Query: `SELECT waiting, CASE WHEN started_at>0 THEN started_at ELSE at END FROM gate_checks WHERE job=? AND hook=''
  AND dry=0 AND waiting!='' ORDER BY id DESC LIMIT 1`. A failed check and a skipped check write `''`, so they do
  not hide the last good list. `ok` is false when no row has the column set.
- `runCheck` (`internal/daemon/runs.go:121`): `logCheck` for the `quiet` and `items` results sets `Waiting` and
  `WaitingSet` from `out`. A dry check, a failed check, and a commit error store nothing.

**After a restart** the list is still there. The column is in the database, so `LastWaiting` returns the list
that the last check gave, and `cue why` shows its age. This is the reason to prefer the column to memory: a memory
list would be empty until the next check, which can be 30 minutes away, and `cue why` would say "no reasons"
for a gate that had given them. Rejected: a memory map in `Daemon` (`d.gateNotes` style,
`internal/daemon/daemon.go:67`).

The list can be stale: the gate may have changed its mind since. Evidence lines say when the check ran, so a
person can judge. A newer check that sets `waiting` replaces the list.

### `cue why`

`internal/daemon/why.go`:

- New constant `CauseDependency = "dependency"`, added to the list at the top of the file.
- `whyInput` gets `waiting []store.Waiting` and `waitingAt int64`. `whyInput(name, now)` fills them from
  `d.Store.LastWaiting(name)`.
- The text of the cause table gets one row:

  | Cause | Meaning | Evidence | Action |
  |---|---|---|---|
  | `dependency` | The work waits for another item. | the gate's reason, and what it waits for | what clears it, such as "finish CUE-5" |

**Item rules.** The order of the checks in `docs/specs/cue-40.md` changes in one place: the gate's reason
comes before the plain `unlisted` rule. In `explainItem`, before the final `unlisted(...)` call
(`internal/daemon/why.go:315`), add:

> 15. The last check that set `waiting` names the item's `SourceID`. If the entry has `on`, the cause is
>     `dependency`. If not, the cause is `unlisted`, and the evidence holds the reason.

Text for `dependency`: `the item waits for <on>`. Evidence: `gate: <reason>` and `reasons from the check <age>`.
The action is `wait for <on> to be done`. For the plain `unlisted` case, the text stays "the gate does not list the
item", with the evidence line `gate: <reason>` ahead of the last-check lines. A matching entry makes `unlisted`
print the gate's reason; an item with no entry prints what slice 1 prints.

**Job rules.** In `explainJob`, rule 5 (open items) stays. Insert a new rule 6 and move the old rule 6 to 7:

> 6. Nothing is open, and the last check that set `waiting` has entries: if every entry has `on`, the cause is
>    `dependency`. Otherwise it is `unlisted`. The text is `N tasks wait` (`N` counts entries). The evidence lists
>    up to 5 entries as `<id>: <reason>`, then `and M more`, then the last-check lines of slice 1.
> 7. Otherwise: `unlisted`, as slice 1.

Rule 5 adds one evidence line when entries exist: `N more wait, as the gate says`. It changes no cause.

`explain` stays a pure function, so the tests give it `whyInput` values with `waiting` set.

`Lines()` already runs each line through `cutLine` (`internal/daemon/why.go:51`), which calls `store.Clean`,
turns line breaks to spaces, and cuts at 200 bytes. A reason therefore cannot break the screen or the CLI.

### The TUI

No new screen. The job detail and the item detail print `Why.Lines()` (slice 1), so the reasons show with no TUI
change. The build adds one capture at 80x24 in `internal/tui/drive_test.go`: a job with no items whose last check
gave two reasons. The evidence lines carry `lowMark`, so a short screen drops them first (slice 1 rule).

### The dev-cue gates

Each gate fills `waiting` only where it already skips work with `continue`. The reason is one line of plain text,
at most 200 bytes. Each gate fills at most 100 entries; a gate with more writes the first 100 and adds the count to
its summary.

| Gate | Case | Entry |
|---|---|---|
| `spec.gate.ts:205` | `waiting(task, all).length` | `{ id: "<task>:spec", reason: "<dep> is not Done", on: "<dep>" }`, for the first undone dependency |
| `council.gate.ts:165` | the same | `{ id: "<task>:<vars.stage>", ... }` (`council.gate.ts:168`), the ID the item would have |
| `build.gate.ts:189` | the same | `{ id: "<task>:build", ... }` |
| `review.gate.ts:276`-`285` | a PR with red CI, a `cue:review` marker on its head, or `cue-stop` | `{ id: "<task>:review@<sha12>", reason: "PR #<n>: CI is red" }`, and the same with "already reviewed" and "labeled cue-stop" |

The helper `waiting(task, tasks)` (`contrib/dev-cue/lib.ts:239`) returns the list of undone dependencies. Its first
element gives `on`. The build reads it again to write the reason, with no change to the helper.

The early return "no change" (`spec.gate.ts:192`, `council.gate.ts:152`) sends no `waiting`, so the stored list
stays. A check that scans the tree sends the list, empty or not, so a dependency that became Done leaves the list.

The review gate skips a PR for the reasons that the code has. It has no test for "approved" (no code path reads a
review state there). See "Open questions".

### docs/design.md

- In "Gate" (protocol 2, the check reply): add `waiting`, its three rules (absent keeps, `[]` clears, a list
  replaces), the limits, and the `on` field.
- In "The gate check log": add the column `waiting`.
- In "Why an item does not move" (slice 1): add the cause `dependency`, rule 15 for an item, and the new job rule 6.
- In the kit notes: kit 9 adds `wait` and `CheckOut.waiting`.

## Security

No change to the guard, the policy, or the secrets. The reason is text from a gate, and a gate is code that
a person wrote, but its input can come from the network (a PR title, a task title, a dependency name). Cue treats
the text as data:

- `store.Clean` removes control characters, including ESC, NUL, and bell, in `CheckReply` and again in
  `Lines()` (`cutLine`).
- The reason is cut to 200 bytes in `CheckReply`, on a rune boundary, and the list to 100 entries.
- `gate.Hook` already refuses a reply that holds the value of a secret (`internal/gate/v2.go:468`), so a
  reason cannot carry one.
- Cue never puts a reason in a prompt, a command argument, or an environment variable. The reason goes only to
  the database, `GET /why`, `GET /jobs/{job}/checks`, and the CLI and TUI output. The tests below check the
  daemon code that reads `Waiting` for any other use.
- `cue why` is still a command that a run cannot call (slice 1 added the guard cases). Slice 2 adds no command.

Inputs for the tests (`internal/gate/v2_test.go` and `internal/daemon/why_test.go`; the guard's
`internal/guard/attacks_test.go` needs no new case):

- a reason with `\x1b[2J`, a NUL, and a `\r` carriage return: cleaned, and no line of `Lines()` holds a control
  character;
- a reason of 100 KB and one of 199 bytes ending in a 3-byte rune: cut on a rune boundary;
- 101 entries: an error;
- a duplicate `id`, an empty `id`, an empty `reason`: an error;
- a reason that looks like a command (`$(rm -rf ~)`, `; cue why x`): shown as text, run by nothing;
- a progress reply that holds `waiting`: refused.

## Tests

- `internal/gate/v2_test.go`: a check reply with `waiting` and one without it, as `WaitingSet` shows; `"waiting": []`
  sets `WaitingSet` with no entries; every attack input above; the progress refusal; an old reply
  (kit 8 shape) still parses.
- `internal/gate/kit/testdata` and `internal/gate/kit/kit_test.go`: a new `waiting.gate.ts` (or a case in
  `kit.test.ts`) that returns `waiting` through `wait()`, an empty list, and no field; limits and error messages
  equal the Go ones; `TestVersionMatchesTheTypeScriptKit` passes with 9. A test that `contrib/dev-cue/.cue/gate.ts`
  equals the kit file, if the repository has none (check `internal/gate/contrib_test.go`).
- `internal/store`: a test for the migration (a database from before the column opens and `LastWaiting` returns
  `ok == false`), for `LogCheck` and `LastWaiting` (set, cleared with `[]`, and absent: the latest row that set the
  column wins), and that a failed check and a dry check do not hide the last list.
- `internal/daemon/why_test.go`: `dependency` for an item and for a job with no items; `unlisted` with the gate's
  reason for an item and for a job; a job with `waiting` and open items (the extra evidence line, same cause as
  slice 1); more than 5 entries print `and M more`; an item with no entry prints the slice 1 text; the order: a
  paused job with entries still says `limit`.
- `internal/daemon/daemon_test.go` or `runs_test.go`: a check that returns `waiting` stores it; a later check with no
  field keeps it; a check with `[]` clears it; a failed check keeps it; a daemon restart (`Open` the same database
  again) still reads it.
- `internal/daemon/api_test.go`: `GET /jobs/{job}/checks` shows the list.
- `internal/tui/drive_test.go`: one capture at 80x24 (job with no items, two reasons), for the PR summary. In
  `internal/tui/view_test.go`: no line is wider than the screen with a 200-byte reason.
- Dev-cue gates: tests next to the existing gate tests (`contrib/dev-cue`) for `spec`, `council`, `build`, and
  `review`: a task with an undone dependency gives an entry with `on`; a task whose dependency is Done gives none;
  the "no change" return has no `waiting`; 101 waiting tasks give 100 entries and a count in the summary.
- `internal/gate/contrib_test.go`: the four gates still load with kit 9.

## Open questions

1. **"A PR that is not approved".** The task asks for that reason. The review gate has no code that reads an
   approval. It skips PRs for red CI, an existing review marker, and `cue-stop`. This spec writes those three
   reasons. Suggestion: ship them. If the task means the auto-merge gate (a PR that waits for a review),
   write that in a later task.
2. **`on` is a field, not a parse.** The task says "an entry whose reason names another item". This spec adds `on`,
   so cue never parses text. Suggestion: keep it. A gate that cannot name the item leaves `on` out, and the cause
   is then `unlisted`.
3. **Absent keeps the list.** A check that sends no `waiting` leaves the last list. The cost is that an old gate that
   never sends the field never clears a list either, but such a gate never sets one. Suggestion: keep it.
4. **Row retention.** The code has no job that deletes old `gate_checks` rows except progress rows
   (`internal/store/items.go:725`). If a later task prunes the table, `LastWaiting` can lose the list. Suggestion:
   leave it; the list returns with the next check.
