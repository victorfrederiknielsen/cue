# CUE-45: Webhook routing for more than one repository

This is slice 1 of 2. It adds the `repo` key and the routing. Slice 2 (`CUE-45.2`) adds the
status display and the fairness proof. The design is in `docs/specs/cue-45/engineering.md`
and `docs/specs/cue-45/plan.md`. This spec follows both.

## Problem

One daemon can run `gh webhook forward` for more than one repository. `webhooks.forward` is
a list, with one supervisor for each entry (`internal/daemon/forward.go:184`). But every
forwarder signs with one shared secret, and a delivery goes to every job that has
`trigger.webhook` and a gate (`internal/daemon/webhook.go:173-186`). With cue and
cue-board on one daemon, a delivery for one repository starts the gates of both. In five
days, 2,771 of 11,259 gate checks came from a webhook, and 97% of all checks returned
"quiet". A delivery for another repository adds checks that cannot find work.

Three more faults show up with two repositories:

- A forwarder that signs with the shared secret can claim any repository in its payload.
- `fwdTouch` marks every forwarder as alive when the payload names no known repository
  (`forward.go:451-453`). A dead forwarder then looks alive.
- `forwarderDown` and `capNextChecks` (`forward.go:334`, `:354`) treat every job as part of
  every entry. One forwarder in a crash loop puts the jobs of every repository on 5-minute
  checks.

The task text says that a delivery never reaches a prompt. That is false today: a model gate
gets its payloads in its prompt (`internal/gate/gate.go:109-114`). The correct rule is: a
payload reaches a gate as untrusted data, and no value from a delivery reaches an argument
or an environment variable. This spec keeps that rule. The repository value that this
change adds reaches no prompt.

## Goal

- Each forward entry has its own secret. The entry whose secret verifies a delivery names
  the repository of that delivery.
- A job names its repository with `trigger.webhook.repo`. A lifecycle names it with
  `repo`. A delivery for repository A starts no gate of a job with `repo` set to B.
- A job without `repo` takes every repository, as today.
- Every refusal of `POST /hooks` gets the same 404, with the same body.
- An existing single-repository setup needs no config edit and no manual migration.

## Not in scope

- The status display: `LastDeliveryAt`, the `cue doctor` lines, the `cue validate`
  warnings, and `repo` in the gate input. These are slice 2.
- A cap and a gap for each repository inside one job. Routing gives the same result for jobs
  with `repo`. A job without `repo` keeps one cap, one gap, and one queue.
- Event-type routing. `trigger.webhook.events` and the `events` of a forward entry exist.
- A 429 delivery that keeps its body for a later retry.
- Events for a team without a central server, and claiming a task by assignee.
- A change to `config.Forward` (`internal/config/config.go:50-53`). A list of entries
  already works.

## Design

### `internal/job`

- Add `ValidRepo(s string) error`. Move the `forwardRepo` regexp and the `.` and `..` check
  from `internal/daemon/forward.go:29` and `:86-89` into it. `validateForward`
  (`forward.go:85`) and `validateWebhook` (`internal/job/webhook.go:47`) both call it.
- Add `RepoKey(s string) (string, bool)`. It returns `s` in ASCII lower case. It returns
  false when `s` has a byte over 0x7f, or when `ValidRepo` fails. Every repository
  compare uses `RepoKey`. Do not use `strings.EqualFold`: it folds Unicode, so the Kelvin
  sign equals `k` (Spike 1 in the engineering document). `fwdTouch` stops using it.
- Add `Repo string` with the YAML key `repo` and the JSON key `repo,omitempty` to `Webhook`
  (`internal/job/webhook.go:14`). `validateWebhook` rejects a value that fails `ValidRepo`.
- Add `Repo string` to `Lifecycle` (`internal/job/lifecycle.go:52`, next to `Cwd`). The
  merge copies it into each stage job that has `trigger.webhook` and no `repo`. It sets
  `Origin["repo"]` and `Origin["hides.repo"]` as the `cwd` merge does
  (`lifecycle.go:517-526`). A job value overrides the lifecycle value.
- Add `repo` to the `webhook` object in `schema/job.v1.json` (next to `events`, line 50).
- `vars.repo` (for example `contrib/dev-cue/review.yaml:22`) is a template var. It stays
  separate from `trigger.webhook.repo`.

### `internal/store`

- Add `{"deliveries", "repo", "TEXT NOT NULL DEFAULT ''"}` to the `columns` list
  (`internal/store/store.go:180-200`). `addColumns` (`store.go:252`) adds it at start. Old
  rows keep `''`.
- Add `CREATE INDEX IF NOT EXISTS deliveries_repo ON deliveries(repo, at)` to
  `deliverySchema` (`internal/store/deliveries.go:38`). Run the index after the column
  exists: check the order in `store.go:147-151`, and create the index in `addColumns` if
  the schema runs first.
- Add `Repo string` to `store.Delivery`. `LogDelivery` writes it.
- Add the status `DeliveryUnrouted = "unrouted"` (`deliveries.go:12-17`).

### `internal/daemon`: the entry secret

`forwardSecret` (`forward.go:108`) stays the one root secret in the file `forward.secret`.
Add `entrySecret(root, repo string) string`:
`hex(HMAC-SHA256(root, "cue-forward:" + RepoKey(repo)))`. `startForwarders`
(`forward.go:230`) passes the entry secret to `forwardArgs`, not the root secret.

The daemon starts every forwarder anew at start, so each one gets its derived secret at
once. No file and no config key is new.

### `internal/daemon`: `POST /hooks`

`fanOut` (`internal/daemon/webhook.go:121`) changes in this order:

1. Read the body and check `forwardOn`, as today.
2. Run `VerifyHook` with the secret of each valid entry. Each run is a constant-time
   compare. The entry that verifies is the entry of the delivery. When none verifies,
   return the same 404 and call `logRejected("*", req, "bad signature (forwarder)")`.
3. Decode the body, as today.
4. Cross-check. `repository.full_name` must be a string, and its `RepoKey` must equal the
   `RepoKey` of `entry.Repo`. A ping without a repository passes. Every other case is a
   refusal: the same 404, and `logRejected("*", req, "repository does not match the forward
   entry")`. The detail never holds the payload value.
5. Set `req.Repo` to `entry.Repo`, from the config. Add `Repo string` with the JSON tag `-`
   to `HookRequest` (`webhook.go:26`).
6. A ping touches only the entry: `connectedAt`.
7. Any other event touches only the entry: `lastDelivery`. Remove the every-entry fallback
   in `fwdTouch` (`forward.go:451-453`). `fwdTouch` takes the entry, not a name.
8. Loop over the jobs, as today (`webhook.go:173`). Skip a job whose `Repo` is set and whose
   `RepoKey` differs from the entry's. A skipped job gets no row.
9. When no job takes part, write one row with `job="*"`, the status `unrouted`, and the
   detail "no job for <entry.Repo>".

### `internal/daemon`: `Deliver`

`deliver` (`webhook.go:301`) checks the repository before `Match` (`webhook.go:309`). The
check runs for every route, so `POST /hooks/{job}` (`webhook.go:73`) applies the same rule.

- `req.Source == "fire"`: no check. `cue fire` still works for a job with `repo`.
- `req.Repo` is set (from `fanOut`): compare it with the job's `Repo`.
- `req.Repo` is empty (the job route): read `repository.full_name` from the payload and
  compare its `RepoKey` with the job's. A payload without a string repository does not
  match a job that has `repo`.
- A mismatch returns 200 with the status `filtered` and the detail "repository is not
  <job.Repo>". The detail holds only the config value. The signature passed, so this is a
  filter and not a refusal, like an event filter.
- `Deliver` writes `req.Repo` to `deliveries.repo` through `LogDelivery`. A delivery on the
  job route stores `''`.

### `internal/daemon`: down state

- `forwarderDown(j)` (`forward.go:334`) looks only at the entries whose `RepoKey` equals the
  `RepoKey` of the job's `Repo`. A job without `repo` looks at every entry, as today.
- `superviseForward` (`forward.go:265`) calls `capNextChecks` with the repository of its
  entry. `capNextChecks` (`forward.go:354`) changes only the jobs of that repository and the
  jobs without `repo`.

### docs

`docs/design.md`: describe the entry secret, the cross-check, `trigger.webhook.repo`, the
lifecycle `repo`, the `unrouted` status, and the corrected input rule. Fix the same false
rule at `docs/specs/cue-11.2.md:255`.

## Security

This change touches the webhook trust boundary. It adds a derived secret. It does not change
the guard, the policy, or the stored secrets.

- Repository identity comes from config. The entry whose derived secret verifies the
  delivery names the repository. The payload field is only a cross-check. With one shared
  secret, any forwarder could sign a payload that claims any repository.
- The payload repository value is used for one compare: `RepoKey`, then `==`. It is not
  logged, not stored, and not put in a detail, an argument, an environment variable, or a
  prompt.
- `deliveries.repo` holds the config value of the entry. A case variant in a payload cannot
  make a new value.
- Every refusal of `POST /hooks` gets the same 404 with the same body bytes: a bad
  signature, no entry that verifies, and a repository that is missing, not a string, fails
  `RepoKey`, or differs from the entry.
- Unchanged: a local user who can read `ps` sees the derived secrets in the arguments
  (`forward.go:155`), as with the root secret today. That user can forge deliveries for
  every entry. The derived secrets stop one forwarder from speaking for another
  repository. They do not stop that user.

Attack inputs for `internal/daemon/webhook_test.go`, with entries `kit/a` and `kit/b`:

- A delivery signed with A's entry secret, with a payload that claims `kit/b`.
- A delivery signed with the root secret.
- `repository` missing, a number, an object, `null`.
- `full_name` set to `"kit/../b"`, `"kit/b\n"`, `"Kit/b"` with the Kelvin sign, `"kit／b"`
  with a full-width slash, and a 300-byte name.

Each gets a 404 with identical bytes, leaves `PendingDeliveries` at 0 for both jobs, and
writes a detail without the payload value.

`internal/guard/attacks_test.go` gets one case: a run writes `repo: victim/x` into a job
file under `~/.config/cue/jobs/`. The guard refuses this today (`:156-176`, `:418-432`).
The case keeps it refused.

## Tests

Every change comes with tests (AGENTS.md).

`internal/job` (`webhook_test.go`, `lifecycle_test.go`):

- `ValidRepo` and `RepoKey`: ASCII case, the Kelvin sign, the long s, a zero-width space,
  `.`, `..`, and a trailing space.
- A job with `trigger.webhook.repo` loads. A bad value fails validation.
- A lifecycle `repo` reaches a stage job. A job value overrides it, and `Origin` says so.
- An old job file without `repo` loads unchanged.

`internal/daemon` (`webhook_test.go`, `forward_test.go`):

- Isolation. Entries A and B, and one gate job for each. A delivery for A leaves
  `PendingDeliveries("job-b") == 0`, and `dueGate("job-b")` is false.
- The job route. A job with `repo: kit/a` filters a payload of `kit/b` on
  `POST /hooks/{job}`. `cue fire` still reaches it.
- The attack inputs under Security.
- Unrouted. A delivery for an entry with no job writes one `*` row with the status
  `unrouted`.
- `fwdTouch`. A ping signed by A touches only A.
- Down state. A's forwarder exits. `forwarderDown(job-b)` is false, and the next check of
  `job-b` does not move.
- Upgrade. One entry and one job without `repo`. Every existing test passes unchanged.
- `entrySecret` gives a different value for each repository, and the same value for case
  variants of one name.

`internal/store` (`store_test.go`): an old database without `deliveries.repo` opens, gets
the column and the index, and keeps its rows.

`internal/guard/attacks_test.go`: the case under Security.

## Open questions

1. Does `gh webhook forward` sign with the `--secret` value as given? The current code
   depends on it already, and derived secrets change only the value. Suggestion: the build
   checks it with one forwarder before this slice merges.
2. What dropped the review on 2026-11-08? The code points to `limit.max_queue`, not the
   hourly cap. A person can run this on the daemon's store:
   `SELECT job, at, status, detail FROM deliveries WHERE status = 'queue full' AND at BETWEEN 1794096000 AND 1794182400;`
   Suggestion: if the rows show `queue full`, routing fixes it for jobs with `repo`. If
   they show another status, reopen the fairness design before slice 2.
