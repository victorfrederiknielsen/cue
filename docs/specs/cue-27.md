# CUE-27: Let a build run execute tests

This spec is slice 1 of 2. It adds the guard rule, the wrapper, and the sandbox changes.
No job uses the rule when this slice merges. Slice 2 (the build skill and `build.yaml`) is
written to `out/slices/2.md` and becomes the task CUE-27.2. The approved design is
`docs/specs/CUE-27/engineering.md`; this spec follows it.

## Problem

A build run cannot run tests. The guard refuses `go test`, `node`, and the scripts in
`test/`. The run can call only `gofmt`, `go build`, and `go vet`. GitHub CI is therefore the
test loop:

- 21 of 39 tasks needed at least one fix run after CI failed (31 fix runs). 9 needed a
  revision.
- A fix run starts a median of 3 minutes after the previous run (p90 17). The user waits for
  CI each round.
- Runs ruum8, rsw6f, and ra97r asked a person to make a file (`font.bin`, golden files).
- Build runs end with "I could not run any tests here".
- When GitHub billing blocked CI on 2026-11-07, the pipeline had no test loop.

A finding in the design: a build run can already execute code that it wrote. The build job
has `policy.spike` (`contrib/dev-cue/build.yaml:96-98`), and the guard checks only the
script's path, not its content (`internal/guard/spike.go:33-93`). A spike can also write the
job's shared Go build cache (`internal/harness/claude.go:288-290`). The next task's `go
build` and `go vet` read that cache. This slice closes that gap.

## Goal

When this slice is done:

- A job file accepts `policy.test`, a list of `go test` command prefixes.
- With that rule, a run can type one prefix, optionally followed by package patterns. The
  guard rewrites the call to `cue exec --test`, and the call runs in the sandbox with a time
  limit, a process-tree stop, and a log cap.
- Every flag and form that runs other code is refused, and each refusal has a test.
- A job with `policy.spike` or `policy.test` uses a per-item Go cache, and its sandbox cannot
  write the shared cache.
- The tests that fail only because of the sandbox skip when `CUE_TEST_SANDBOX` is set. CI
  never sets it, so CI runs every test.
- `go test ./...` of this checkout passes in a run's sandbox on macOS.

## Not in scope

- Slice 2: `build.yaml`, `skills/build/SKILL.md`, `contrib/dev-cue/SUMMARY.md`,
  `contrib/dev-cue/README.md`, the gate's `CUE_TEST_SANDBOX` check, and the skill tests.
- `go run` and `node --test`. Neither gets a rule. `node --test` already runs inside `go test
  ./internal/gate` (`internal/gate/contrib_test.go:27,103`). The one generator in CI, the font
  atlas, needs the network (`test/ci.sh:31-32`).
- Scripts in `test/`, `-race`, and golden-file updates (`-args -update`). They stay refused.
- A second check in the gate. CI stays the second check; the gate does not run the tests.
- Any change to CI or to `.github/workflows/`.

## Design

### internal/job

- Add `Test *TestRule` to `Policy`, next to `Spike` (`internal/job/job.go:120-131`). Fields:
  `Commands []string`, `Timeout Duration` (default 8m), `Max int` (default 4).
- Add one exported value, `TestFlags`, the allow-list of flags: `-count=<n>` and `-timeout
  <d>`. `ValidatePolicy`, `CheckTestCall`, and the wrapper all read it, so they cannot drift.
- `ValidatePolicy` (`internal/job/policy.go:225-297`) checks the rule as it checks
  `policy.spike` (`policy.go:281-291`), and also:
  - Each entry starts with `go test`. Its other words are flags from `TestFlags`. Any other
    flag is a validation error. This refuses `-exec`, `-toolexec`, `-overlay`, `-modfile`,
    `-o`, `-c`, `-args`, `-vet`, `-vettool`, `-outputdir`, `-json`, `-race`, `-p`, `-run`,
    `-cover*`, and the `*profile` and `-trace` flags.
  - An entry holds no package pattern. The run adds those.
  - A job with `policy.test` has `limit.max_items: 1`, so the per-item cache is the run's
    cache. The build job has it (`build.yaml:104`).
  - `spike.max × spike.timeout + test.max × test.timeout` fits in `limit.timeout`.
  - `timeout` is at most `MaxSpikeTimeout` (`job.go:136`), the Bash tool's call limit.
- Add `CheckTestCall(words, prefixes []string) string`. It returns "" when the words are one
  prefix, word for word, followed by zero or more package patterns. The package rule is the
  rule of `CheckGoArgs` (`policy.go:173-188`): `.` or `./…`, with no `..` and no flag. Move
  that loop into one helper that both functions call.
- `go test` stays refused in `policy.commands` (`policy.go:148,157`). `go run`, `node`, and
  every script in `test/` stay refused.
- Add the `test` key to the JSON schema (see `TestSchemaHasSpike`,
  `internal/job/job_test.go:129`).

### internal/guard

- In `internal/guard/bash.go:64-73`, before the `RefusedGo` check, send a call whose first
  two words are `go test` to a new `decideTest` in `internal/guard/test.go`. It follows
  `decideSpike` (`internal/guard/spike.go:33-93`):
  - refuse when the job has no `policy.test`;
  - refuse unless the call is one segment with no redirect, no env prefix, and no background
    `&`;
  - refuse unless `CheckTestCall` passes;
  - refuse unless the working folder (`ctx.Cwd`, canonical) is inside the `out` folder of an
    item of the run;
  - refuse when the run has used `max` test calls (count the `out/tests/<n>/pid` files, as
    `countSpikes` does at `spike.go:98-115`);
  - otherwise allow, and rewrite the call to `cue exec --test <timeout> -- <words>`. Set the
    Bash call limit as for a spike (`spike.go:82-91`).
- The guard keeps refusing a `cue exec --test` that the model types, as it does for `--spike`
  (`attacks_test.go:665`).

### internal/cli

- Add `--test` next to `--spike` in `internal/cli/inrun.go:155-179`.
- Split `execSpike` (`internal/cli/spike.go:39-192`) into the spike checks and one shared
  function that runs an argv with the limits: own process group, time limit, folder size
  limit, `stopTree`, `cleanStaleSpikes`, the pid file, and the 1 MB log cap. The spike path
  calls it with `/bin/sh <script>` (line 94). The test path calls it with the go argv.
- `execTest` checks the argv again with the package rule and `job.TestFlags`. It does not
  read the job file. It takes the next free `out/tests/<n>/` folder of the item that holds the
  working folder, and runs `go` in the working folder.
- `cleanStaleSpikes` (`internal/cli/spike.go:295-331`) reads only `out/spikes/*`, and at line
  322 it stops a child only when the child is `sh`, `bash`, or `dash`. The shared runner takes
  the folder (`spikes` or `tests`) and the expected command name (`go` for a test) as
  parameters, so the next call stops a `go test` tree that a dead wrapper left.
- The size check (`spike.go:153`) counts the call folder. For a test it also counts
  `<item>/out/gocache`, with a cap of 1 GB on the cache. Spike 1 measured 255 MB.
- The environment of the child is fixed. It is not the run's environment:
  - `HOME=out/tests/<n>/home`, `TMPDIR=out/tests/<n>/tmp`, `PATH` from the wrapper;
  - `GOCACHE=<item>/out/gocache`, `GOTMPDIR=<item>/out/gocache/tmp`;
  - `GOMODCACHE`, read only. `execTest` runs `go env GOMODCACHE` in the run's environment
    before it replaces `HOME`, and passes the value to the child. Spike 1 shows that `go`
    finds no module without it;
  - `CGO_ENABLED=0`, `GOFLAGS=-mod=readonly`, `GOPROXY=off`, `GOTOOLCHAIN=auto`, as `GoEnv`
    sets them (`internal/harness/harness.go:167-170`);
  - `GOENV=off` and `GOWORK=off`, so a go.env file or a `go.work` file in the checkout cannot
    add a refused flag;
  - `CUE_TEST_SANDBOX=1`;
  - no `CUE_REPORT_SOCKET`, as the spike wrapper drops it (`internal/cli/spike.go:96`).
- Do not use `GOTOOLCHAIN=local`. Spike 2 shows that the host's `go` can be older than the
  toolchain that `go.mod` names (1.22.1 against 1.26). With `auto` and `GOPROXY=off`, `go`
  uses only a toolchain that the read-only module cache has.
- For a test call, print the **last** 200 lines of the log, not the first, because `go test`
  prints the failures at the end. Then print `exit status: <n>` and the duration.

### internal/harness

- At `internal/harness/claude.go:303`, change the condition that adds the spike's sandbox
  rules (credentials hidden, state denied, `.env` files denied) from `pol.Spike != nil` to
  `pol.Spike != nil || pol.Test != nil`.
- When the policy has `policy.spike` or `policy.test` and uses Go, `GoEnv`
  (`harness.go:167-170`) sets `GOCACHE` to `<item>/out/gocache`. The sandbox write list
  (`claude.go:288-290`) no longer holds the shared `GoCache` for that job. A job without
  spikes and tests keeps the shared cache. The item folder is deleted after the run
  (`internal/daemon/hooks.go:262-282`), so the cache disk use is temporary. The folder
  `gocache/<job>` stays on disk unused.

### Tests that skip in the sandbox

Spike 1 ran `go test ./...` of this checkout in a run's sandbox on macOS. Four packages fail
only because of the sandbox. Change the tests, not the guard:

| Test | Why it fails in the sandbox | Change |
|---|---|---|
| `internal/cli` lifecycle tests (8, such as `TestLifecycleVerbExitCodeAndJSON`) | They listen on a Unix socket. The sandbox refuses `bind`. | Skip when `CUE_TEST_SANDBOX` is set. |
| `internal/proc` `TestSelf`, `TestStableIdentity` | The sandbox refuses the `kern.boottime` sysctl (`internal/proc/proc_darwin.go:113`). | Skip when `CUE_TEST_SANDBOX` is set. |
| `contrib/dev-cue/app-token.test.ts` (11 tests), run by `internal/gate` | They listen on 127.0.0.1. The sandbox refuses it. | Skip when `process.env.CUE_TEST_SANDBOX` is set. |
| `contrib/dev-listen/listen.test.ts:284` | It asserts that a path has no `items`. The run's checkout is under `~/.local/state/cue/items/`. | Compare with the test's own temp folder. |

Each skip prints its reason. The Linux list is not known (open question 1).

### docs/design.md

- The guard text that refuses `go test` "even when a policy lists them" (`:1157-1162`) and the
  spikes section (`:1168`) describe `policy.test`.
- The sandbox paragraph for "a job with `policy.spike`" (`:1187-1194`) names both rules and the
  per-item cache.
- The Linux-only gaps section (`:2063-2089`) says that test code gets the same Unix socket
  reach as a spike, and that spike 4 measures it.
- The build capture paragraph (`:1798-1800`) changes in slice 2, not here.

## Security

This slice changes the guard, the policy, and the sandbox.

**What is newly allowed.** A run in a job with `policy.test` can type `go test` with a named
prefix. Test code is code that the model wrote, and it runs in the run's sandbox. It can do
nothing that a spike cannot do today. The difference is the count (4 calls of 8m instead of 1
of 5m) and that a test call needs no script file.

**What the sandbox refuses (macOS, spike 3).** Test code cannot bind a socket, listen on TCP,
connect out, read `kern.boottime`, or write outside `out/`. On Linux, the sandbox allows all
Unix sockets (`internal/harness/claude_linux.go:27-30`) and hides the known ones with
`denyRead`. A socket that appears after the run starts is not hidden. This gap exists for
spikes today. Spike 4 measures Linux, and a person gives the result before slice 2.

**What is closed.** A job with `policy.spike` or `policy.test` no longer writes the shared Go
cache. One task can no longer change what the next task compiles.

**Decisions.**

- The report socket is not a new reach. Test code can find `report.sock` and send a `cue
  report`, but the model can already send any report. CI catches a false `done`.
- Hostile task or PR text can ask for a hostile test. That test runs in the sandbox with no
  network, no credential, and no write outside `out/`. The skill treats test output as data.
- The skip variable `CUE_TEST_SANDBOX` could hide a failing test from CI. Slice 2 adds the
  gate check that refuses a new use of it. Until slice 2, no job runs tests, so no run can
  use it.

**Attack inputs** for `internal/guard/attacks_test.go`, in a new `TestTestAttacks` next to
`TestSpikeAttacks` (line 650), with a job whose prefix is `go test -count=1 -timeout 7m`.
Each is refused:

- flags after the prefix: `-exec x`, `-toolexec=x`, `-overlay o.json`, `-modfile m`, `-o ~/x`,
  `-c`, `-args -update`, `-vettool x`, `-coverprofile ~/.zshrc`, `-json`, `-run x`, `-race`;
- package patterns: `../..`, `/etc`, `./../x`, `~/x`, `std`, `all`;
- shell forms: `… ./... ; ls`, `… ./... > internal/x`, `… ./... &`,
  `GOFLAGS=-toolexec=x go test …`, `env GOFLAGS=-toolexec=x go test …`,
  `cd /tmp && go test …`;
- a prefix that differs by one word or by order (`go test -timeout 7m -count=1 ./...`);
- `cue exec --test 8m -- go test ./...`, typed by the model;
- a valid call in a job without `policy.test`;
- the fifth call when `max` is 4;
- a valid call whose working folder is outside every item's `out/`.

Allowed forms that must pass: the prefix alone, the prefix with `./...`, and the prefix with
two packages.

## Tests

- `internal/job`: `TestTestPolicy` (defaults, limits, the time sum), one case per refused
  flag in `policy.test.commands`, a JSON round trip, the schema key.
- `internal/guard`: `TestTestAttacks` (above), the allowed forms, and the count across a new
  `Context` (as `TestSpikeCountSurvivesANewContext`, `guard_test.go:65`).
- `internal/cli`: copies of the spike wrapper tests (`internal/cli/spike_test.go:61-268`) for
  `--test`: the exact environment, the tail print, the tree stop, the log cap, a forged argv.
  Also: a stale `go test` tree that a dead wrapper left is stopped by the next call; the child
  gets the `GOMODCACHE` of the run; a cache past 1 GB stops the call; a hung test stops at the
  limit.
- `internal/harness`: a job with only `policy.test` gets the spike's sandbox rules; a job with
  `policy.spike` or `policy.test` gets `GOCACHE=<item>/out/gocache` and no write to the shared
  cache; a job with neither keeps the shared cache.
- `internal/guard/spike_jobs_test.go` and `internal/job/contrib_test.go:123`: they keep
  passing. No job file changes in this slice.
- The skips: each changed test skips with `CUE_TEST_SANDBOX=1` and runs without it.
- Run `test/ci.sh` on macOS and on Linux. The Linux-only gaps are listed in `docs/design.md`.

## Open questions

1. **Spike 4 on Linux** is not answered. A test that fails on Linux only joins the skip table.
   A socket that test code can reach outside the run blocks slice 2. Suggestion: the reviewer
   of the slice 2 PR gives the result (see slice 2).
2. **Golden files.** Runs ra97r and rsw6f needed a golden file. The flag allow-list has no
   `-args`. Suggestion: out of scope. A later task may add a second, named prefix with its own
   flag tests if the data shows the need.
3. **`TestShots`.** Moving it from its spike to `policy.test` would drop the spike from the
   build job. Suggestion: decide from the fix-run count in slice 2.
