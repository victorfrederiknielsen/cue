# CUE-11 Engineering design: a merge starts the next stage

## 1. Summary

- **User story.** I merge a PR, and the next stage starts within seconds. I set this up once, and I do not watch it. When my laptop sleeps or the link drops, nothing is lost, and `cue` shows me why a check ran.
- **Finding about today's code.** cue already has a push path. A `trigger.webhook` job with a gate takes signed deliveries, stores them as pending, and runs its check at once with the kind `webhook` (`internal/daemon/webhook.go:70-213`, `daemon.go:311-312`, `:375`). No dev-cue job uses it, and nothing feeds it.
- **Other findings.** `gate_checks` stores no trigger kind, no duration, and no time of change (`internal/store/store.go:57`, `:469`), so nothing measures polling today. Seven dev-cue jobs poll, not six: `triage` and `spec-draft` every 2m; the three councils, `build`, and `review` every 5m.
- **Design.** Push first. The daemon supervises `gh webhook forward` and posts to one new fan-out route, which gives each delivery to every job that accepts it. The jobs use the existing `trigger.webhook` filters. The sweep (`every`, 30 minutes) stays as the backstop, and a resync check runs after a sleep, a daemon start, or a forwarder restart. A poller is a later slice, for people who cannot create a webhook.
- **Measurement first.** Slice 1 adds trigger kind, start time, duration, and change time to `gate_checks`.
- **Unverified.** Every statement about `gh webhook forward` (flags, rights, reconnect) is a guess until the spec checks it (Open questions 1 and 2).

## 2. Design

### `internal/job` (no change to the job format)

- A dev-cue job adds `trigger.webhook` with `signature: github`, `secret: github-hook`, and filters. This is the existing syntax (`job.go:69`, `docs/design.md:460-477`). Example for `build`:
  `webhook: {secret: github-hook, signature: github, events: [push, pull_request, pull_request_review, check_suite], when: {}}` and `every: 30m`.
- The filter per job: `triage` and `spec-draft` take `push` with `ref: [refs/heads/main]`. The three councils take `push` on `main` and `pull_request`. `build` and `review` take `pull_request`, `pull_request_review`, and `check_suite`.
- Gates already handle `trigger.events`. They must treat `trigger.kind: webhook` as "run the normal listing now". They do not read the payload as truth: the gate lists the open work as it does today (`docs/design.md:528`).

### `internal/daemon`

- **Fan-out route.** Add `POST /hooks` next to `POST /hooks/{job}` (`webhook.go:73`). It reads the body once under `MaxHookBody`, verifies the signature once with the forwarder secret (below, `VerifyHook`, `webhook.go:138`), then calls `Deliver` (`webhook.go:185`) for each job with `trigger.webhook` whose `events` and `when` filters accept it. A bad signature gets the same 404 as every other refusal. The job secrets stay in use only for `POST /hooks/{job}`.
- **Forwarder supervisor.** New file `forward.go`. For each entry in the daemon config `webhooks.forward` (`repo`, `events`), it starts `gh webhook forward` with a fixed argument list, no shell, a minimal environment (`HOME`, `PATH`), and the loopback listener as target. It restarts the child with backoff (1 s, doubling to 5 min; reset after 60 s of uptime). It keeps `connected_at` and `last_delivery_at` in memory for `cue webhook forward status`.
- **Forwarder secret.** cue makes a random secret for the forwarder and keeps it in a 0600 file in the cue state directory. It is not a job secret. A local user who reads the `ps` line can forge a delivery for the fan-out route only, and a forged delivery can only cause checks, which the cap bounds.
- **Resync.** The main loop ticks each second (`daemon.go:133`). A gap of over 10 s between ticks means the machine slept. A resync also runs at daemon start and when a forwarder child (re)starts. It makes the check of every webhook job with a gate due, with the kind `resync` and a random delay of 0 to 30 s per job, so that seven gates do not hit GitHub together. `schedule` (`daemon.go:350-376`) runs it without moving `NextCheck`. A job gets at most one resync per 5 minutes.
- **Forwarder down.** While a forwarder child is not running, the daemon treats `every` as `min(every, 5m)` for the jobs of its repository. The daemon logs `forwarder down` and `cue webhook forward status` shows it. A forwarder that is up but silent for 30 minutes is flagged in the same places. The daemon cannot tell silence from a quiet repository, so it takes no other action.
- **Missed-event counter.** A sweep (`interval`) check that starts a run for work that no delivery announced logs that fact in `gate_checks` (see below). This measures the miss rate of the push path.
- **Check cap.** `hooked` in `dueGate` (`daemon.go:312`) makes a job due while any delivery is pending, with no limit, so the cap needs a change there. The cap is a daemon constant of 12 webhook checks per job per hour (the most that `every: 5m` gives today). `dueGate` counts the job's `gate_checks` rows with `trigger = 'webhook'` in the last hour. Over the cap, the job is not due from deliveries; they stay pending, and the next sweep takes them. During a burst the delay can reach the sweep time (30 minutes, or 5 minutes when the forwarder is down); the 1 to 3 second claim holds below the cap. There is no job key for the cap, so no job file needs the new daemon. The resync limit above is a second, separate rule: it limits resync checks only.
- **Kill switch.** `webhooks.forward` absent means no forwarder. Every job then runs on its sweep.

### `internal/gate` and `kit`

- No new trigger kind for push. `webhook` exists. Add `"resync"` to the documented kinds, and to the `Trigger` type at `internal/gate/kit/gate.ts:175`. A gate that ignores the kind works as before. The `Trigger` type already has `events`; the spec checks how each dev-cue gate uses it.

### `internal/store` and `internal/stats`

- Add `trigger TEXT NOT NULL DEFAULT ''`, `started_at`, `duration_ms`, and `change_at` (all `INTEGER NOT NULL DEFAULT 0`) to the list at `store.go:186`. Extend `GateCheck`, `LogCheck` (`store.go:469`), and the `SELECT` in `checks` (`store.go:485`).
- `runCheck` (`runs.go:78`) fills them. For a `webhook` check, `change_at` is the receipt time of the oldest delivery in the check (`deliveries` already has a time). It is the time cue got the event, not the time of the merge. For an `interval` or `resync` check that starts a run, `change_at` is the start time of the previous check: an upper bound for the delay, so the cost of a missed event is measured too. A check that starts nothing keeps 0. The payload's own event time is a later refinement.
- Add `announced INTEGER NOT NULL DEFAULT 0` to `gate_checks`: 1 when the check had at least one delivery. A run started by a check with `announced = 0` and kind `interval` is a miss of the push path.
- `cue stats` shows per job: checks by kind, the quiet share, the median duration, and the median time from `change_at` to `started_at`.

### `contrib/dev-cue`

- Each job gets the `trigger.webhook` block above and `every: 30m`. `README.md` gets the setup steps. The jobs keep their gates unchanged.

## 3. Data and state

- **Job files.** The job format does not change: no new job key (`job.go:210` rejects unknown keys, so this matters). A file without `trigger.webhook` loads and runs as before. The only new files are the forwarder secret and the config key below.
- **Store.** `addColumns` (`store.go:244`) adds the columns at the next start. Old rows hold `''` and `0`. No manual step.
- **Config.** `webhooks.forward` is a new optional key in `internal/config/config.go:37`. The config loader has no `KnownFields` call, so an old daemon most likely ignores the key (a guess; the spec tests it). Upgrade the daemon first in any case.
- **State in memory.** Forwarder status only. Pending deliveries are in SQLite already, so a restart loses none that cue took. Deliveries sent while cue was down are lost; the resync and the sweep find the change.

## 4. Security

- **New in the daemon.** It runs one child process with the user's `gh` login and receives HTTP on loopback. The child argument list is fixed. `repo` matches `^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`, and `events` come from an allow-list. No value from a delivery reaches an argument.
- **The secret.** `gh webhook forward --secret` puts the secret in argv, which other local users can read with `ps`. The forwarder secret is therefore separate from every job secret, random, and kept in a 0600 file. A reader of `ps` can forge only deliveries for the fan-out route, and the cap bounds the effect.
- **Rights.** The webhook needs repository admin (a guess; check). The child holds the user's full `gh` login, and the daemon has no sandbox. This is a wider right than the poller's read-only token. The spec checks which scopes `gh webhook forward` needs; use a smaller right if one exists.
- **Payload.** A payload is untrusted input. The gate reads it only as a hint and lists the work itself. cue never renders it into an argument or a prompt (`docs/design.md:526`).
- **Storm.** A flood of valid events is limited by the 1 MB body cap, `limit.max_queue` (429), the check cap, and `d.gating`.
- **Attack inputs.** Add to `internal/guard/attacks_test.go`: a run writing to the daemon config, and a run reading the forwarder secret file. Add to `webhook_test.go`: a fan-out delivery with a bad signature (same 404 as any refusal), a body over 1 MB, a non-JSON body, a replayed delivery ID, and a forged flood from a local process that stays under the cap.

## 5. Tests

- `internal/job`: an old YAML loads; the example `trigger.webhook` blocks for the seven jobs load and `cue validate` accepts them. No new key, so no new validation.
- `internal/store`: open a database with the old `gate_checks`, run `addColumns`, call `LogCheck`, and read the new fields.
- `internal/daemon`:
  - **Fan-out:** one signed delivery makes one pending delivery for each job whose filter accepts it, and none for the others. A bad signature makes none.
  - **Backstop (required):** seed a change in a fake GitHub, send no delivery, advance the fake clock to `every`, and assert that a run starts with the check kind `interval` and `announced = 0`. Repeat with the forwarder down: the run starts within 5 minutes.
  - **Sleep:** after a clock jump of one hour, and after one of 15 s, one resync check runs per job, not one per missed tick, spread over 30 s.
  - **Start:** the daemon start makes one resync per job.
  - **Flapping:** a child that exits every second causes at most one resync per job per 5 minutes.
  - **Burst:** 50 deliveries in one tick make one check per job; the next check waits for the next batch.
  - **Cap:** a delivery every 5 s for one hour makes at most 12 webhook checks per job, and the deliveries over the cap stay pending until the sweep.
  - **Supervisor:** a child that exits restarts with backoff, which resets after a stable run; the arguments are the fixed list. Use a fake `gh` script.
  - **Failed check:** a failed check marks its deliveries failed, and the sweep runs on time (`docs/design.md:496`).
- `internal/gate`: the kind `resync` reaches the gate.
- `test/e2e.sh`: a sample daemon, a fake forwarder that posts signed deliveries, and a check that starts within 2 seconds of the post.

## 6. Rollout

- Slice 1 changes only the store and `runCheck`. Slice 2 adds the route, the supervisor, the resync, and the `dev-cue` job files. Reinstalling the daemon is the user's decision (`AGENTS.md`).
- **What breaks.** A new job file loads on an old daemon (it uses the existing `webhook` key and no new key), but nothing feeds it, so it runs on its 30-minute sweep. That is slower than today. Order for the user: upgrade the daemon, add `webhooks.forward`, then copy the new job files.
- **Setup steps** (in `contrib/dev-cue/README.md`): create the secret in the keychain, add `webhooks: {listen: 127.0.0.1:7460, forward: [...]}` to the config, restart the daemon, run `cue webhook forward status`.
- **Docs**, in the same PR as slice 2: `docs/design.md` ("Triggers and webhooks": the fan-out route, the forwarder, the resync; and the v2 `trigger.watch` entry, to say that file paths are separate), `README.md`, `AGENTS.md`, `contrib/dev-cue/README.md`.
- **Cost.** After the change: 7 × 48 = 336 sweep checks a day, against 2,880 today, plus one check per batch of events. cue makes no GitHub API call for the watch itself, but each check runs the gate's own listing. Worst case per hour: 7 jobs × 12 webhook checks + 14 sweep checks = 98 checks, plus resyncs. The calls per gate check are not counted yet; the spec counts them for the seven gates. If a check makes up to 20 calls, the worst case is about 2,000 calls per hour, under the 5,000 limit (a guess until counted). `cue stats` shows checks per hour per job, so the operator sees the budget in use.
- **Latency.** The delay in cue is under 1 second (the loop ticks each second, and `poke` wakes it, `daemon.go:159`). The goal of 20 seconds holds; `change_at` measures it.

## 7. Alternatives

- **Polling watcher (the first draft of this design).** One goroutine, one ETag call per (repo, source) every 15 s, a read-only token, and a `watch` kind with `trigger.changes`. It works for people who cannot create a webhook, but it adds a token to an unsandboxed daemon, a new job key, a rate-limit budget (about 480 calls an hour), and a mean delay of 7.5 s. Kept as slice 3, built only if Open question 1 shows that the forwarder does not fit. The design is in the history of this PR.
- **`git ls-remote`.** Rejected: it needs a credential in the daemon's git, and PR events need the REST API anyway.
- **A GitHub App webhook with a tunnel such as cloudflared.** Left to the user. The fan-out route works with it unchanged.
- **A GitHub Actions workflow that calls cue.** Rejected: a laptop has no public address.
- **Self-triggers (`trigger.after`).** cue could make `review` due when its own gate pushes a PR. It needs no network but covers only stages that cue itself ends, not a human merge. Left for later (Open question 5).
- **One forwarder per job.** Rejected: seven processes for one repository.

## 8. Slices

1. **Measurement.** The columns, `runCheck` fills them, the check log and `cue stats` show them, the migration test. It gives the baseline.
2. **Push.** The fan-out route, the supervisor, the resync, the check cap, the `dev-cue` job files, the status command, the docs.
3. **Later, only on need.** The polling watcher, or `trigger.after`.

## 9. Open questions

1. **Does `gh webhook forward` fit?** Needs repository admin; may need the `cli/gh-webhook` extension; one forwarder per repository; reconnect behavior after a sleep is not known. Suggestion: the spec runs it once and records the facts. If it fails, slice 3 becomes the polling watcher.
2. **Full `gh` login in an unsandboxed child.** The reviewer decides whether this is acceptable against the poller's read-only token. Suggestion: accept it for a single-user laptop; the poller stays the choice for anyone who will not.
3. **Fan-out secret.** Decided in the draft: one cue-made secret for the forwarder, not the job secrets. The reviewer may prefer per-job secrets; that needs a forwarder per job.
4. **Event list.** A `check_suite` event may not cover every CI result. Suggestion: the spec tests with a real PR; the sweep covers the gap.
5. **`trigger.after`.** Suggestion: leave for a later task unless the baseline shows lag after cue's own PRs.
6. **Check cap default.** A daemon constant of 12 per hour per job, with no job key. Suggestion: keep it, and add a key later if data asks for it.
7. **Sweep default.** 30 minutes, falling to 5 minutes while a forwarder is down (decided in the draft, after the operator's review).
