# CUE-27 engineering design: let a build run execute tests

## Summary

**Finding about today's code.** A build run can already execute code that the model wrote.
`contrib/dev-cue/build.yaml:96-98` gives the build job `policy.spike` (1 script of 5
minutes), and the guard checks only the script's path, not its content
(`internal/guard/spike.go:33-93`). So test code reaches nothing that a spike cannot reach
today. Also, a spike in a build run can write the job's shared Go build cache
(`internal/harness/claude.go:288-290`), which the next task's `go build` and `go vet`
read. This design closes that gap: a job with `policy.spike` or `policy.test` gets a
per-item cache for every Go command, and the sandbox no longer lets the run write the
shared cache.

The design adds `policy.test`: a list of `go test` command prefixes in the job file. The
run types one prefix, optionally followed by package patterns, and the guard rewrites the
call to `cue exec --test`, a wrapper that shares the spike wrapper's limits, process tree
stop, and log cap. The wrapper sets the Go environment of a run, a per-item build cache,
and `CUE_TEST_SANDBOX=1`, so that the few tests that need a socket or a sysctl skip
themselves. The build skill runs the tests before it reports done and names them in the
outcome. CI stays the second check: the gate does not run the tests again.

## Design

### internal/job

- Add `Test *TestRule` to `Policy`, next to `Spike` (`internal/job/job.go:120-131`):
  `Commands []string`, `Timeout Duration` (default 8m), `Max int` (default 4).
- `ValidatePolicy` (`internal/job/policy.go:225-297`) checks the rule as it checks
  `policy.spike` (`policy.go:281-291`), and also:
  - Each entry starts with `go test`. Its other words are flags from one allow-list:
    `-count=<n>` and `-timeout <d>`, the two flags that the build job uses. Every other
    flag is a validation error. This refuses `-exec`, `-toolexec`, `-overlay`, `-modfile`,
    `-o`, `-c`, `-args`, `-vet`, `-vettool`, `-outputdir`, `-json`, `-race`, `-p`,
    `-run`, `-cover*`, and the `*profile` and `-trace` flags. A later task adds a flag,
    with its refusal and allow tests, when a job needs it.
  - The allow-list is one exported value in `internal/job`, such as `TestFlags`.
    `ValidatePolicy`, `CheckTestCall`, and the wrapper (`execTest`) all read it, so they
    cannot drift apart.
  - A job with `policy.test` has `limit.max_items: 1`, so that the per-item cache below is
    the run's cache. The build job has it (`build.yaml:104`).
  - An entry holds no package pattern: the run adds those.
  - `spike.max × spike.timeout + test.max × test.timeout` fits in `limit.timeout`.
  - `timeout` is at most `MaxSpikeTimeout` (`job.go:136`), because the Bash tool's call
    limit is the same.
- Add `CheckTestCall(words, prefixes []string) string`. It returns "" when the words are
  one prefix, word for word, followed by zero or more package patterns. The package rule is
  the rule of `CheckGoArgs` (`policy.go:173-188`): `.` or `./…`, with no `..` and no flag.
  Factor that loop into one helper that both functions call.
- `go test` stays refused in `policy.commands` (`policy.go:148,157`). `go run`, `node`,
  and every script in `test/` stay refused.

### internal/guard

- In `internal/guard/bash.go:64-73`, before the `RefusedGo` check, a call whose first two
  words are `go test` goes to a new `decideTest` in `internal/guard/test.go`. It follows
  `decideSpike` (`internal/guard/spike.go:33-93`):
  - refuse when the job has no `policy.test`;
  - refuse unless the call is one segment with no redirect, no env prefix, and no
    background `&`;
  - refuse unless `CheckTestCall` passes;
  - refuse unless the working folder (`ctx.Cwd`, canonical) is inside the `out` folder of
    an item of the run;
  - refuse when the run has used `max` test calls (a count of `out/tests/<n>/pid` files,
    as `countSpikes` does at `spike.go:98-115`);
  - allow, and rewrite to `cue exec --test <timeout> -- <words>`, with the Bash call limit
    set as for a spike (`spike.go:82-91`).
- The guard keeps refusing a `cue exec --test` that the model types, as it does for
  `--spike` (`attacks_test.go:665`).

### internal/cli

- Add `--test` next to `--spike` in `internal/cli/inrun.go:155-179`.
- Split `execSpike` (`internal/cli/spike.go:39-192`) into the checks of the spike and one
  shared function that runs an argv with the limits: own process group, the time limit,
  the folder size limit, `stopTree`, `cleanStaleSpikes`, the pid file, and the 1 MB log
  cap. The spike path calls it with `/bin/sh <script>` (line 94). The test path calls it
  with the go argv.
- `execTest` checks the argv again with the package rule and `job.TestFlags` (it does not
  read the job file), takes the next free `out/tests/<n>/` folder of the item that holds
  the working folder, and runs `go` in the working folder.
- `cleanStaleSpikes` (`internal/cli/spike.go:295-331`) reads only `out/spikes/*`, and at
  line 322 it stops a child only when the child is `sh`, `bash`, or `dash`. The shared
  runner takes the folder (`spikes` or `tests`) and the expected command name (`go` for a
  test) as parameters, so that a `go test` tree that a dead wrapper left is stopped.
- The size check (`spike.go:153`) counts the call folder and, for a test, also
  `<item>/out/gocache`, with a cap of 1 GB on the cache. Spike 1 measured 255 MB. The cache
  stays on disk until the item folder is deleted (`internal/daemon/hooks.go:262-282`).
- The environment is fixed. It is not the run's environment:
  - `HOME=out/tests/<n>/home`, `TMPDIR=out/tests/<n>/tmp`, `PATH` from the wrapper;
  - `GOCACHE=<item>/out/gocache`, `GOTMPDIR=<item>/out/gocache/tmp` (a per-item cache, see
    "Data and state");
  - `GOMODCACHE`, read only. No code in `internal/` passes it today. `execTest` runs
    `go env GOMODCACHE` in the run's environment before it replaces `HOME`, and passes the
    value to the child. Spike 1 shows that `go` finds no module without it, because `HOME`
    changes;
  - `CGO_ENABLED=0`, `GOFLAGS=-mod=readonly`, `GOPROXY=off`, `GOTOOLCHAIN=auto`, as
    `GoEnv` sets them (`internal/harness/harness.go:167-170`);
  - `GOENV=off` and `GOWORK=off`, so that a go.env file or a `go.work` file in the checkout
    cannot add the refused flags;
  - `CUE_TEST_SANDBOX=1`.
- `GOTOOLCHAIN=local` is not used: spike 2 shows that the `go` on the host's `PATH` can be
  older than the toolchain that `go.mod` names (1.22.1 against 1.26). With `auto` and
  `GOPROXY=off`, `go` uses only a toolchain that the read-only module cache has.
- For a test call, the wrapper prints the **last** 200 lines of the log, not the first,
  because `go test` prints the failures and the `FAIL` lines at the end. Then it prints
  `exit status: <n>` and the duration.

### internal/harness

- `internal/harness/claude.go:303` adds the spike's sandbox rules (credentials hidden,
  state denied, `.env` files denied) when `pol.Spike != nil`. Change the condition to
  `pol.Spike != nil || pol.Test != nil`, so that a job with only `policy.test` gets the
  same sandbox.
- When the policy has `policy.spike` or `policy.test` and uses Go, `GoEnv`
  (`internal/harness/harness.go:167-170`) sets `GOCACHE` to `<item>/out/gocache`, and the
  sandbox's write list (`claude.go:288-290`) no longer holds the shared `GoCache`. Then no
  code of one task can change what the next task compiles. A job without spikes and tests
  keeps the shared cache.

### Tests that skip in the sandbox

Spike 1 ran `go test ./...` of this checkout in a run's sandbox on macOS. Four packages
fail only because of the sandbox. The fix is in the tests, not in the guard:

| Test | Why it fails in the sandbox | Change |
|---|---|---|
| `internal/cli` lifecycle tests (8, such as `TestLifecycleVerbExitCodeAndJSON`) | They listen on a Unix socket. The sandbox refuses `bind`, and the path in `TMPDIR` is also longer than 104 bytes. | Skip when `CUE_TEST_SANDBOX` is set. |
| `internal/proc` `TestSelf`, `TestStableIdentity` | The sandbox refuses the `kern.boottime` sysctl (`internal/proc/proc_darwin.go:113`). | Skip when `CUE_TEST_SANDBOX` is set. |
| `contrib/dev-cue/app-token.test.ts` (11 tests), through `internal/gate` | They listen on 127.0.0.1. The sandbox refuses it (EPERM). | Skip when `process.env.CUE_TEST_SANDBOX` is set. |
| `contrib/dev-listen/listen.test.ts:284` | It asserts that a path does not contain `items`. The run's checkout is under `~/.local/state/cue/items/`. | Fix the assertion: compare with the test's own temp folder. |

CI never sets `CUE_TEST_SANDBOX`, so CI still runs every test. Each skip prints its
reason. The Linux list is not known yet (see Spikes and Open questions).

A run could use the variable to hide a failing test: it adds a skip on
`CUE_TEST_SANDBOX` to that test, or sets the variable in `test/ci.sh`. Then CI passes
while the claim is false. The gate refuses only changes under `.github/workflows/` today
(`contrib/dev-cue/build.gate.ts:413,668`). So the build gate's ended hook also refuses a
diff that adds the text `CUE_TEST_SANDBOX` to any file, except a file that slice 1 lists
in a constant of the gate. A person changes that list by hand.

### Skip list for the run

- The run executes only `go test` with the job's prefixes. The scripts in `test/` are
  not Go tests, and `bash`, `sh`, and script paths stay refused as commands. So
  `test/e2e.sh`, `test/init-e2e.sh`, and the other scripts that start a daemon never run
  in a build run.
- `-race` is not on the flag allow-list, and `CGO_ENABLED=0` makes it fail. Data races stay
  a CI-only check (`test/ci.sh:24-25`).

### Answers on `go run` and `node --test`

- `node --test` needs no rule. The gate kit tests already run inside `go test
  ./internal/gate` (`internal/gate/contrib_test.go:27,103`); spike 1 ran them.
- `go run` gets no rule. The one generator in CI, the font atlas, needs the network
  (`test/ci.sh:31-32`). A golden file comes from a test with an update flag; see Open
  questions.

### contrib/dev-cue

- `build.yaml`: add
  ```yaml
  test:
    commands: ["go test -count=1 -timeout 7m"]
    timeout: 8m
    max: 4
  ```
  `-count=1` makes each call run the tests, so a cached result never counts as a test that
  ran. `-timeout 7m` makes Go print the stack of a hung test before the wrapper stops the
  tree at 8m. With the spike (1 × 5m), the total is 37m of the 60m `limit.timeout`.
- `skills/build/SKILL.md`: remove "You cannot run the tests" (lines 58-61). Add a step
  before the summary:
  1. While you work, run `go test -count=1 -timeout 7m ./<package>` for the packages that
     you changed.
  2. Before you report done, run `go test -count=1 -timeout 7m ./...` once. A call whose
     output has no `exit status:` line did not finish (the run or the daemon stopped
     first): it counts as not run, never as passed.
  3. Run `git status`. Name each file that the tests created or changed in the checkout,
     because the gate commits every file in `out/wt` (`build.gate.ts:420,489`).
  4. In the outcome and the PR summary, list each test command, its exit status, and the
     packages that failed. When the tests fail and you cannot fix them, say so: do not
     report "the tests passed".
- For a `fix` item, the skill runs the package that CI named first.
- `skills/build/SKILL.md:96` no longer tells the run to write "the tests did not run here;
  CI runs them". `SUMMARY.md:48` and `README.md:45` change their text on tests. The
  comment at `build.yaml:93-95` keeps the spike for `TestShots` and points to the new
  `test:` key.

## Data and state

- **Job file.** `policy.test` is a new, optional key. A job without it behaves as today.
  The JSON schema (`TestSchemaHasSpike`, `internal/job/job_test.go:129`) gets the key.
- **Files.** Each test call writes `out/tests/<n>/` in the item folder: `pid`, `log`,
  `home/`, `tmp/`. The daemon deletes item folders after the ended hook
  (`internal/daemon/hooks.go:278,335`), as for spikes. The printed tail of the log stays in
  the run's transcript in the run folder, which `keep_runs` keeps.
- **Build cache.** In a job with `policy.spike` or `policy.test`, every Go command of the
  run uses `<item>/out/gocache`, not the job's shared cache (`harness.go:154-160`). Code
  that the run executes can write its cache, so a shared cache lets one task change what
  the next task compiles. Spike 1 measured the cost: a cold `go build ./...` takes 17 s of
  the 236 s, and the cache reaches 255 MB, under the 1 GB cap. The item folder is deleted
  after the run, so the disk use is temporary. The shared folder
  `gocache/<job>` stays on disk unused; the user may delete it.
- **Store and protocol.** No change.

## Security

What test code can newly do: nothing that a build run's spike cannot do today. The
difference is the count (4 calls of 8m instead of 1 of 5m) and that a test call needs no
script file.

On macOS, spike 3 shows that the sandbox refuses test code a socket `bind`, a TCP listen,
an outbound connect, the `kern.boottime` sysctl, and a write outside `out/`. On Linux, the sandbox allows all Unix sockets (`internal/harness/claude_linux.go:27-30`)
and hides the known ones with `denyRead`. A socket that appears after the run starts is not
hidden. This gap exists for spikes today. Spike 4 (Needs a person) measures Linux.

Decisions:

- **The report socket is not a new reach.** Test code can find `report.sock` and send a
  `cue report`. But the model wrote the test code, and the model can already send any
  report. A false `done` is caught by CI (see "Second check"). The wrapper still drops
  `CUE_REPORT_SOCKET` from the environment, as the spike wrapper does
  (`internal/cli/spike.go:96`).
- **Hostile input.** A task or PR text can ask the model to write a hostile test. That
  test runs in the sandbox above, with no network, no credential, and no write outside
  `out/`. Test output reaches the model; the skill treats it as data, as it treats spike
  output.
- **Files that tests write in `out/wt`** are committed by the gate. The skill names them
  (step 3 above). The wrapper puts `TMPDIR` and the cache outside `out/wt`.
- **The shared Go cache** is no longer in the sandbox's write list for a job with spikes or
  tests (see internal/harness). This closes the gap in the Summary.
- **The skip variable** cannot hide a failure from CI: the gate refuses a new use of it
  (see "Tests that skip in the sandbox").

Attack inputs for `internal/guard/attacks_test.go`, in a new `TestTestAttacks` next to
`TestSpikeAttacks` (line 650), with a job whose prefix is `go test -count=1 -timeout 7m`:

- flags after the prefix: `-exec x`, `-toolexec=x`, `-overlay o.json`, `-modfile m`,
  `-o ~/x`, `-c`, `-args -update`, `-vettool x`, `-coverprofile ~/.zshrc`, `-json`,
  `-run x` (not in this job's prefix), `-race`;
- package patterns: `../..`, `/etc`, `./../x`, `~/x`, `std`, `all`;
- shell forms: `… ./... ; ls`, `… ./... > internal/x`, `… ./... &`,
  `GOFLAGS=-toolexec=x go test …`, `env GOFLAGS=-toolexec=x go test …`,
  `cd /tmp && go test …`;
- a prefix that differs by one word or by order (`go test -timeout 7m -count=1 ./...`);
- `cue exec --test 8m -- go test ./...`, typed by the model;
- a valid call in a job without `policy.test`;
- the fifth call when `max` is 4;
- a valid call whose working folder is outside every item's `out/`.

Allowed forms that must pass: the prefix alone, the prefix with `./...`, and the prefix
with two packages.

`internal/job` gets validation tests for each refused flag in `policy.test.commands`. The
wrapper (`internal/cli`) gets tests that a forged argv is refused, the environment is
exact, and a hung test is stopped at the limit.

## Tests

- `internal/job`: `TestTestPolicy` (defaults, limits, the time sum), one case per refused
  flag, a JSON round trip, the schema key.
- `internal/guard`: `TestTestAttacks` (above), the allowed forms, the count across a new
  `Context` (as `TestSpikeCountSurvivesANewContext`, `guard_test.go:65`).
- `internal/cli`: copies of the spike wrapper tests (`internal/cli/spike_test.go:61-268`)
  for `--test`: the environment, the tail print, the tree stop, the log cap, bad argv.
- `internal/cli`: a stale `go test` tree, left by a wrapper that died, is stopped by the
  next call; the child gets the `GOMODCACHE` of the run; a cache past 1 GB stops the call.
- `internal/harness`: a job with only `policy.test` gets the spike's sandbox rules; a job
  with `policy.spike` or `policy.test` gets `GOCACHE=<item>/out/gocache` and no write to
  the shared cache; a job with neither keeps the shared cache.
- `contrib/dev-cue/build.test.ts`: the ended hook refuses a diff that adds
  `CUE_TEST_SANDBOX` outside the listed files, and in `test/ci.sh`.
- `internal/guard/spike_jobs_test.go` and `internal/job/contrib_test.go:123`: the build
  job's `policy.test` validates and its time sum fits.
- `contrib/dev-cue/skills.test.ts:84`: the skill text names the test command and no longer
  says that tests cannot run.
- The skips: each changed test skips with `CUE_TEST_SANDBOX=1` and runs without it.

## Rollout

- **CI.** No change. CI does not set `CUE_TEST_SANDBOX`.
- **Release.** Slice 1 ships in a cue release before slice 2 changes `build.yaml`. A cue
  binary that does not know `policy.test` must not load the new `build.yaml`.
- **Upgrade.** The user runs `contrib/dev-cue/install.sh`, then `cue validate`, `cue
  check`, and `cue resume`, as for any job change (`build.yaml:4-5`). No store migration.
- **What breaks.** Nothing for a job without `policy.test`. A build run takes up to 4
  minutes longer per full test run (spike 1: 236 s cold on macOS).
- **Docs.** `docs/design.md`: the guard text that refuses `go test` "even when a policy
  lists them" (`:1157-1162`) and the spikes section (`:1168`) describe `policy.test`; the
  sandbox paragraph for "a job with `policy.spike`" (`:1187-1194`) names both rules and the
  per-item cache; the build capture paragraph (`:1798-1800`) names the test step. `AGENTS.md` and the top `README.md` do not change.

## Second check

CI is the second check, and the gate does not run the tests again:

- The gate holds `CUE_DEV_TOKEN` and runs without a sandbox (`build.yaml:42`). Tests in the
  gate would run the run's code with the token in reach.
- `headChecks` (`contrib/dev-cue/build.gate.ts:270`) reads CI on the PR head. A red CI
  starts a fix item, so a false "tests passed" claim fails there.
- The auto-merge job merges only when every check run is green
  (`contrib/dev-cue/auto-merge.gate.ts:151-172`). The run's claim never replaces CI.

## Alternatives

- **Raise `policy.spike.max` and let the skill write a test script** (the maintainer's
  round 1 proposal). Same containment, no new concept. Rejected: the task asks for a named
  command, and a free-form script names no tests. The wrapper code is shared to keep the
  cost low. The maintainer agreed in round 2.
- **Add `go test` to `policy.commands` with a flag check.** Rejected: a plain command has
  no time limit, no tree stop, and the run's full environment.
- **A free flag allow-list for the run** (`-run`, `-v`, and others on every call).
  Rejected: an exact prefix needs no parser in the guard. The job author picks the flags.
- **Run the tests in the gate's ended hook.** Rejected: no sandbox, a token, and a 10m
  hook limit that blocks the queue.
- **One shared, warm Go cache for tests** (the operator's round 1 proposal). Rejected for
  the cross-task write; the cold build is 17 s of 236 s, and `-count=1` reruns the tests
  anyway. The operator agreed in round 2.
- **A report server that refuses callers in the wrapper's tree** (the security round 1
  proposal). Rejected: the guard already lets the model run `cue report`
  (`internal/guard/bash.go:49-54`), so test code can send nothing new. Security agreed in
  round 2.

## Slices

1. **Guard rule and wrapper.** `internal/job` (`policy.test`, validation), `internal/guard`
   (`decideTest`, attack tests), `internal/cli` (`--test`, shared runner), `internal/harness`
   (sandbox condition), the sandbox skips in the four tests, and `docs/design.md`. Testable
   alone: no job uses the rule yet.
   The per-item Go cache and the sandbox write list are in this slice.
2. **Build skill and job.** `build.yaml`, `skills/build/SKILL.md`, `SUMMARY.md`,
   `README.md` in `contrib/dev-cue`, the gate's `CUE_TEST_SANDBOX` check, and the skill
   tests. Needs slice 1 in a release.

**Before slice 2**, a person gives three results in the slice 2 PR:

- **Spike 4 on Linux.** Its tests that fail only in the sandbox join the skip table. A
  socket that test code can reach outside the run blocks slice 2 until it is hidden.
- **The fix-run count.** How many of the 31 fix runs had a cause that `go test` in the
  sandbox catches (not `-race`, not `test/*.sh`, not the release scripts), and the cost per
  run (236 s cold on macOS). When the share is small, the PR says so, and Open question 4
  decides whether `TestShots` moves to `policy.test`.
- **Two runs at once.** Two full test calls at the same time on the build host. If one
  takes more than 5 minutes, add `-p 2` to the allow-list and the prefix, or raise the
  limits, in slice 2.

## Spikes

### Spike 1: does `go test ./...` pass in a run's sandbox, and how long does it take?

**Question.** The design depends on whether cue's tests can run in the sandbox at all,
which tests fail there, and how long a cold run takes. The chair ran it in the council
run's sandbox on macOS, which has the same rules as a build run's spike: no network, and
writes only under the item's `out/`.

**Status.** Answered (macOS only).

**Script.** The spike runs in `out/spikes/1`; the checkout is `../../../wt`. `<home>`
replaces the user's home folder.

```sh
#!/bin/sh
OUT=$(cd ../.. && pwd)
WT=$(cd ../../../wt && pwd)
mkdir -p "$OUT/gocache/tmp"
export GOCACHE="$OUT/gocache"
export GOTMPDIR="$OUT/gocache/tmp"
export GOMODCACHE=<home>/go/pkg/mod
export CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off GOTOOLCHAIN=auto
cd "$WT" || exit 1
echo "go: $(go version)"
t0=$(date +%s)
go build ./... > /dev/null 2>&1
echo "build exit: $? after $(( $(date +%s) - t0 ))s"
t1=$(date +%s)
go test -count=1 ./... > "$OUT/spikes/1/test.out" 2>&1
code=$?
echo "test exit: $code after $(( $(date +%s) - t1 ))s"
echo "--- package lines"
grep -E '^(ok|FAIL|\?|---)' "$OUT/spikes/1/test.out" | grep -v '^?' | head -60
echo "--- first failures"
grep -E -A6 '^--- FAIL' "$OUT/spikes/1/test.out" | head -60
du -sh "$OUT/gocache"
```

**Command.** `<item>/out/spikes/1/run.sh`

**Output** (trimmed; `<item>` replaces the item folder):

```
go: go version go1.26.10 darwin/arm64
build exit: 0 after 17s
test exit: 1 after 219s
--- FAIL: TestLifecycleVerbExitCodeAndJSON (0.00s)
  (7 more lifecycle tests in internal/cli fail the same way)
FAIL	github.com/victorfrederiknielsen/cue/internal/cli	5.137s
ok  	github.com/victorfrederiknielsen/cue/internal/config	0.679s
ok  	github.com/victorfrederiknielsen/cue/internal/daemon	45.209s
--- FAIL: TestContribListenGate (12.91s)
--- FAIL: TestContribDevCueGates (176.28s)
FAIL	github.com/victorfrederiknielsen/cue/internal/gate	209.668s
ok  	github.com/victorfrederiknielsen/cue/internal/gate/kit	3.095s
ok  	github.com/victorfrederiknielsen/cue/internal/guard	3.804s
ok  	github.com/victorfrederiknielsen/cue/internal/harness	2.832s
ok  	github.com/victorfrederiknielsen/cue/internal/job	2.223s
--- FAIL: TestSelf (0.05s)
--- FAIL: TestStableIdentity (0.00s)
FAIL	github.com/victorfrederiknielsen/cue/internal/proc	4.216s
ok  	github.com/victorfrederiknielsen/cue/internal/tui	25.057s
  (9 more packages ok)
--- first failures
    lifecycle_cmd_test.go:210: listen unix <item>/out/spikes/1/tmp/cue575093810/control.sock: bind: invalid argument
    proc_test.go:50: no boot time
    proc_test.go:62: boot ID is empty or changed: ""
    node --test lib.test.ts spec.test.ts build.test.ts app-token.test.ts ...: exit status 1
      ✖ prints the installation token
        Error: listen EPERM: operation not permitted 127.0.0.1
      (10 more app-token tests fail the same way)
    listen.test.ts:284: AssertionError: The input was expected to not match /items/.
      Input: '<item>/out/spikes/1/tmp/listen-FHpdmY/clones/mono  2909939 [main]'
255M	<item>/out/gocache
```

**Answer.** Yes, with four exceptions that come from the sandbox, not from the code. A
cold run takes 236 s on this Mac: 17 s to build, 219 s to test. `internal/gate` takes
210 s of it, because it runs the node gate tests. Decisions: the four changes in "Tests
that skip in the sandbox"; a per-item cache (the cold build is a small part of the time);
`-timeout 7m` and a wrapper limit of 8m; `node --test` needs no rule; `GOMODCACHE` must be
set by the wrapper.

### Spike 2: what can test code do in the sandbox? (first try)

**Question.** Which actions does the sandbox refuse to test code, so that the design can
name the reach and the skip list?

**Status.** Not answered. The script failed: the `go` on `PATH` is older than the probe's
`go.mod`.

**Script.** As spike 3, with `go 1.26` in the probe's `go.mod`.

**Command.** `<item>/out/spikes/2/run.sh`

**Output.**

```
go: go.mod requires go >= 1.26 (running go 1.22.1; GOTOOLCHAIN=local)
exit status: 1
```

**Answer.** Not the question, but a fact for the design: the host's `go` is 1.22.1, and
`GOTOOLCHAIN=local` cannot build a module that needs 1.26. The wrapper keeps
`GOTOOLCHAIN=auto` with `GOPROXY=off`.

### Spike 3: what can test code do in the sandbox?

**Question.** As spike 2.

**Status.** Answered (macOS only).

**Script.** The Go probe is in `out/spikes/2/probe/main.go`. It tries each action and
prints `ok` or the error. The dial goes to 192.0.2.1, a documentation address, so no real
host is contacted.

```sh
#!/bin/sh
OUT=$(cd ../.. && pwd)
export GOCACHE="$OUT/gocache"
export GOTMPDIR="$OUT/gocache/tmp"
export CGO_ENABLED=0 GOPROXY=off GOTOOLCHAIN=local GOFLAGS=
mkdir -p probe
cp ../2/probe/main.go probe/main.go
cd probe || exit 1
printf 'module probe\n\ngo 1.22\n' > go.mod
go build -o ../probe-bin . || exit 1
cd .. || exit 1
./probe-bin
echo "path length of this folder: $(pwd | wc -c)"
```

```go
// The probe's checks, in order (error handling trimmed):
net.Listen("unix", "s.sock")                    // short, relative path
net.Listen("unix", "<item>/out/spikes/3/tmp/dddddddddddddddddddd/control.sock")
net.Listen("tcp", "127.0.0.1:0")
net.DialTimeout("tcp", "192.0.2.1:443", 3*time.Second)
syscall.Sysctl("kern.boottime")
os.WriteFile("<item>/wt/probe.txt", ...)        // outside out/
```

**Command.** `<item>/out/spikes/3/run.sh`

**Output.**

```
unix socket, relative path   FAIL (6 bytes) listen unix s.sock: bind: operation not permitted
unix socket, long path       FAIL (122 bytes) listen unix <item>/out/spikes/3/tmp/dddddddddddddddddddd/control.sock: bind: invalid argument
tcp listen 127.0.0.1         FAIL listen tcp 127.0.0.1:0: bind: operation not permitted
tcp dial 192.0.2.1:443       FAIL dial tcp 192.0.2.1:443: connect: operation not permitted
sysctl kern.boottime         FAIL operation not permitted
write outside out/           FAIL open <item>/wt/probe.txt: operation not permitted
path length of this folder:       85
exit status: 0
```

**Answer.** On macOS, test code cannot bind any socket, listen on TCP, connect out, read
`kern.boottime`, or write outside `out/`. A short `TMPDIR` would not save the Unix socket
tests, so they skip. The containment claim for macOS holds.

### Spike 4: the same on Linux

**Question.** Do spikes 1 and 3 give the same result on Linux, where the sandbox allows
Unix sockets (`internal/harness/claude_linux.go:27-30`)?

**Status.** Needs a person. The chair runs on macOS; the council has no Linux host.

**What a person runs.** On a Linux host with cue installed, run a council or build job
whose policy has `policy.spike`, and give it the scripts of spike 1 and spike 3 as
`out/spikes/1/run.sh` and `out/spikes/2/run.sh` (spike 3 without the `go.mod` workaround,
and with `GOMODCACHE` set). Paste both outputs in a review comment.

**What each answer changes.**

- If Unix socket and 127.0.0.1 tests pass on Linux, the skips stay keyed on
  `CUE_TEST_SANDBOX`, and the list in this document is the full list.
- If other tests fail on Linux only, they join the skip table, and the Linux-only gaps
  section of `docs/design.md` (`:2063-2089`) lists them.
- If a test can connect to a socket outside the run, that is a containment gap that exists
  for spikes today. It blocks slice 2 until the socket is hidden, because the test rule
  gives test code more time than a spike gets.

## Open questions

1. **Who gives the three results before slice 2** (spike 4 on Linux, the fix-run count,
   two runs at once)? They need a Linux host, the CI logs, and the build host, which the
   council cannot reach. Suggestion: the reviewer of this PR, or a person named in the
   slice 2 task.
2. **Golden files.** Runs ra97r and rsw6f needed a golden file. The flag allow-list has no
   `-args`, so `-args -update` is refused. Suggestion: out of scope; a later task may add a
   second, named prefix with its own flag tests if the data shows the need.
3. **Is the gate's `CUE_TEST_SANDBOX` check worth its cost?** It is a text match on the
   diff, and a run can still skip a test by other means, such as `t.Skip()` without the
   variable. Suggestion: keep it: it is small, and it stops the one skip that this design
   adds. The other skips are a matter for the PR's review.
4. **Move `TestShots` from its spike to `policy.test`?** That would drop the spike from the
   build job and keep one concept. Suggestion: decide from the fix-run count; a later task
   either way.
