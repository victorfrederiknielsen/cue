# CUE-40: Say why an item does not move

This spec is slice 1 of 2. It adds `cue why`, the TUI text, and every cause that the
daemon knows from its own state. Slice 2 adds an optional field to the gate's reply, so a
gate can say why it sees work and does not list it. The scope of slice 2 is in
`slices/2.md`.

## Problem

When work stops, the user asks the assistant to find the cause. The assistant reads the
database, the journals, and the daemon log. The task lists seven cases from 2026-11-07 to
2026-11-09: builds that wait on a spike or another task, gates that race on one clone,
a review that the webhook cap dropped, a full queue, `gh` that cannot read its config, a
stale token or a missing secret, and the 5-hour model limit.

No command answers "why does this not move". The facts are in many places:

- The queue says why a ready item waits: `plan` and `blocked`
  (`internal/daemon/queue.go:101`, `internal/daemon/queue.go:184`). It shows nothing for
  an item that is not ready.
- The job's holds and conditions are in `JobState` (`internal/store/store.go:313`).
  `cue show job:<name>` prints them. The TUI job detail prints them
  (`internal/tui/view.go:1038`-`1048`).
- A failed check or hook is in `gate_checks` (`internal/store/store.go:477`) and in
  `items.hook_error`. CUE-3 added `cue logs item:<id>` for it.
- The webhook cap (`maxWebhookChecksPerHour`, `internal/daemon/daemon.go:103`) leaves
  deliveries pending. `dueGate` does not record that it held them
  (`internal/daemon/daemon.go:444`-`446`).
- The model limit has no name. A harness failure puts a hold on the harness
  (`holdHarness`, `internal/daemon/daemon.go:742`), and the hold shows as `harness: <reason>`.
  The words "You've hit your 5-hour limit" match none of the words in `harnessFailure`
  (`internal/harness/claude.go:373`), so a run that stops on the limit is classed as a
  failed item, not as a harness failure.

## Goal

- `cue why <ref>` prints one cause for an item (`item:<id>`) or a job (`job:<name>`). A
  bare ID or name works as in `cue show`.
- The cause is one name from a fixed list. The output also has the text, the evidence, and
  the action (see Design, "The causes").
- The TUI detail block of a selected job and of a selected item shows the same text, built
  by the same function.
- When several causes apply, the order of the checks picks one. The order is fixed and tested.
- A job with no items says when its gate last ran, what started that check, and what the
  check returned.
- A run that stops on the model's 5-hour limit puts a hold on its harness, and `cue why`
  names the cause `model_limit`.

## Not in scope

- The gate's reason for work that it sees and does not list. That is slice 2. In this slice,
  the cause `unlisted` shows what the daemon knows: the last check, its result, and its age.
- The cause "waits for another item or a dependency". Only a gate knows a dependency
  (`contrib/dev-cue/spec.gate.ts:202`). The daemon cannot name it, so the cause belongs to
  slice 2.
- Why a gate raced on one clone. That is a defect of a gate, not a state of an item.
- A new table or column. The text is built when asked, from the tables that exist.
- A change to the queue's text (`WhyNext` and the other why strings). `cue why` reuses them.
- A reset time for the model limit that cue parses (see Open questions). This slice shows the
  harness's own message.

## Design

### The causes

One function chooses one cause. The names are the fixed list. They show in the `cause`
field of the JSON and in the first line of the text.

| Cause | Meaning | Evidence | Action |
|---|---|---|---|
| `moving` | Nothing is wrong. A run works on it, a hook runs, or it starts next. | run ID and age; or queue position | none |
| `ended` | The item is done, gone, or dismissed. | status and time | none |
| `person` | A person must act. | the question; or the error of an unsure or stuck item with its tries; or the PR link | `cue reply`, `cue retry`, `cue dismiss`, or "merge the PR" |
| `limit` | A pause, a hold, or a limit stops it. | the queue's why text; the hold's text; or the count and the limit | what clears it, such as `cue resume job:x` or "wait for the hour to end" |
| `broken` | A hook fails, a gate check fails, a secret cannot be read, a harness is unhealthy for a reason other than the model limit, or the job is not loaded. | the stored error, with the CUE-3 reason, and the count | `cue logs item:<id>`, `cue doctor`, or the file to fix |
| `model_limit` | The model's usage limit holds the harness. | the hold's text, which is the harness's message | "wait for the limit to reset" |
| `unlisted` | The gate does not list it. | the last check: time, trigger, result, and summary | `cue check job:x` |

`dependency` is a name that slice 2 adds to the list. This slice does not return it.

### The order of the checks

For an item, the first rule that matches decides. The order puts the facts that a person
can fix first, and the facts about the whole machine last.

1. Status `done`, `gone`, or `dismissed`: `ended`.
2. The item's job is not loaded (`d.Job(name)` fails, with the text in `jobErrs`): `broken`.
3. Status `in_flight` or `started`: `moving`. If the run `NeedsYou`, the cause is `person`.
4. Status `waiting`: `person`, with `Item.Question`.
5. `Item.Hook` is set and `Item.HookError` is not empty: `broken`, with `HookError`,
   `HookAttempts`, and `HookNextAt`.
6. Status `unsure` or `stuck`: `person`, with `Item.Error`, `Attempts`, and `Requeues`.
   The action is `cue retry item:<id>`.
7. The job's harness has a hold (`js.Holds["harness"]`): `model_limit` when the text matches
   the limit words (see "The model limit"), otherwise `broken`.
8. The job has a condition `lifecycle` or `failing`: `broken`, with the condition's text.
9. The job is paused (`js.Paused`): `limit`, with `PausedBy`.
10. The job has another hold (`js.Holds`): `limit`, with the hold's name and text. Use the
    order of `blocked` (`internal/daemon/queue.go:195`-`210`): `budget` first, then the
    first name in sorted order.
11. Status `preparing`: `moving`, with "the prepare hook has not succeeded yet".
12. Status `ready`, `Item.NextAt` in the future: `limit`, with "tries again at <time>" and
    the attempts.
13. Status `ready`: find the entry of the item's key in `d.Queue(job)`
    (`internal/daemon/queue.go:313`). If the entry starts now, the cause is `moving` with its
    position. Otherwise the cause is `limit`, and the evidence is the entry's `Why`
    (machine full, job at its limit, key busy, rate limit, budget used).
14. A non-terminal item with `PRLink`, and no live run: `person`, with "the PR waits for a
    merge". The build checks this rule after rule 10 and before rule 11, so a PR that
    waits wins over the backoff and queue texts. The number 14 only names the rule.

When a rule needs a fact that the lookup cannot find, the function goes on to the next rule.
The last rule is `unlisted`, with the job-level facts below.

For a job, the rules 2 and 7 to 10 run on the job. Then:

1. The last real check failed (`Checks(job, 1)` with `Result` `failed`): `broken`. An error
   that starts with `gate.env ` is a secret that cannot be read (`gateSecrets`,
   `internal/daemon/gate2.go:98`). The text says "a secret cannot be read" and names it.
2. The gate skipped its check because the queue is full (`d.gateNotes`, `skipGate`,
   `internal/daemon/daemon.go:533`): `limit`.
3. Webhook deliveries wait and the cap holds them: `limit`. See "The webhook cap".
4. Ready items exist: the cause of the first queue entry of the job, as rule 13.
5. Open items exist: the counts of open items by cause, one line each, as rule 1 to 14 give
   them.
6. Otherwise: `unlisted`, with the last check (time, trigger, result, summary), the next check
   time (`js.NextCheck`), and the number of open items. This is the "job with no items" case.

### The model limit

Add the phrases `hit your` and `5-hour limit` to `harnessFailure`
(`internal/harness/claude.go:373`). A run that ends with the text "You've hit your 5-hour
limit" then gets class `harness`, and `endRun` calls `holdHarness` (`internal/daemon/runs.go:866`).
The hold's text is the last line of the result (`lastLine`, `internal/harness/claude.go:406`).

The hold stays until `probeHarnesses` finds the harness healthy
(`internal/daemon/daemon.go:701`). It checks every 10 minutes. Slice 1 does not change that.

`why` names a harness hold `model_limit` when its text, in lower case, holds one of `hit your`,
`usage limit`, `rate limit`, `rate_limit`, or `429`. Any other text is `broken`. One helper,
`isModelLimit(reason string) bool`, in `internal/harness/claude.go` next to `isHarness`, keeps
this list in one place.

The evidence is the hold's text unchanged. If the harness's message has a reset time, the
person reads it there. See Open questions.

### The webhook cap

`dueGate` computes the cap from the store at the time of the check. `why` repeats the same
test. To keep one rule, move the test into a helper in `internal/daemon/daemon.go`:

```go
// webhookHeld says why pending deliveries do not start a check now, or "".
func (d *Daemon) webhookHeld(name string, now time.Time) string
```

`dueGate` calls it for the `hooked` value, and `why` calls it for the text. It returns
`"webhook cap: 60 checks in the last hour"` when `CountChecks` reaches `maxWebhookChecksPerHour`.
It returns `"waits for the gap: next check in 40 s"` when the gap has not passed. It returns
`""` when no delivery is pending or when none is held. `dueGate` behaves as before.

The gap is not a fault, so `why` names the gap `moving` and the cap `limit`. The action for the
cap is "wait; a resync still checks" (the resync ignores both limits, `internal/daemon/daemon.go:439`-`443`).

### The text

New file `internal/daemon/why.go`:

```go
// Why is the answer to "why does this not move".
type Why struct {
	Ref      string   `json:"ref"`      // item:<id> or job:<name>
	Cause    string   `json:"cause"`    // one of the Cause constants
	Text     string   `json:"text"`     // one sentence
	Evidence []string `json:"evidence"` // short lines: facts with times
	Action   string   `json:"action"`   // what the user does, or ""
	Since    int64    `json:"since"`    // when it began, Unix seconds; 0 when unknown
}

func (d *Daemon) Why(ref string) (Why, error)
func (w Why) Lines() []string
```

`Why` builds a `whyInput` (the item, the job state, the queue entry, the last check, the holds)
and passes it to a pure function `explain(whyInput, now) Why`. The tests call `explain` with fixed
inputs, as `plan` is tested with `planInput` (`internal/daemon/queue_test.go:96`).

`Lines()` is the one place that makes the text. It returns:

```
cause   limit
text    job:build is paused by the lifecycle dev-cue
        ...evidence lines, one each
action  cue resume lifecycle:dev-cue
```

The CLI prints the lines as they are. The TUI puts them in `block` with the title and the meta
line, and marks the evidence lines with `lowMark` so that a short screen drops them first
(`internal/tui/view.go:616`-`650`). Each line is at most 25 words (STE). `Lines()` cuts an
evidence line at 200 bytes on a rune boundary, with `store.Clean`, so that a long error does not
break the screen.

### The route and the command

- Route `GET /why?ref=<ref>` in `internal/daemon/api.go`, next to `GET /queue`
  (`internal/daemon/api.go:420`). It answers 404 with the error text for an unknown ref, and 200
  with the `Why` JSON otherwise.
- Command `cue why <ref>` in `internal/cli`, in the style of `cmdShow` (`internal/cli/cli.go:666`),
  with `ref(a, "")` and the same guess for a bare ID. Register it in the switch of `cli.go:169`-`219`
  and in the help text. With `--json`, it prints the `Why` through `o.print`.
- The exit code is 0 for every cause. The command only reads.

### The TUI

- `internal/tui/tui.go:310` (`load`): on the Jobs tab, fetch `/why?ref=job:<sel>` for the selected
  job. On the job screen, for the selected item, fetch `/why?ref=item:<id>`. Keep the answer in
  `dataMsg` with the ref it answers, so that a late answer for another row is dropped, as the
  `checks` and `sources` fields do (`internal/tui/tui.go:333`-`343`).
- `jobDetail` (`internal/tui/view.go:1013`) replaces the lines at 1038-1048 (the hold and
  condition lines) with `Why.Lines()`, and keeps the facts, the queue line, the description, and
  the check lines. The hold and condition text is part of the evidence now.
- `itemDetail` (`internal/tui/view.go:1453`) appends the lines of the item's `Why` after the
  question and error lines. It drops the plain `Error` line when the `Why` evidence holds the same
  text.
- A failed `GET /why` leaves the old detail block as it is today.

### docs/design.md

- In "Control API" (`docs/design.md:1447`): add `GET /why`.
- In "Failure classes" (`docs/design.md:1287`): add that the model's usage limit has class
  `harness`, and list the causes of `cue why` with the order of the checks.
- In "Inbox"/"Gate" no change.

## Security

No change to the guard, the policy, or the secrets. The route `GET /why` is on the control socket.
It shows only text that other routes already show: `GET /items/{id}`, `GET /jobs/{job}`, and
`GET /jobs/{job}/checks`. The text never holds a secret value: `gateSecrets` errors name the
secret, not its value (`internal/daemon/gate2.go:104`), and CUE-3 redacts hook output before it is
stored.

A run must not read this answer. The guard refuses the command `cue` for a run, except
`cue report` (`internal/job/policy.go:91`, `internal/guard/bash.go:49`). Add these inputs to
`internal/guard/attacks_test.go`, each refused:

- `cue why item:i4k2q`
- `cue why job:build --json`
- `/usr/local/bin/cue why item:i4k2q` (the full path of the binary)
- `curl --unix-socket ~/.local/state/cue/control.sock http://x/why?ref=job:build`

The last input follows the existing cases for the control socket in that file. Match the form
that the file uses for the other routes.

## Tests

- `internal/daemon/why_test.go` (new): one test for each cause, on `explain`, and one for the
  order. Table cases:
  - `ended`: a done item.
  - `person`: a waiting item with a question; an unsure item; a stuck item; an item with a PR link
    and no run.
  - `moving`: a started item; a preparing item; a ready item that starts next.
  - `limit`: a paused job; a `budget` hold; a `failures` hold; a ready item with `NextAt` ahead;
    machine full; job at its limit; key busy; rate limit; the webhook cap; a full queue.
  - `broken`: a hook error; a failed check; a check error that starts with `gate.env ` (the
    text names the secret); a condition `failing`; a job that is not loaded; a harness hold that
    is "not logged in".
  - `model_limit`: a harness hold with "You've hit your 5-hour limit".
  - `unlisted`: a job with no items, a last check that returned `none`, and the trigger and age in
    the evidence; a job with no check at all ("no check has run").
  - Order: a paused job with a waiting item gives `person`, not `limit`. A harness hold with a
    ready item gives `model_limit`, not `limit`. A hook error with a paused job gives `broken`.
- `internal/daemon/api_test.go`: `GET /why?ref=item:<id>` answers the JSON, an unknown ref gives
  404, and the route needs the control token as the other routes do.
- `internal/daemon/hold_test.go` or `internal/daemon/lifecycle_test.go`: a run that ends with the
  result "You've hit your 5-hour limit" gets class `harness` and sets the harness hold.
- `internal/harness/claude_test.go`: `isModelLimit` for the five words, and the text that is not a
  limit ("authentication failed").
- `internal/daemon/webhook_test.go` or `queue_test.go`: `webhookHeld` returns the cap text at 60
  checks, the gap text inside the gap, and `""` with no pending delivery. The existing `dueGate`
  tests keep passing.
- `internal/cli/why_test.go` (new): `cue why item:<id>` and `cue why job:<name>` print the lines,
  `--json` prints the JSON, and a missing argument gives "give a ref, such as item:<id>".
- `internal/tui/view_test.go`: the job detail and the item detail show the `Why` lines; the
  evidence lines drop before the cause line on a short screen (`TestDetailGivesWayInOrder`,
  `internal/tui/view_test.go:219`); no line is wider than the screen.
- `internal/tui/drive_test.go`: one captured screen at 80x24 for a paused job and one for a held
  harness, for the PR summary.
- `internal/guard/attacks_test.go`: the four inputs in Security.

## Open questions

1. **The reset time of the model limit.** The task asks for "the reset time". The code has no
   example of the harness's message with a time, and no spike checked its form. This spec shows the
   harness's message as it is. Suggestion: ship it that way. If the message has a reset time, the
   person reads it. Parse the time later, after a spike with a real limit message.
2. **The hold's life.** The harness hold clears when `probeHarnesses` finds the harness healthy,
   every 10 minutes (`internal/daemon/daemon.go:709`). A limit that resets in 3 hours then costs 18
   probes, each a model call. Suggestion: leave it as it is. A change to the probe is a separate task.
3. **The PR to merge.** Rule 14 treats any non-terminal item with a `PRLink` and no live run as
   waiting for a person. The code does not show whether such an item is always waiting for a merge.
   Suggestion: keep the rule. A wrong answer shows the PR link, which the person can check.
4. **Order of rule 7.** A harness hold stops every job of that harness, so this spec checks it
   after the facts about the item (rules 3 to 6), and before the job's pause and holds. Suggestion:
   keep it. The other order tells a person to resume a job that cannot run.
