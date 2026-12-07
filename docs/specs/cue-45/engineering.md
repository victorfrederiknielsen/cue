# CUE-45 engineering design: webhook routing for more than one repository

## Summary

**Two findings about today's code come first.**

1. **The input rule in the task is false today.** The task says a delivery never reaches
   a prompt. A model gate gets its whole gate input in the prompt, payloads included
   (`internal/gate/gate.go:109-114`). The input comes from `ClaimDeliveries`
   (`internal/daemon/runs.go:105-114`). The `docs/specs/cue-11.2.md` spec states the same
   false rule (line 255). The correct rule is this: a payload reaches a gate as untrusted
   data, and no value from a delivery reaches an argument or an environment variable. The
   repository value that this task adds reaches no prompt, because the gate input gets
   the config value, not the payload value.
2. **An unknown repository marks every forwarder as alive.** `fwdTouch`
   (`internal/daemon/forward.go:438-457`) falls back to every entry when the payload names
   no known repository. A dead forwarder then looks alive in
   `cue webhook forward status`.

Most of the task exists already. `webhooks.forward` is a list, with one supervisor for
each entry (`forward.go:184`). The hourly cap and the gap count per job
(`internal/daemon/daemon.go:100-106`, `:444-446`). Event filters exist
(`trigger.webhook.events`, and the `events` of a forward entry). This design adds what is
missing:

- Each forward entry gets its own secret. The entry whose secret verifies a delivery
  names its repository.
- A job, or its lifecycle, names its repository with `trigger.webhook.repo`.
- `POST /hooks` passes a delivery only to the jobs of its repository.
- A forwarder that goes down slows only the jobs of its own repository.
- The store keeps the repository of each delivery, so the last delivery survives a
  restart.
- `cue doctor` shows one line for each forwarder.

A job without `repo` takes every repository, as today. Nothing changes for an existing
setup.

## Design

### `internal/config`

`config.Forward` (`internal/config/config.go:50-53`) does not change. A list of entries
already works.

### `internal/job`

- Add `Repo string` to `Webhook` (`internal/job/webhook.go:14`), with the YAML key
  `repo`.
- Move the `forwardRepo` regexp and the `.`/`..` check from
  `internal/daemon/forward.go:29` and `:86-89` to `job`, as `ValidRepo(s string) error`.
  Both `validateWebhook` (`job/webhook.go:47`) and `validateForward`
  (`forward.go:85`) call it.
- Add `RepoKey(s string) (string, bool)`. It returns the ASCII-lowercase form of `s`, and
  false when `s` has a byte over 0x7f or fails `ValidRepo`. All repository compares use
  this function. **Do not use `strings.EqualFold`.** It folds Unicode, so the Kelvin sign
  equals `k` (see Spike 1).
- Add `Repo string` to `Lifecycle` (`internal/job/lifecycle.go:52`, next to `Cwd`). The
  merge copies it into each stage job that has `trigger.webhook` and no `repo` of its
  own. It sets `Origin["repo"]` the way the merge does for `cwd` (`lifecycle.go:517-526`).
  A job value overrides the lifecycle value.

### `internal/daemon`: the forwarder secret

`forwardSecret` (`forward.go:108`) stays the one root secret in the file `forward.secret`.
Add `entrySecret(root, repo string) string`:
`hex(HMAC-SHA256(root, "cue-forward:" + RepoKey(repo)))`. `startForwarders`
(`forward.go:230`) passes the entry secret to `forwardArgs`, not the root secret.

This needs no new file and no config edit. The daemon starts every forwarder anew at
start, so each one gets its derived secret at once.

### `internal/daemon`: `POST /hooks`

`fanOut` (`internal/daemon/webhook.go:121`) changes in this order:

1. Read the body, and check `forwardOn`, as today.
2. Try `VerifyHook` with the secret of each valid entry. Each try is a constant-time
   compare. The entry that verifies is the delivery's entry. No entry verifies: the same
   404 and `logRejected("*", req, "bad signature (forwarder)")`, as today.
3. Decode the body, as today.
4. **Cross-check.** `repository.full_name` must be a string, and `RepoKey` of it must
   equal `RepoKey(entry.Repo)`. A ping without a repository passes. Every other case is a
   refusal: the same 404, and `logRejected("*", req, "repository does not match the
   forward entry")`. The detail never holds the payload value.
5. Set `req.Repo = entry.Repo`, from the config. `HookRequest` gets a field
   `Repo string` with the JSON tag `-`.
6. A ping touches only the entry: `connectedAt`.
7. Touch only the entry: `lastDelivery`. Remove the every-entry fallback in `fwdTouch`
   (`forward.go:451-453`). `fwdTouch` takes the entry, not a name.
8. Loop over the jobs, as today (`webhook.go:173`). Skip a job whose `Repo` is set and
   whose `RepoKey` differs from the entry's. A skipped job gets no row, so a two-repository
   daemon does not write a `filtered` row for every job of the other repository.
9. When no job takes part, write one row with `job="*"`, the status `unrouted`, and the
   detail "no job for <entry.Repo>". The status is new in `internal/store/deliveries.go:12`.

### `internal/daemon`: `Deliver`

`deliver` (`webhook.go:301`) checks the repository before `Match` (`webhook.go:309`). The
check runs on every route, so `POST /hooks/{job}` (`webhook.go:73`) applies the same rule.

- `req.Source == "fire"`: no check. `cue fire` still works for a job with `repo`.
- `req.Repo` is set (from `fanOut`): compare it with the job's `Repo`.
- `req.Repo` is empty (the job route): read `repository.full_name` from the payload, and
  compare it with `RepoKey`.
- A mismatch returns 200 with the status `filtered` and the detail "repository is not
  <job.Repo>". The detail names only the config value. The signature passed, so this is a
  filter, not a refusal, as an event filter is today.

### `internal/daemon`: down state

- `forwarderDown(j)` (`forward.go:334`) looks only at the entries whose `RepoKey` matches
  the job's `Repo`. A job without `repo` looks at every entry, as today.
- `capNextChecks` (`forward.go:354`) takes the repository of the entry that exited. It
  changes only the jobs of that repository, and the jobs without `repo`.

Then one forwarder in a crash loop does not put the jobs of every repository on
5-minute checks.

### `internal/daemon`: the gate input

The gate input carries each delivery. Add `repo` to each delivery in the input, with the
value from the `deliveries.repo` column. That value comes from the config. A gate can
then tell the repositories apart in a job without `repo`, without a parse of the payload.

### `internal/daemon` and `internal/cli`: status

- `ForwardEntryView` (`forward.go:71`) keeps its fields. `LastDelivery` falls back to
  `Store.LastDeliveryAt(repo)` when the memory value is zero, so it survives a restart.
- `cmdDoctor` (`internal/cli/system.go:214`) reads `GET /webhook/forward`. It prints one
  line for each entry, with the same words as `cue webhook forward status`
  (`internal/cli/webhook.go:29`):

```
✓ forward:kit/cue      up, last delivery 14:02 (3m ago), 0 restarts
✗ forward:kit/board    backing off, last exit "exit status 1", 4 restarts
! forward:kit/docs     up, silent for 45m
✗ job:review           repo kit/web is in no webhooks.forward entry
! job:council          takes deliveries of 2 forward entries and names no repo
```

`✗` makes `cue doctor` fail: an entry that is invalid, down, or backing off, and a job
whose `repo` is in no entry. `!` is a warning: a silent forwarder, and a job without
`repo` on a daemon with two or more entries. The warning does not stop a job from
loading, so the upgrade needs no edit.

`cue validate` gives the same error for a job `repo` that is in no entry, as a warning
only. A job may name a repository that only its job route serves.

## Data and state

### Job files

`trigger.webhook.repo` and the lifecycle `repo` are optional. An old job file loads
unchanged, and its job takes every repository.

`vars.repo` (for example `contrib/dev-cue/review.yaml:22`) is a template var. It stays
separate. `cue validate` warns when a job sets both, and the two differ.

### Store

Add one column to the `columns` list (`internal/store/store.go:180-200`):

```go
{"deliveries", "repo", "TEXT NOT NULL DEFAULT ''"}, // the forward entry's repo; '' for fire and the job route
```

`addColumns` (`store.go:252`) adds it at start. Old rows keep `''`. Add an index on
`deliveries(repo, at)` with `CREATE INDEX IF NOT EXISTS` in `deliverySchema`
(`deliveries.go:38`). `LogDelivery` writes `req.Repo`. `LastDeliveryAt(repo)` reads
`MAX(at)`, with the status `pending`, `gating`, `accepted`, `filtered`, or `unrouted`.

`gate_checks` does not change. The cap and the gap stay per job (see Fairness).

### Protocol

`ForwardEntryView` does not change. The gate input gets `repo` on each delivery. That is
an additive field. A gate that does not read it works as before.

## Fairness

The cap does not drop a delivery. A delivery over the cap or inside the gap stays
`pending`, and the next sweep takes it (`daemon.go:439-446`). The only drop is
`limit.max_queue`. Pending deliveries count toward it (`webhook.go:314-317`; the default
is 50, `internal/job/job.go:315`). The 429 row keeps no body (`webhook.go:289`), and
`gh webhook forward` does not deliver again. The review of 2026-11-08 was most likely
lost this way. A person must check this with the query under Open questions.

Routing fixes this for jobs with `repo`. Each such job takes the deliveries of one
repository. Its cap, its gap, and its `max_queue` count only that repository. A busy
repository A fills only the queue of A's jobs.

A job without `repo` keeps one cap, one gap, and one queue for every repository. The
design does not split them (see Alternatives). `cue doctor` warns about such a job on a
daemon with two or more entries. The fix is one job per repository, or a lifecycle with
`repo`.

## Security

What changes:

- **Repository identity comes from config.** The entry whose derived secret verifies the
  delivery names the repository. The payload field is only a cross-check. With one shared
  secret, any forwarder could sign a payload that claims any repository.
- **The payload repository value is used for one compare only.** It goes to `RepoKey`,
  then to `==`. It is not logged, not stored, and not put in a detail, an argument, an
  environment variable, or the gate input.
- **Bucket keys come from config.** `deliveries.repo` holds the entry's config value. A
  case variant in a payload cannot make a new bucket.
- **Every refusal of `POST /hooks` gets the same 404.** That covers a bad signature, no
  entry that verifies, and a repository that is missing, not a string, fails `RepoKey`,
  or differs from the entry. The body bytes are the same for each refusal.

What does not change: a local user who can read `ps` sees the derived secrets in argv
(`forward.go:155`), as today with the root secret. That user can forge deliveries for
every entry. Per-entry secrets do not stop that user. They stop one forwarder from
speaking for another repository.

Attack inputs, in `internal/daemon/webhook_test.go`, with two entries `kit/a` and `kit/b`:

- A delivery signed with A's secret, with a payload that claims `kit/b`.
- A delivery signed with the root secret.
- `repository` missing, a number, an object, `null`; `full_name` `"kit/../b"`,
  `"kit/b\n"`, `"Kit/b"` (Kelvin sign), `"kit／b"` (full-width slash), and a
  300-byte name.

Each gets a 404 with identical bytes, leaves `PendingDeliveries` at 0 for both jobs, and
writes a detail that does not hold the payload value.

`internal/guard/attacks_test.go` needs one case: a run that writes `repo: victim/x` into
a job file under `~/.config/cue/jobs/`. The guard refuses it today (`:156-176`,
`:418-432`). The case keeps that true.

## Tests

`internal/job`:

- `ValidRepo` and `RepoKey`: ASCII case, the Kelvin sign, the long s, a zero-width space,
  `.` and `..`, a trailing space.
- A job with `trigger.webhook.repo` loads. A bad value fails validation.
- A lifecycle `repo` reaches a stage job. A job value overrides it, and `Origin` says so.
- An old job file without `repo` loads unchanged.

`internal/daemon` (`webhook_test.go`, `forward_test.go`, `push_test.go`):

- **Isolation.** Entries A and B, and one gate job for each. A delivery for A leaves
  `PendingDeliveries("job-b") == 0`, and `dueGate("job-b")` is false.
- **The job route.** A job with `repo: kit/a` filters a payload of `kit/b` on
  `POST /hooks/{job}`. `cue fire` still reaches it.
- **The attack inputs** under Security.
- **Unrouted.** A delivery for an entry with no job writes one `*` row with the status
  `unrouted`.
- **fwdTouch.** A ping signed by A touches only A.
- **Down state.** A's forwarder exits. `forwarderDown(job-b)` is false, and the next
  check of `job-b` does not move.
- **Fairness.** Copy the test at `push_test.go:325` for A: a delivery every 5 seconds for
  an hour. Then one delivery for B. B's check starts at once, and B gets no
  `queue full`.
- **Upgrade.** One entry and one job without `repo`: every test of today passes
  unchanged.
- **Restart.** `LastDeliveryAt` gives the last delivery after a new daemon starts on the
  same store.

`internal/store`: an old database without `deliveries.repo` opens, gets the column, and
keeps its rows.

`internal/cli`: golden output for `cue doctor` with one entry up, one backing off, and a
job whose `repo` is in no entry.

## Rollout

- CI: no change. The tests run in the current jobs.
- Release: one release. The upgrade runs `addColumns` at start.
- Upgrade: no config edit and no manual step. A setup with one entry and jobs without
  `repo` works as today. The forwarders restart with derived secrets when the daemon
  starts.
- What breaks: a hand-written client that posts to `POST /hooks` with the root secret.
  The code has none.

## Alternatives

- **The payload field as the source of the repository**, compared with the config
  (go-engineer's proposal). It is smaller: no derived secret. The council did not adopt
  it, because with one shared secret a forwarder can speak for every repository, and the
  isolation angle needs identity from config. The derived secret costs one HMAC for each
  entry.
- **One URL path for each entry**, such as `/hooks?f=<index>`. It gives identity without
  a new secret, but anyone who has the root secret can post to every path. The derived
  secret binds identity to a key.
- **`when: {repository.full_name: [...]}`** on each job. It works today
  (`job/webhook.go:169`). It has no lifecycle default, compares exact text, gives no
  `cue doctor` line, and leaves `forwarderDown` global.
- **A per-repository cap inside one job.** `ClaimDeliveries` claims every pending
  delivery in one check, so this needs claims per repository and a `repo` column in
  `gate_checks`. Routing gives the same result for jobs with `repo`, at a much smaller
  cost.
- **Event-type routing.** It exists: `trigger.webhook.events` and the `events` of a
  forward entry. A filtered delivery never becomes pending and starts no check. Out of
  scope.

## Slices

1. **The `repo` key and routing.** `job.ValidRepo`, `job.RepoKey`, `trigger.webhook.repo`,
   the lifecycle `repo`, derived secrets, the `fanOut` and `deliver` changes, the
   `unrouted` row, the `fwdTouch` fix, the scoped down state, and the store column. Tests:
   isolation, the attack inputs, upgrade.
2. **Status and fairness proof.** `LastDeliveryAt`, the `cue doctor` lines, the
   `cue validate` warnings, `repo` in the gate input, and the fairness and restart tests.

Each slice builds and tests alone. Slice 2 needs the column of slice 1.

## Spikes

### Spike 1: does `strings.EqualFold` match non-ASCII look-alikes?

**Question.** `fwdTouch` compares names with `strings.EqualFold` (`forward.go:447`), and
the go-engineer proposed it for routing. The security persona said that it folds Unicode.
Routing must not let a look-alike name match a config name.

**Status.** Answered.

**Script.** `run.sh`, next to `main.go`:

```sh
#!/bin/sh
# Spike 1: does strings.EqualFold match non-ASCII look-alikes of an ASCII repository name?
cd "$(dirname "$0")" || exit 1
export GOFLAGS=-mod=mod
export GOCACHE="$PWD/.gocache"
go run main.go 2>&1 | tee log
```

```go
package main

import (
	"fmt"
	"strings"
)

// asciiLower lowers A-Z only and reports false for any byte over 0x7f.
func asciiLower(s string) (string, bool) {
	b := []byte(s)
	for i, c := range b {
		if c > 0x7f {
			return "", false
		}
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b), true
}

func main() {
	config := "kit/sk"
	cases := []string{
		"kit/sk",
		"Kit/SK",
		"Kit/sk",  // KELVIN SIGN
		"kit/ſk",  // LATIN SMALL LONG S
		"kit/sk​", // ZERO WIDTH SPACE
		"kit/sk ",      // trailing space
	}
	for _, c := range cases {
		low, ok := asciiLower(c)
		fmt.Printf("%-14q EqualFold=%-5v asciiLowerEqual=%v\n", c, strings.EqualFold(config, c), ok && low == config)
	}
}
```

**Command.** `out/spikes/1/run.sh`

**Output.**

```
"kit/sk"       EqualFold=true  asciiLowerEqual=true
"Kit/SK"       EqualFold=true  asciiLowerEqual=true
"Kit/sk"       EqualFold=true  asciiLowerEqual=false
"kit/ſk"       EqualFold=true  asciiLowerEqual=false
"kit/sk​" EqualFold=false asciiLowerEqual=false
"kit/sk "      EqualFold=false asciiLowerEqual=false
```

The third line is the Kelvin sign; the terminal shows it as `K`.

**Answer.** `strings.EqualFold` matches the Kelvin sign and the long s with ASCII names.
An ASCII-only fold refuses both. Decision: every repository compare uses `job.RepoKey`,
and `fwdTouch` stops using `EqualFold`.

## Open questions

1. **What dropped the review on 2026-11-08?** The code says `limit.max_queue`, not the
   hourly cap. A person runs this on the daemon's store and gives back the rows:
   `SELECT job, at, status, detail FROM deliveries WHERE status = 'queue full' AND at BETWEEN 1794096000 AND 1794182400;` (2026-11-08, UTC).
   Suggestion: if the rows show `queue full`, this design fixes it for jobs with `repo`.
   If they show another status, reopen Fairness.
2. **Keep the body of a 429 delivery, so that it can be delivered later?** The operator
   asked for it. Today a 429 row keeps no body, and the forwarder does not deliver again.
   Suggestion: a separate task, because it changes the queue rules for every job.
3. **A per-repository cap inside a job without `repo`?** Suggestion: no. Use one job per
   repository. The doctor warning names such jobs.
4. **Does `gh webhook forward` sign with the `--secret` value as given?** The current code
   depends on it already (`fanOut` verifies with the forwarder secret). Derived secrets
   change only the value. Suggestion: the build checks it with one forwarder before
   slice 1 merges.
5. **Events for a team without a central server, and a claim by assignee.** Suggestion: a
   separate task, as the plan says.
