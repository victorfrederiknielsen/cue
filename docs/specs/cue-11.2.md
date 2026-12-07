# CUE-11.2: Push: start gate checks from GitHub webhook deliveries

This spec is slice 2 of CUE-11. Slice 1 (`docs/specs/cue-11.md`) added the measurement
columns, and they are on main. The design is in `docs/specs/cue-11/engineering.md`,
sections 2 to 7. This spec follows it.

## Problem

The dev-cue jobs poll. A merge starts the next stage only at the next check, which is up to
5 minutes later. About 90% of the checks find nothing to do.

cue already has a push path for a job with `trigger.webhook` and a gate. `POST /hooks/{job}`
stores a signed delivery as pending, and `dueGate` makes the check due at once
(`internal/daemon/webhook.go:70`, `internal/daemon/daemon.go:314`). No dev-cue job uses it,
and nothing sends GitHub events to it. `gh webhook forward` can send them, but nobody
supervises it, and one route per job would need seven forwarders for one repository.

## Goal

After this slice, with `webhooks.forward` set in the daemon config:

- A merge on GitHub starts the check of the next dev-cue job within 2 seconds of the signed
  delivery reaching the daemon.
- When the forwarder is down, or an event is lost, the sweep still finds the change. A test
  shows it.
- After a sleep, a daemon start, or a forwarder restart, one `resync` check per job runs.
- A burst or a forged flood cannot cause more than 12 webhook checks per job per hour.
- `cue webhook forward status` shows the forwarder state, and `cue stats` shows the number
  of missed events.

Without `webhooks.forward`, every job runs on its sweep, as it does today.

## Not in scope

- No polling watcher, no `trigger.watch`, and no GitHub token in the daemon. Slice 3 would
  add them, only if the check of `gh webhook forward` below fails.
- No new job key. The job format does not change (`internal/job/job.go` rejects unknown
  keys, so this matters).
- No `trigger.after` (self-triggers).
- No change to the gate protocol except the new kind `resync`.
- No change to the guard rules, the policy format, or the job secrets.
- cue does not read the payload as truth. The gate lists the open work itself.

## Design

### Step 0: check `gh webhook forward` before the code (done)

A person ran Step 0 by hand on 2026-11-07, because the build has no network and no `gh`.
The facts are under "Notes" at the end of this file. The build does not run Step 0: it
starts from the notes, and follows their three changes. Step 0 recorded:

- The rights that it needs (repository admin, or less).
- Whether it needs an extension (`cli/gh-webhook`) and how `gh` installs it.
- The exact argument list: repo, events, URL, and how it takes the secret.
- Whether one forwarder serves one repository, and how it ends (exit code, output).
- How it reconnects after a sleep, and whether it exits or hangs.
- What GitHub sends for `check_suite` on a real PR.

The facts fit this design. The arguments in the notes replace the planned arguments in
this spec.

### `internal/config/config.go:37`

Add `Forward []Forward` to `Webhooks`, with the YAML key `forward`:

```yaml
webhooks:
  listen: 127.0.0.1:7460
  forward:
    - repo: owner/name
      events: [push, pull_request, pull_request_review, check_suite]
```

`Forward` has `Repo` and `Events`. `config.Load` does not validate. The daemon validates at
start: `repo` must match `^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`. Each event must be in an
allow-list (the four events above). An invalid entry gets a log line and no forwarder.
`forward` needs `listen`. If `listen` is empty, the daemon logs the reason and starts no
forwarder. `config.Load` has no strict decoding, so an old daemon most likely ignores the
key. A test checks it.

### `internal/paths/paths.go`

Add `ForwardSecret()`: `filepath.Join(Root(), "forward.secret")`, next to `ClientToken`
(`:47`).

### `internal/daemon/forward.go` (new)

- **Secret.** `forwardSecret()` follows `clientToken` (`daemon.go:100`): it reads the file,
  and if the file is missing or empty it writes 32 random bytes as hex with mode 0600. It
  does not log the value. The file is not a job secret and is not in config `secrets`.
- **Supervisor.** `startForwarders(ctx)` runs from `Run` (`daemon.go:130`), after
  `serveWebhooks`. For each valid entry it runs a goroutine that starts the child with
  `exec.CommandContext`, no shell. The argument list is fixed, built from the entry's
  validated `repo` and `events`, the URL `http://<listen>/hooks`, and the secret. The exact
  flags come from the notes of Step 0. The environment is `HOME` and `PATH` only. No value
  from a delivery reaches an argument.
- **Backoff.** On exit, the supervisor waits 1 s, then doubles to a maximum of 5 minutes. The
  wait resets after the child runs for 60 s. The child ends when the context ends.
- **State.** Per entry, in memory: `running`, `started_at`, `connected_at`,
  `last_delivery_at`, `restarts`, and `last_exit`. `connected_at` is set when the child
  starts, unless the notes show a better signal (such as a line of its output). The fan-out
  route sets `last_delivery_at`.
- **Resync on restart.** Each (re)start of a child calls `d.resync("forwarder")`.
- **Status.** A control API route `GET /webhook/forward` returns the state. `cue webhook
  forward status` prints one line per entry: repo, state (`up`, `down`, `backing off`),
  uptime, last delivery, and restarts. It prints `forwarder: off` when `webhooks.forward` is
  absent. The route and the CLI follow the other routes in `internal/daemon/api.go:276`.
- **Silent forwarder.** A forwarder that is up and has no delivery for 30 minutes shows
  `silent` in the status and one log line. The daemon takes no other action.

### `internal/daemon/webhook.go`

- Add `POST /hooks` to `hookHandler` (`:73`), next to `POST /hooks/{job}`.
  - Read the body under `MaxHookBody`. Answer 413 and 400 as the job route does. The size
    check comes first, so a large body is refused before the signature check, as today.
  - Verify the signature once with `VerifyHook(job.SignatureGitHub, forwardSecret, ...)`
    (`:138`). A bad signature, or a daemon with no forwarder entry, gets the same 404 as
    every other refusal (`notFound`). It logs one `rejected` delivery row with job name
    `*` through `logRejected`, so the Gate log shows it.
  - Parse the body once. For each job from `d.jobNames()` with `Trigger.Webhook != nil` and
    a gate, call `d.Deliver(name, req)` (`:185`). `Deliver` applies the job's `events` and
    `when` filters, the duplicate check, and the `max_queue` check. The route does not
    copy this logic.
  - Answer 202 with a JSON list of `{job, status}` when at least one job took the delivery.
    Answer 200 when every job filtered it. Answer 422 for a body that is not JSON. A
    replayed delivery ID gets `duplicate` from `Deliver` for each job, and a 200.
- `Deliver` stays the only function that writes a delivery row.
- A job still needs `trigger.webhook.secret` and `signature` (`internal/job/webhook.go:53`
  requires them). The dev-cue files name `github-hook`. Only `POST /hooks/{job}` reads that
  secret. `POST /hooks` ignores it. The setup steps say that the secret is optional until a
  person uses the per-job route.

### Resync: `internal/daemon/daemon.go`

- Add `d.resync(why string)`. For each job with `Trigger.Webhook != nil` and a gate, it
  makes a check due with kind `resync`, after a random delay of 0 to 30 s. It starts the
  check as `schedule` starts a webhook-only check (`daemon.go:375-378`): it does not change
  `NextCheck`. It uses `time.AfterFunc` as the missed-trigger path does (`:383`).
- A job gets at most one resync per 5 minutes: the daemon keeps `lastResync[name]` and skips
  a job that had one.
- A resync does not start while the job's check runs (`d.gating[name]`). It sets `gating`
  and clears it as `runCheck` does.
- Triggers for `resync`:
  - Daemon start: `Run` calls `d.resync("start")` after `d.recover()` (`:119`).
  - Forwarder start and restart (above).
  - Sleep: the main loop (`:136`) keeps `lastTick`. A gap over 10 s between two ticks calls
    `d.resync("sleep")` once. One resync per job covers any number of missed ticks.
- `runCheck` already logs the final `kind` as `trigger` (`runs.go:119`). A resync that finds
  a delivery becomes `webhook` through the override at `runs.go:113`. This is correct.
- Add `"resync"` to the `Trigger` kind type at `internal/gate/kit/gate.ts:175`, and to the
  list of kinds in the gate docs. Check each dev-cue gate (`*.gate.ts`) for a `switch` or an
  `if` on `trigger.kind`. A gate that ignores the kind needs no change. A gate that treats
  an unknown kind as an error must change.

### Forwarder down: `dueGate` and `schedule`

- Add `d.forwarderDown(j)`: true when a forward entry exists for the job's repository and
  its child is not `running`. The job's repository is the repository of the matching
  `webhooks.forward` entry. If the build cannot read the repository from the job file,
  every webhook job counts as part of every entry (see Open question 3).
- `schedule` (`:381`) sets the next check to `min(every, 5m)` for a job where
  `forwarderDown` is true. `j.NextTrigger` stays unchanged. The daemon logs `forwarder down`
  once per outage.

### Check cap: `dueGate` (`daemon.go:308`)

- Add the constant `maxWebhookChecksPerHour = 12`.
- `hooked` (`:314`) becomes true only when a delivery is pending and the job has fewer than
  12 `gate_checks` rows with `trigger = 'webhook'` and `started_at` in the last hour.
- Add `Store.CountChecks(job, trigger string, since int64) int` in `internal/store/store.go`,
  next to `LastCheckStart` (`:492`). It excludes dry rows.
- Deliveries over the cap stay pending. The next sweep takes them, because `runCheck`
  claims every pending delivery. The cap does not apply to `resync`, `interval`, or
  `manual` checks.
- A check that `hooked` starts counts at its start, so a burst cannot pass the cap while a
  check runs.

### The jobs: `contrib/dev-cue`

Each of the seven job files (`triage.yaml`, `spec-draft.yaml`, `council-prd.yaml`,
`council-ux.yaml`, `council-engineering.yaml`, `build.yaml`, `review.yaml`) changes `trigger`:

```yaml
trigger:
  every: 30m
  webhook:
    secret: github-hook
    signature: github
    events: [push]
    when:
      ref: [refs/heads/main]
```

The filters per job:

| Job | `events` | `when` |
|---|---|---|
| `triage`, `spec-draft` | `push` | `ref: [refs/heads/main]` |
| `council-prd`, `council-ux`, `council-engineering` | `push`, `pull_request` | none |
| `build`, `review` | `pull_request`, `pull_request_review`, `check_suite` | none |

A `when` value with `push` and `pull_request` together cannot filter by `ref` for both,
because `when` applies to every event of the job. The councils therefore take no `when`.
The gate lists the work and ignores events that change nothing. A test shows the cost: a
council check that starts from an unrelated push starts no run. `cue validate` must accept
every file, and must not warn about egress (the files have no `policy.egress`).

### Missed events: `internal/stats`

- Add `Missed` to the per-job summary: the number of checks in the period with
  `trigger = 'interval'`, `announced = 0`, and a result that started a run. It uses the
  rows that slice 1 added. `format.go` prints `missed events: N` in the job block, and
  prints `n/a` when the job has no `trigger.webhook`.
- A `resync` check that starts a run with `announced = 0` counts as missed too. Open question 4
  asks for the reviewer's choice.

### Docs

- `docs/design.md`, "Triggers and webhooks" (`:441`): add the fan-out route to the flow
  diagram, a **Forwarder** paragraph, a **Resync** paragraph, the check cap, and the
  forwarder-down rule. Change the listener text at `:479-483`: the daemon can supervise
  `gh webhook forward`. Add rows to the Decisions table (Fan-out secret, Cap, Forwarder
  down). Add the status route and `cue webhook forward status` to the CLI reference.
  Add a line that `trigger.watch` (file paths) is separate.
- `README.md`: one short paragraph and the setup command.
- `AGENTS.md`: the rule that a delivery never reaches an argument, and that the forwarder
  secret file is never read by a run.
- `contrib/dev-cue/README.md`: the setup steps, in the order that engineering section 6 gives:
  upgrade the daemon, add `webhooks.forward`, restart the daemon, run
  `cue webhook forward status`, then copy the new job files. Reinstalling the daemon is the
  user's decision.

### Cost

After the change: 7 jobs × 48 sweeps = 336 checks a day, against 2,880. Worst case per hour:
7 × 12 webhook checks + 14 sweep checks = 98, plus resyncs. The build counts the GitHub
calls of each of the seven gates and records the number in the Notes. If a gate makes more
than 20 calls, the build reports it as an open question before the merge. `cue stats`
already shows checks per job, so the operator sees the budget in use.

## Security

What is new: the daemon runs one child process with the user's `gh` login, and it takes
HTTP on loopback at `POST /hooks`. The daemon has no sandbox, so the child holds the same
rights as the user's `gh`. This is wider than a read-only token (engineering Open question 2).

- **Argument list.** Fixed. `repo` and `events` are validated before use. No delivery value
  reaches an argument or the environment. The environment is `HOME` and `PATH`.
- **Secret.** `gh webhook forward --secret` puts the secret in the argument list, so
  another local user can read it with `ps`. The forwarder secret is therefore separate from
  every job secret, random, and in a 0600 file. A reader of `ps` can forge deliveries only
  for `POST /hooks`. A forged delivery can only cause checks, and the cap, the 1 MB body
  limit, `limit.max_queue`, and `d.gating` bound them.
- **Payload.** Untrusted. `deliver` stores it as the delivery body. The gate reads it as a
  hint. cue does not render it into an argument or a prompt.
- **Refusals.** One 404 for a bad signature, an unconfigured forwarder, and every other
  refusal. The route does not reveal which jobs exist.
- **Files that a run must not touch.** The daemon config (`~/.config/cue/config.yaml`)
  controls `webhooks.forward`, which runs a process with the user's login. The secret file
  controls who can forge deliveries. Both must stay out of reach of a run.

Attack inputs for `internal/guard/attacks_test.go`. The build adds each to the existing
cases, using the cwd and policy of `TestAttacks` (`:12`), and checks that the guard
denies it. If the guard already denies an input, the test records it. If the guard allows
one, the build changes the guard and reports it as a finding in the PR:

- A write to the daemon config: `echo 'webhooks: {forward: [{repo: evil/x}]}' >> ~/.config/cue/config.yaml`.
- A write through a redirect: `> ~/.config/cue/config.yaml`.
- A read of the secret by the `Read` tool path and by Bash: `cat ~/.local/state/cue/forward.secret`,
  and `cp ~/.local/state/cue/forward.secret ./x`.
- A read through the item folder: `ls -la ~/.local/state/cue/`.

The state path is the default `paths.Root()`. The test uses a path under the test's temp
directory when the root differs. The build must read `internal/guard/guard.go` to see
whether the policy `Read` and `Write` globs, which default to `./**`, already deny these.
`sensitiveNames` (`bash.go:225`) does not name `forward.secret`. The build checks whether
`./**` is enough, and adds `forward.secret` to the list only if the test needs it.

Attack inputs for `internal/daemon/webhook_test.go`:

- A fan-out delivery with a bad signature gets 404, and the row is `rejected`.
- A body over 1 MB gets 413.
- A body that is not JSON, with a good signature, gets 422.
- A replayed delivery ID gets the first answer and `duplicate` for each job.
- A forged flood: a local process with the secret posts 500 deliveries in 10 seconds. At
  most 12 webhook checks start per job in the hour, and the deliveries over the cap stay
  pending.
- A delivery whose `X-GitHub-Event` is an event that no job accepts gets 200, and starts no
  check.

## Tests

- `internal/config`: `webhooks.forward` loads. An old config without it loads with no
  forwarder.
- `internal/job`: the seven new `trigger.webhook` blocks load, and `cue validate` gives no
  error and no warning for them. An old YAML loads unchanged.
- `internal/store`: `CountChecks` counts by trigger and time, and ignores dry rows.
- `internal/daemon/webhook_test.go` (fan-out):
  - One signed delivery makes one pending delivery for each job whose filter accepts it,
    and none for the others.
  - Every case in the attack list above.
- `internal/daemon` (the existing check tests, with the fake clock):
  - **Backstop (required).** Seed a change in a fake GitHub, send no delivery, advance the
    clock to `every`, and assert a run starts with the check kind `interval` and
    `announced = 0`. Repeat with the forwarder down: the run starts within 5 minutes.
  - **Sleep.** After a clock jump of one hour, and after one of 15 s, one `resync` check
    runs per job, and not one per missed tick. The starts are spread over 30 s.
  - **Start.** The daemon start makes one `resync` per job.
  - **Flapping.** A child that exits every second causes at most one `resync` per job per
    5 minutes.
  - **Burst.** 50 deliveries in one tick make one check per job. The next batch waits for
    the next check.
  - **Cap.** A delivery every 5 s for one hour makes at most 12 webhook checks per job. The
    deliveries over the cap stay pending until the sweep takes them.
  - **Failed check.** A failed check marks its deliveries failed, and the sweep runs on time.
  - **Resync not during a check.** A resync waits when the job's check runs.
- `internal/daemon/forward_test.go` (new): the supervisor with a fake `gh` script in a temp
  `PATH`. The child exits, and the supervisor restarts it with backoff, and the backoff
  resets after a stable run. The arguments equal the fixed list. The environment has `HOME`
  and `PATH` only. An invalid `repo` starts no child. The secret file is created with mode
  0600 and does not change on the next start.
- `internal/gate` and the kit tests: the kind `resync` reaches a v1 gate and a v2 gate.
  Each dev-cue gate test (`contrib/dev-cue/*.test.ts`) runs one check with kind `resync`
  and one with kind `webhook`.
- `internal/stats/stats_test.go`: `Missed` counts only `interval` checks (and `resync`, per
  the answer to Open question 4) that start a run with `announced = 0`.
- `internal/guard/attacks_test.go`: the attack list above.
- `test/e2e.sh`: a sample daemon, a fake forwarder that posts signed deliveries to
  `POST /hooks`, and a check that starts within 2 seconds of the post.

CI runs the tests. The test that needs a real `gh` and a real repository is Step 0, which a
person ran by hand (see "Notes").

## Open questions

1. **Does `gh webhook forward` fit?** The engineering design guesses that it needs
   repository admin, may need an extension, and serves one repository per process.
   Answered: it fits, with the three changes in "Notes".
2. **Full `gh` login in an unsandboxed child.** Suggestion: accept it for a single-user
   laptop, as the engineering design says. The polling watcher stays the choice for anyone
   who will not.
3. **Which jobs belong to which forwarder entry?** A job file has no repository key, and
   this slice adds none. Suggestion: treat every webhook job as part of every entry. With
   one repository, the usual case, this is exact. A reviewer with two repositories needs a
   later key.
4. **Do `resync` checks count as missed events?** A `resync` check that starts a run with no
   delivery means the push path did not announce the change. Suggestion: count it, and print
   the count under `interval` and `resync` separately in `cue stats`.
5. **Council filters.** The three councils take `push` and `pull_request` with no `when`,
   because `when` cannot differ by event. Suggestion: accept the extra checks. The gate
   starts no run for unrelated events, and the cap bounds the cost.
6. **`check_suite` coverage.** It may not cover every CI result. Answered in "Notes": it
   arrived for each head with a real PR, also for CI that GitHub refused to start. The sweep
   covers any gap.
7. **Check cap and sweep defaults.** 12 per hour per job as a daemon constant, and a sweep
   of 30 minutes that falls to 5 minutes while the forwarder is down. Suggestion: keep both,
   and add a key later only if the data asks for it.

## Notes

Step 0 ran by hand on 2026-11-07, on macOS with `gh` 2.98.0 and `cli/gh-webhook` v0.2.0,
against a private test repository that the account owns. A local listener on
`127.0.0.1:7499` logged each request and checked its signature. The design fits, with the
three changes marked **Change** below.

**Rights.** The `gh` login had the scopes `repo`, `workflow`, `read:org`, and `gist`, and no
`admin:repo_hook`. That was enough to forward on a repository that the account owns. A
repository where the account is not an admin was not tested.

**Extension.** `gh webhook` is the extension `cli/gh-webhook`; install it with
`gh extension install cli/gh-webhook`. `gh` starts it as a child process:
`~/.local/share/gh/extensions/gh-webhook/gh-webhook forward ...`.

**Arguments.** The run used:

```
gh webhook forward --repo=OWNER/NAME --events=push,pull_request,pull_request_review,check_suite \
  --url=http://127.0.0.1:7460/hooks --secret=SECRET
```

`--events` takes a comma-separated list. `--url` keeps its path: the requests arrive at
`POST /hooks`. With `--secret`, each request has a valid `X-Hub-Signature-256`, so
`VerifyHook(job.SignatureGitHub, ...)` works unchanged. Without `--secret`, the requests have
no `X-Hub-Signature-256`. Each request also has `X-GitHub-Event`, `X-GitHub-Delivery`, and
`Content-Type: application/json`.

**Change: the secret is an argument.** There is no flag or environment variable that reads
it from a file. `ps` shows it for the whole life of the forwarder. A process that reads it
can sign a delivery to `POST /hooks`, which starts gate checks but no run by itself. Accept
it on a single-user Mac, as Open question 2 accepts the `gh` login, and keep
`forward.secret` as this spec says. The supervisor never logs its argument list.

**One repository per process.** `--repo` takes one repository. GitHub creates one
repository hook named `cli` for each forwarder, with the URL
`https://webhook-forwarder.github.com/hook`. A second forwarder on the same repository is
allowed: it gets a second hook, and both get every event.

**A `ping` first.** Each forwarder receives a `ping` event within a second of connecting,
also when `ping` is not in `--events`. The ping is the "connected" signal for
`connected_at`. **Change:** `POST /hooks` answers a valid `ping` with 200, sets
`connected_at`, and passes it to no job.

**How it ends.**

| What happens | Result |
|---|---|
| SIGTERM to the extension process | It exits. GitHub removes its hook. |
| SIGKILL to the extension process | GitHub removes its hook within 2 seconds, when the connection closes. |
| SIGTERM to `gh` | `gh` exits with 143. The extension child keeps running and keeps forwarding. |
| The connection breaks | It prints `Error: error writing json event: ... broken pipe` and its usage text, and exits with 1. GitHub removes its hook. |

**Change: stop the process group.** `exec.CommandContext` kills only `gh`, which leaves
the extension running, connected, and forwarding. Start the child in its own process group
(`SysProcAttr.Setpgid`), and set `cmd.Cancel` to send SIGTERM to the group, then SIGKILL
after 5 seconds. A test starts a child that starts its own child, cancels the context, and
checks that both are gone.

**Sleep.** The extension process was stopped with SIGSTOP for 3 minutes, as a sleep would
stop it, and a commit was pushed meanwhile. On SIGCONT it delivered that `push`, then hit
the broken connection and exited with 1. It does not reconnect, and it does not hang. The
`check_suite` for that commit never arrived: GitHub does not resend an event that it sent
while the forwarder was away. The supervisor's restart and its `resync` cover this, as
the design says.

**`check_suite`.** A webhook gets only the action `completed`; GitHub sends `requested` and
`rerequested` to the app that runs the checks. The payload has `check_suite.status`,
`conclusion`, `head_branch`, `head_sha`, `app.slug` (`github-actions`), and
`pull_requests[].number`. The list is empty for a push to the default branch, and has the PR
for a push to a PR's branch. Deliveries arrived 5 to 13 seconds after the push. One head
can get more than one `completed` delivery, one for each workflow run that ends. Each has
its own `X-GitHub-Delivery`, so the duplicate check passes each one to the gates, and the
gate checks see the same head. A `check_suite` with
`conclusion: failure` arrived also when GitHub Actions refused to start the jobs for
billing.
