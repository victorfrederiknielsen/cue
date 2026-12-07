# CUE-45.2: Webhook routing: status display and fairness proof

## Decision page

Slice 1 routes each delivery to the jobs of its repository. This slice shows the result. The
last delivery of a forward entry survives a daemon restart. `cue doctor` prints one line for
each forward entry and each job that routing affects. `cue validate` warns about a job `repo`
that no entry serves. Each delivery in the gate input gets a `repo` field. Two tests prove
the result: a restart test and a fairness test.

Decisions, each with my suggestion:

1. `cue doctor` prints the same words as `cue webhook forward status`, not the sample in the
   engineering document. Suggestion: yes. One helper builds both, so the words cannot drift.
2. When `webhooks.forward` is empty, `cue doctor` and `cue validate` print no forward line
   and no repo warning. A job route can still serve a job with `repo`. Suggestion: yes.
3. A job without `repo` counts only valid entries in the "two or more entries" warning.
   Suggestion: yes. An invalid entry routes nothing.
4. The `cue validate` warning for `vars.repo` against `trigger.webhook.repo` compares the
   `RepoKey` of both values. Suggestion: yes. A case difference is no conflict.
5. `LastDeliveryAt` matches `deliveries.repo` exactly. The column holds the config value of
   the entry. Suggestion: yes.

Not in scope:

- A cap or a gap for each repository inside one job without `repo`.
- Event-type routing, and a 429 delivery that keeps its body.
- A new `cue doctor` flag, and a new API route. `GET /webhook/forward` stays as it is.
- Open questions 1 and 2 of `docs/specs/cue-45.md` (the signing check and the 2026-11-08
  `queue full` query). A person answers them.

What the guard still refuses: no change. This slice changes no guard rule, no policy, and no
secret. A delivery value still reaches no argument and no environment variable. The `repo`
in the gate input is the config value of the forward entry.

## Build appendix

### Problem

After slice 1, a forward entry has a repository, but a person cannot see it work:

- `ForwardEntryView.LastDelivery` (`internal/daemon/forward.go:77`) comes from memory
  (`forwardStatus`, `forward.go:419-420`). A restart sets it to 0. A working forwarder then
  shows "last delivery none".
- `cue doctor` (`internal/cli/system.go:214`) says nothing about forwarders. A job whose
  `repo` matches no entry never gets a delivery. Nothing tells the person.
- A job without `repo` on a daemon with two entries shares one cap, one gap, and one queue
  across both repositories. Nothing warns about it.
- A gate cannot tell the repositories of two deliveries apart without a parse of the
  payload (`internal/daemon/runs.go:112-115`).
- Nothing proves that a busy repository leaves a quiet one alone.

### Goal

- `Store.LastDeliveryAt(repo)` returns the time of the last delivery of an entry. The status
  view uses it when memory has no value.
- `cue doctor` prints one line for each forward entry. It fails for an entry that is
  invalid, down, or backing off, and for a job whose `repo` is in no entry. It warns for a
  silent forwarder, and for a job without `repo` on a daemon with two or more entries.
- `cue validate` warns about a job `repo` that is in no entry, and about a job whose
  `vars.repo` and `trigger.webhook.repo` differ. A warning never stops a job from loading.
- Each delivery in the gate input has `repo`.
- A restart test and a fairness test pass.

### Design

Slice 1 is on main. These parts exist: `deliveries.repo`, `store.Delivery.Repo`
(`internal/store/deliveries.go:37`), the index `deliveries_repo` (`internal/store/store.go:156`),
`job.RepoKey` and `job.SameRepo` (`internal/job/webhook.go:48`, `:66`), and `repoTakes`
(`internal/daemon/forward.go:162`).

#### `internal/store`

Add to `deliveries.go`:

```go
// LastDeliveryAt returns the time of the newest delivery of a forward entry, in Unix
// seconds, and 0 when there is none. A rejected, duplicate, failed, known, or queue-full
// row does not count: the forwarder did not reach a job with it.
func (s *Store) LastDeliveryAt(repo string) int64
```

It runs `SELECT COALESCE(MAX(at),0) FROM deliveries WHERE repo=? AND status IN (?,?,?,?,?)`
with `DeliveryPending`, `DeliveryGating`, `DeliveryAccepted`, `DeliveryFiltered`, and
`DeliveryUnrouted`. An empty `repo` returns 0 at once: `''` marks `cue fire` and the job
route, not an entry. The index `deliveries_repo(repo, at)` serves the query.

`PruneDeliveries` (`deliveries.go:180`) deletes old rows. A forwarder that is silent longer
than the prune age shows "none". This is correct: the value says no recent delivery.

#### `internal/daemon`: the status view

`forwardStatus` (`forward.go:414`) holds `fwdMu` while it builds the view. Do not call the
store under that lock. Build the entries as today. After the unlock, set `LastDelivery` of
each entry whose value is 0 to `d.Store.LastDeliveryAt(e.Repo)`. `fwdSilent`
(`forward.go:446`) keeps its memory values: a restart marks the forwarder as started now, so
it is not silent at once.

#### `internal/daemon`: the gate input

- Add `Repo string` with the JSON tag `repo,omitempty` to `gate.Event`
  (`internal/gate/gate.go:39`).
- In `runCheck` (`internal/daemon/runs.go:112-115`), set `Repo: dl.Repo`. The value comes
  from the column, which holds the config value. A delivery on the job route and a
  `cue fire` delivery have `''`, so the field is absent. A gate that does not read it works
  as before.
- The dry check (`PeekDeliveries`) uses the same loop, so it needs no second change.

#### `internal/cli`: `cue doctor`

Add `internal/cli/doctor_forward.go`:

```go
// forwardDetail is the text of one forward entry, as cue webhook forward status prints it,
// without the repository.
func forwardDetail(e daemon.ForwardEntryView, now time.Time) string

// forwardChecks returns the lines for the forward entries and the jobs of one daemon.
func forwardChecks(v daemon.ForwardView, jobs map[string]*job.Job, now time.Time) []doctorLine

type doctorLine struct {
	Level string // "ok", "warn", or "fail"
	What  string // "forward:<repo>" or "job:<name>"
	Text  string
}
```

- `printForward` (`internal/cli/webhook.go:29`) calls `forwardDetail`. Its output stays
  byte for byte the same; the test `TestPrintForward` (`webhook_test.go:13`) proves it.
- `forwardChecks` returns nothing when `v.On` is false.
- One line for each entry, in the order of the view. An entry with state `invalid` or
  `down` or `backing off` is `fail`. A running entry with `Silent` is `warn`. Any other
  entry is `ok`.
- For each job in name order that has `Trigger.Webhook`:
  - `Repo` set and `job.SameRepo` matches no entry: `fail`, text
    `repo <repo> is in no webhooks.forward entry`. Count an invalid entry as no entry.
  - `Repo` empty and two or more entries are not invalid: `warn`, text
    `takes deliveries of <n> forward entries and names no repo`.
- Do not print a line for a job that routing does not affect.

In `cmdDoctor` (`system.go:214`), after the job loop (`system.go:257-283`) and only when
`cerr == nil`, call `c.Get("/webhook/forward", &v)`. When the call fails, run
`check(false, "forward", err.Error())`. Otherwise print each line. A `fail` goes through
`check(false, …)` so that `bad` counts it and the exit code is 1. A `warn` prints the mark
`!` and does not count. A `warn` uses a new closure next to `check`, with the same column
width (`%-12s`).

Sample output:

```
✓ forward:kit/cue    up  uptime 3h  last delivery 3m ago  restarts 0
✗ forward:kit/board  backing off  uptime —  last delivery 2h ago  restarts 4
✗ job:review         repo kit/web is in no webhooks.forward entry
! job:council        takes deliveries of 2 forward entries and names no repo
```

#### `internal/job` and `cue validate`

Add to `internal/job/webhook.go`:

```go
// RepoWarnings returns the warnings about the repository of a job. entryRepos holds the
// repository of each valid forward entry.
func (j *Job) RepoWarnings(entryRepos []string) []string
```

It returns, in this order:

1. When `j.Trigger.Webhook.Repo` is set, `len(entryRepos) > 0`, and `SameRepo` matches none:
   `trigger.webhook.repo <repo> is in no webhooks.forward entry`.
2. When `j.Vars["repo"]` and `Webhook.Repo` are both set and differ: `vars.repo <a> and
   trigger.webhook.repo <b> differ`. Compare the `RepoKey` of both. When one value has no
   key, compare the text.

`cmdValidate` (`internal/cli/cli.go:1314`) builds `entryRepos` once from
`cfg.Webhooks.Forward` (`cfg` is at `cli.go:1356`). It skips an entry that `ValidRepo`
refuses. It prints each warning as `    warning   <text>`, next to `j.Warnings()`
(`cli.go:1451`). The job stays valid, and the exit code does not change.

`Warnings()` does not take the warnings: it has no access to the config, and a daemon load
must not warn about a routing choice.

#### docs

`docs/design.md`: describe the `cue doctor` forward lines, the `cue validate` warnings, the
`repo` field of a gate delivery, and `LastDeliveryAt` as the source of the last delivery
after a restart. Slice 1 already covers the rest of the routing text.

### Security

No change. The guard, the policy, and the secrets do not change. Two points for the
reviewer:

- `gate.Event.Repo` holds the config value of the forward entry, read from
  `deliveries.repo`. No payload value reaches it. The payload still reaches a model gate as
  untrusted data in the prompt (`internal/gate/gate.go:109-114`), as slice 1 documents.
- `cue doctor` prints repository names from the daemon's own config and job files. It prints
  no payload value and no secret.

No new case for `internal/guard/attacks_test.go`. The case that slice 1 added stays.

### Tests

`internal/store/store_test.go`:

- `LastDeliveryAt`: rows for `kit/a` and `kit/b` with each status. Only `pending`, `gating`,
  `accepted`, `filtered`, and `unrouted` count. The newest of those wins. `kit/b` does not
  affect `kit/a`. An unknown repository and `''` return 0.

`internal/daemon` (`route_test.go`, `push_test.go`):

- Restart. Use `routeDaemon` (`route_test.go:21`). Post one delivery for `kit/a`. Open a new
  daemon on the same store file. `forwardStatus` shows a `LastDelivery` for `kit/a` that
  equals the delivery time, and 0 for `kit/b`. The memory value of a running forwarder wins
  over the store.
- Fairness. Use `routeDaemon`, `fakeClock`, and `startCheck` as `TestWebhookCheckCap`
  (`push_test.go:335`) does. Post one delivery every 5 seconds for an hour for `kit/a`, and
  run the checks of `job-a` as that test does. Then post one delivery for `kit/b` at the end
  of the hour. `dueGate("job-b", now)` is true, `startCheck` runs the check of `job-b` at
  once, and `job-b` has no row with the status `queue full`. `job-a` also has none.
- Gate input. A webhook check of `job-a` hands a gate input whose event has `repo` equal to
  `kit/a`. A delivery on the job route and a `cue fire` delivery have no `repo`. Capture the
  input as the existing gate tests of `runs.go` do.

`internal/gate` (`gate_test.go`): `Event` marshals with `repo` when set and without it when
empty.

`internal/cli`:

- `webhook_test.go`: `TestPrintForward` passes unchanged.
- `doctor_forward_test.go`: a golden output for `forwardChecks` with one entry up, one
  backing off, and a job whose `repo` is in no entry, as the task lists. More cases: a
  silent forwarder gives `warn`. An invalid entry gives `fail`. A job without `repo` on one
  entry gives no line, and on two entries gives `warn`. `v.On` false gives no line.
- `cmdDoctor` exit code: one `fail` line gives exit 1. Only `warn` lines give exit 0.

`internal/job` (`webhook_test.go`): `RepoWarnings` for a repo in no entry, a repo in an
entry with a case difference (no warning), no entries (no warning), and `vars.repo` against
`trigger.webhook.repo`. A job with warnings still loads.

## Open questions

None for this slice. The two open questions of `docs/specs/cue-45.md` stay with slice 1.
