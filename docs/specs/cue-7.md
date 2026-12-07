# CUE-7: Support Linux

This spec covers **slice 1** of the approved engineering design
(`docs/specs/cue-7/engineering.md`, section 8): cue builds on Linux, and CI runs its unit
tests there on every pull request. Slices 2 to 5 are listed under Open questions, as
`docs/specs/cue-7/plan.md` asks. The PRD (`docs/specs/cue-7/prd.md`) and the engineering
design are approved; this spec does not reopen their decisions.

## Problem

cue does not compile for Linux. `internal/proc` has only `proc_darwin.go`, and it calls
`x/sys/unix` functions that exist only on darwin (`internal/proc/proc_darwin.go:43`, `:55`,
`:120`, `:180`, `:198`, `:207`). So `GOOS=linux go build ./...` fails, and no Linux work
can land or be tested.

CI runs only on `macos-latest` (`.github/workflows/ci.yml:33`). GitHub bills macOS minutes
at 10 times the Linux rate on a private repository. On 2026-11-06 a CI run on `main`
waited 15 minutes for a macOS runner and was cancelled (task CUE-7).

Each later slice (service manager, secrets, sandbox, release) needs a Linux build and a
Linux CI job first.

## Goal

When this slice is done:

1. `GOOS=linux GOARCH=amd64 go build ./...` and `GOOS=linux GOARCH=arm64 go build ./...`
   pass.
2. `go vet ./...` and `go test -race ./...` pass on `ubuntu-latest`.
3. A new CI job, `linux`, runs on `ubuntu-latest` for every pull request and every push to
   `main`. It runs gofmt, `go vet ./...`, `go build`, `go test -race ./...`, and
   `GOOS=darwin go vet ./...`.
4. On macOS, every command, file, and store value behaves as before. The `test` job on
   macOS still runs and still passes.
5. `internal/proc` on Linux gives the same functions as on darwin, and its tests pass on
   both platforms.
6. Reboot detection (`checkReboot`) compares a boot ID string. On darwin the stored value
   is the same decimal as today, so a macOS store needs no migration (R7).

Linux is **not** announced as supported after this slice. `cue daemon install` on Linux
stops with a clear "not supported yet" message. The engineering design says Linux is
announced only after slice 4 and the canaries pass.

## Not in scope

These belong to later slices (see Open questions):

- systemd units, install, uninstall, the watchdog timer, journal logs, and the Linux
  `cue doctor` checks (slice 2).
- The text that names a macOS mechanism in Linux output (R8), except the "not supported
  yet" messages that this slice adds (slice 2).
- Logging of alerts and of notification errors (R16) (slice 2).
- The `keychain:` message in `cue validate` and `cue doctor`, and the README `secret-tool`
  example (slice 3).
- Guard lists, harness settings, the private `TMPDIR`, the control socket that fails
  closed, the sandbox hold, the canaries, and `test/e2e.sh` on Linux (slice 4).
- The bash port of the `test/` scripts, the `macos` job on `main` and tags only, the
  `CI_RUNS_ON` split, the upgrade check, the four release archives, and the README
  platform table (slice 5).
- Windows, other service managers, distro packages (PRD, Not in scope).

## Design

### 1. How platform code is split

Use Go build tags through file names (`_darwin.go`, `_linux.go`), as the engineering
design decides (2.1). Each platform file gives the same package-level functions. Add no
Go interface and no new dependency (`AGENTS.md:24-26`).

### 2. `internal/proc`

Split the package into three files.

**`proc.go` (no tag).** Holds the package comment, the `Info` type, and the functions that
do not touch the OS directly. Move them from `proc_darwin.go` without change:

- `StartTime` (`proc_darwin.go:66-73`)
- `Alive` (`:75-82`)
- `Descendants` (`:84-116`)
- `EnvValue` (`:152-165`)
- `Kill` (`:188-194`)

Change the comment on `Info.Start` (`proc_darwin.go:19`) to say that `Start` is an
identity value. It identifies one process together with its PID. It is not a time, and
its unit differs by platform: microseconds since the epoch on darwin, clock ticks since
boot on Linux. Change the package comment to "reads the process table".

**`proc_darwin.go`.** Keeps `fromKinfo`, `cstr`, `Get`, `All`, `Env`, `PeerPID`,
`BootTime`, and `WakeTime` as they are. Adds:

```go
// BootID returns a value that changes on each boot: kern.boottime seconds as a decimal.
func BootID() string
```

It returns `strconv.FormatInt(BootTime(), 10)`, or `""` when `BootTime()` is 0. This is
the value that the meta key `boot_time` holds today (`internal/daemon/daemon.go:182`).

**`proc_linux.go`.** New. The same functions, from `/proc`:

| Function | Linux implementation |
|---|---|
| `Get(pid)` | Read `/proc/<pid>/stat`. `Comm` is the text between the first `(` and the **last** `)`, because a process name can hold `)`. After the last `)`, split on spaces: state is field 3, `PPID` field 4, `PGID` field 5, `Start` field 22 (`starttime`, clock ticks since boot, stored as is). A missing file returns an error. |
| `All()` | Read the numeric names in `/proc`, then `Get` each one. Skip a process that exits between the read and the `Get`. |
| `Env(pid)` | Read `/proc/<pid>/environ` and split it on NUL bytes. Drop the empty last part. |
| `PeerPID(c)` | `unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)`, through `SyscallConn().Control`, as the darwin code does at `proc_darwin.go:173-185`. Return `Ucred.Pid`. |
| `BootTime()` | The `btime` line of `/proc/stat`, in seconds; 0 on error. |
| `WakeTime()` | Returns 0. A comment says why: Linux has no wake time, and under systemd the watchdog does not need one (engineering 2.6). |
| `BootID()` | The trimmed content of `/proc/sys/kernel/random/boot_id`; `""` on error. |

`Start` on Linux is **not** converted to wall time through `btime`. `btime` comes from the
wall clock and can move by one second after an NTP correction. A converted value then
stops matching, and `Alive` fails for every run (engineering 2.2).

**Who reads `Start`.** The engineering design asks the spec to confirm that no code reads
`Start` as a time. A search of the code at the base commit finds these uses, and each one
only stores, passes on, compares for equality, or tests for 0:

- compare: `proc.Alive` and `proc.Kill` (through `internal/daemon/daemon.go:577`, `:580`;
  `internal/daemon/api.go:217`; `internal/daemon/actions.go:549`;
  `internal/daemon/runs.go:746`; `internal/shim/shim.go:530`, `:576`, `:583`, `:593`);
- test for 0 ("process does not exist"): `internal/daemon/actions.go:286-289`;
- store and pass on: `internal/daemon/runs.go:515-517`, `:681`;
  `internal/shim/shim.go:400`, `:531`; `internal/store/runs.go:40`, `:250`, `:312-331`;
  `internal/protocol/protocol.go:88`.

One place shows the value to a user: the `processes` list in the JSON of a run
(`internal/cli/cli.go:570`, from `store.Process` with the JSON key `start`). On Linux that
number is ticks since boot. This spec does not change it. The platform table in slice 5
lists it (Open question 2).

A process that starts after boot has a `starttime` greater than 0, so the test for 0 at
`actions.go:287` still means "no such process" on Linux.

### 3. `internal/daemon`: reboot detection

`checkReboot` (`internal/daemon/daemon.go:172-183`) changes to compare strings:

```go
func (d *Daemon) checkReboot() {
	boot := proc.BootID()
	prev := d.Store.GetMeta("boot_time")
	if prev != "" && boot != "" && boot != prev {
		// mark each active run lost, as today (daemon.go:176-180)
	}
	if boot != "" {
		d.Store.SetMeta("boot_time", boot)
	}
}
```

The meta key keeps its name. On darwin, `BootID` returns the decimal that is stored today,
so an upgrade does not mark runs lost. The first start on Linux writes the boot ID.

To test the decision without a reboot, the comparison moves into a small pure function,
such as `rebooted(prev, now string) bool`. `checkReboot` calls it.

### 4. `internal/daemon`: desktop notifications

`d.notify` (`internal/daemon/daemon.go:521-539`) and the watchdog
(`internal/cli/system.go:241`) both build an `osascript` command. Follow engineering 2.5:

- `notify_darwin.go`: an unexported `send(title, body string) error` that runs
  `osascript -e 'display notification ... with title ...'`, built as today
  (`daemon.go:537`).
- `notify_linux.go`: `send` runs `notify-send -- <title> <body>`. The `--` stops a title
  or body that starts with `-` from being read as a flag.
- `send` calls `Run()`, so the command is waited for. Today `daemon.go:538` calls
  `Start()` and never `Wait()`, which leaves a zombie process for each alert.
- `d.notify` keeps the `CUE_NO_NOTIFY` check and the 10-minute deduplication, and calls
  `send` in a goroutine.
- A new exported `Notify(title, body string) error` in an untagged file calls `send`
  synchronously, because the watchdog exits right after the alert
  (`internal/cli/system.go:242-243`). `cmdWatchdog` calls `daemon.Notify` instead of
  `exec.Command("osascript", ...)`. `internal/cli` already imports `internal/daemon`
  (`system.go:18`).

The error from `send` is dropped in this slice, as today. Slice 2 writes alerts and their
errors to the log (R16).

### 5. `internal/config`: the Keychain lookup

`Resolve` (`internal/config/secrets.go:80-86`) calls `security` for a `keychain:` source
and for a secret with no source. Move the call into a per-platform function:

```go
func keychainLookup(name, svc string) (string, error)
```

- `secrets_darwin.go`: today's code, unchanged: `security find-generic-password -s <svc>
  -w`, and the error `secret <name>: not in the keychain as <svc>`.
- `secrets_linux.go`: returns this error, with no command run:
  "secret <name>: `keychain:` sources exist only on macOS. On Linux, use `env:NAME` or
  `command:<program>`, such as `command:secret-tool lookup service cue name <name>`."
  This is the R15 text from engineering 2.7.

`Resolve` keeps its `switch` and calls `keychainLookup` in the `keychain:` case. The value
never appears in an error, as the comment at `secrets.go:67-68` requires.

The `cue doctor` secret check (`internal/cli/system.go:314-317`) and `cue validate` keep
their behaviour in this slice. Slice 3 makes them use the same function.

### 6. `internal/cli`: launchd and signing behind tags

The launchd and signing code compiles on Linux today: it only runs commands. It moves
behind tags so that slice 2 can add systemd in `service_linux.go` without `if` tests on
the platform (engineering 2.3).

New files:

- `service_darwin.go`: moved from `system.go` without a change in behaviour:
  - the labels and `agentPlist` (`system.go:27-35`);
  - the plist text and the `launchctl` steps of `daemonInstall` (`:99-157`);
  - the uninstall loop (`:67-71`);
  - `launchdRunning`, `launchdLoaded` (`:195-202`);
  - `signingName`, `signStable`, `createSigningIdentity`, `randReader` (`:533-603`).
- `service_linux.go`: stubs that return or print "not supported on Linux yet".
- `units.go` (no tag): `xmlEsc` (`:172-174`) and a pure function that renders the plist
  text from the binary path and the environment. Its golden test runs on every platform
  (engineering 2.1). The systemd units join it in slice 2.

Each platform file gives the functions of engineering 2.3:

```go
func serviceInstall(bin string, env map[string]string) error
func serviceUninstall() error
func serviceState() (loaded, running, failed bool, detail string) // failed is always false on darwin
func serviceLogHint() string
```

Two more are needed, because `system.go` asks about the watchdog and signing separately
(`:92-97`, `:216`, `:270`):

```go
func watchdogState() (loaded bool, detail string)
func signBinary(bin string) (note string, err error) // darwin: signStable and today's text; linux: "", nil
```

`system.go` keeps the shared parts and calls these functions:

- `daemonInstall` keeps its order: copy the binary (`:83-91`), sign it, write the service,
  wait for the daemon to answer (`:161-169`). On Linux, `serviceInstall` returns
  "cue daemon install is not supported on Linux yet. Run `cue daemon run` in a terminal."
  and `daemonInstall` stops before it copies the binary.
- `cue daemon uninstall` calls `serviceUninstall`. On Linux it prints the same "not
  supported yet" message and exits 1.
- `daemonStatus` (`:216`) prints the `serviceState` line. On darwin the text stays
  `launchd    daemon loaded: ..., running: ... · watchdog loaded: ...`.
- `cmdWatchdog` (`:234-238`) uses `serviceState` instead of `launchdRunning` and
  `launchdLoaded`. The decision `stale && !running` does not change in this slice.
  The alert on a `failed` service comes in slice 2.
- `cmdDoctor` (`:270`) uses `watchdogState`. On Linux it fails with "not supported on
  Linux yet", which is true until slice 2.

On darwin, the output of `cue daemon install`, `uninstall`, `status`, `watchdog`, and
`doctor` is byte for byte the same as before.

### 7. A test that assumes macOS

`TestSymlinkedCwd` (`internal/guard/guard_test.go:128-135`) reads `/private/tmp/x.txt`
with the working folder `/tmp`. It passes only where `/tmp` is a link to `/private/tmp`.
On Linux `/private` does not exist, so `canon` (`internal/guard/guard.go:278-295`) cannot
resolve it, and the test fails. Change the test to make its own link: a folder in
`t.TempDir()`, and a symlink to it. Set `Cwd` to the link and read through the real path.
The rule under test does not change.

The engineering design did not list this test. The build may find more tests that assume
macOS when it first runs `go test` on Linux. Each one is fixed in the same way: the test
makes the state that it needs. A test that cannot do that gets a `_darwin_test.go` file
name and a comment that says why. No guard rule changes.

### 8. `contrib/dev-cue/app-token.sh`

`TestContribDevCueGates` (`internal/gate/contrib_test.go:69-80`) runs `app-token.test.ts`,
which runs `app-token.sh`. The script calls `/usr/bin/plutil` (`app-token.sh:65`, `:69`),
which Linux does not have. Follow engineering 6.2:

- Add a function `jget <key>` that reads one top-level field from JSON on stdin. It uses
  `/usr/bin/plutil -extract <key> raw -o - -` when `/usr/bin/plutil` is executable, and
  `/usr/bin/python3 -c` with `json.load` otherwise.
- `call` (`:65`) and `field` (`:69`) use `jget`.
- The Keychain read (`:34`) stays macOS only. The header comment says so, and says that
  `CUE_APP_KEY_FILE` is the way to give the key on other platforms.

macOS keeps `plutil`: on a Mac without the Command Line Tools, `/usr/bin/python3` is a
stub that opens an install dialog. Node is not an option, because the test sets
`PATH=/usr/bin:/bin` (engineering 6.2).

### 9. `sed -i ''` in test scripts

`test/webhook-e2e.sh:146` and `test/jobs-fixture.sh:26` use `sed -i ''`, which GNU sed
reads as a file name. Change each to write to a temp file, then rename:
`sed '<expr>' f > f.tmp && mv f.tmp f`. This works with both seds. These scripts do not
run in CI; the change prepares slice 4.

### 10. CI: a `linux` job

Add a job `linux` to `.github/workflows/ci.yml`, next to `test`:

```yaml
  linux:
    runs-on: ubuntu-latest
    timeout-minutes: 30
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod
      - uses: actions/setup-node@v4
        with:
          node-version: 24
      - run: sudo apt-get update && sudo apt-get install -y zsh
      - run: test -z "$(gofmt -l .)"
      - run: go vet ./...
      - run: GOOS=darwin go vet ./...
      - run: go build -o bin/cue ./cmd/cue && bin/cue version
      - run: go test -race ./...
```

- The job always runs on the hosted `ubuntu-latest`, also for `cue/` branches. This keeps
  the rule of `ci.yml:8-9`: code from cue's jobs never runs outside a hosted runner. The
  split of `CI_RUNS_ON` comes in slice 5.
- Node is installed because the gate tests skip without it (`test/ci.sh:8-9`).
- zsh is installed for now, as engineering 6.2 allows, in case a test starts one of the
  zsh scripts. Slice 5 ports the scripts to bash and removes this step.
- `GOOS=darwin go vet ./...` finds a compile error in darwin code, because slice 5 stops
  running PR jobs on macOS (engineering 2.1).
- The job does not run `test/e2e.sh` or `test/init-e2e.sh`. They run on Linux from
  slice 4.
- The header comment of `ci.yml` (`:1-13`) changes: cue builds on macOS and Linux; the
  `linux` job runs unit tests on Linux; "test" still runs everything on macOS. Merge a PR
  that changes code only when both jobs pass.

The `test` job on macOS does not change in this slice.

### 11. Docs

Each slice updates the docs when it lands (R29). This slice changes:

- `AGENTS.md:58`: `internal/proc` holds "the process table and process start values:
  BSD sysctls on macOS, `/proc` on Linux".
- `AGENTS.md:60`: `internal/cli` holds "commands, `doctor`, and the service: launchd and
  signing in `service_darwin.go`, systemd in `service_linux.go`".
- `AGENTS.md` "Build and test" (`:9-22`): add `GOOS=darwin go vet ./...` and
  `GOOS=linux go vet ./...`, with "check the other platform's code before you push".
  Add a rule under Conventions: platform code goes in `_darwin.go` and `_linux.go` files
  with the same functions; no `runtime.GOOS` tests.
- `README.md:536-537`: the limit "macOS only" becomes "macOS only for now. cue builds on
  Linux and CI tests it there, but install, secrets, and the sandbox on Linux are not
  done yet (CUE-7)." The non-goal at `README.md:41-43` stays until Linux ships.
- `docs/design.md:627-629` (recovery, point 11 "Reboot"): the daemon compares a boot ID:
  `kern.boottime` on macOS, `/proc/sys/kernel/random/boot_id` on Linux. Points 9 and 10
  (`:622-626`) say "pid and start time"; add that the start value is an identity value,
  not a time, and that a store is never moved between platforms.

## Security

The guard, the job policy, and the secret sources do not change in this slice. Nothing
that the guard refuses today becomes allowed. No attack inputs are added to
`internal/guard/attacks_test.go` in this slice; slice 4 adds the Linux attack inputs of
engineering 4.4.

Three parts touch security on Linux, and each has a test:

- **The control socket identifies its caller with `proc.PeerPID`** (`internal/daemon/api.go:192`)
  and `proc.EnvValue` (`api.go:226`). On Linux these must return the real peer and its
  real environment, or the check that a run cannot call control actions does not work.
  `proc_test.go` checks `PeerPID` over a socket pair and `EnvValue` on a child process.
  Today `auth` skips the run check when `PeerPID` fails; slice 4 makes it fail closed
  (engineering 4.3). Until then, Linux is not supported, and no install path exists.
- **The Keychain move** keeps the macOS behaviour. On Linux, a `keychain:` source returns
  an error and runs no command. The error never holds a secret value.
- **`TestSymlinkedCwd`** changes only how the test builds its link. The rule in
  `canon` (`guard.go:278`) does not change.

## Tests

| File | Test | Platform |
|---|---|---|
| `internal/proc/proc_test.go` | `TestSelf` runs unchanged on both platforms (`proc_test.go:10-49`). | both |
| `internal/proc/proc_test.go` | New: `Start` of this process is the same across two `Get` calls, and `BootID` is the same across two calls and not empty. | both |
| `internal/proc/proc_test.go` | New: `PeerPID` over a `net.Pipe`-like Unix socket pair (`unix.Socketpair`, wrapped with `net.FileConn`) returns `os.Getpid()`. | both |
| `internal/proc/proc_linux_test.go` | New: parse a `/proc/<pid>/stat` line whose `comm` holds `) (` and spaces; check `PID`, `PPID`, `PGID`, `Start`, `Comm`. The parser is a pure function, such as `parseStat(b []byte) (Info, error)`, so the test needs no real process. | Linux |
| `internal/proc/proc_linux_test.go` | New: `Get` of a PID that does not exist returns an error, and `StartTime` returns 0. | Linux |
| `internal/daemon/reboot_test.go` (new file) | New: `rebooted("", id)` is false; `rebooted(id, id)` is false; `rebooted(id, other)` is true; `rebooted(id, "")` is false. | both |
| `internal/daemon` | New: with a store whose meta `boot_time` holds a different ID, `checkReboot` marks an active run lost with the reason "the machine rebooted"; with the same ID, the run stays. Use a test hook for `proc.BootID`, such as a package variable `bootID = proc.BootID`. | both |
| `internal/config/secrets_linux_test.go` | New: `Resolve` of `keychain:x` returns an error that holds `env:` and `command:`, and runs no command. | Linux |
| `internal/config/secrets_test.go` | Existing tests for `env:` and `command:` pass on both platforms. | both |
| `internal/cli/units_test.go` | New: a golden test of the rendered plist, with a binary path that holds a space and `&`. It must equal today's plist text for the same input. | both |
| `internal/cli/service_linux_test.go` | New: `serviceInstall` returns the "not supported on Linux yet" error and writes no file; `signBinary` returns `"", nil`. | Linux |
| `internal/guard/guard_test.go` | `TestSymlinkedCwd` builds its own link in `t.TempDir()`. | both |
| `internal/gate/contrib_test.go` | `TestContribDevCueGates` passes on Linux through the `python3` path of `app-token.sh`. | both |
| `.github/workflows/ci.yml` | The `linux` job passes on the PR of this slice. | Linux |

Every existing test passes on macOS, and `test/ci.sh` passes on macOS.

## Open questions

1. **The other slices.** The plan (`docs/specs/cue-7/plan.md`) asks for slices that merge
   alone. This spec is slice 1. The others, from engineering section 8, each need their
   own spec after this one merges:
   - **Slice 2: the service manager and `cue doctor` on Linux.** The systemd units
     (`cue-daemon.service` with `KillMode=process`, `cue-watchdog.service`,
     `cue-watchdog.timer`), install, uninstall, status, lingering, the watchdog alert on a
     `failed` service, logs to the journal, the `<4>` alert priority, logging of
     notification errors, the R8 text, the doctor checks except the sandbox probe, the
     socket path check, the CI install job, and the e2e reinstall test.
   - **Slice 3: secrets on Linux.** The R15 message in `cue validate` and `cue doctor`,
     `daemon.env` guidance, and the README `secret-tool` example.
   - **Slice 4: the sandbox, the guard, and the end-to-end tests on Linux.** The spike
     (engineering 2.9) first. Then the guard lists, `ctx.CueConfig`, the control socket
     that fails closed, the harness changes, the private `TMPDIR`, the sandbox case of the
     harness hold and its restart fix, the doctor sandbox probe, the canaries, and the
     attack inputs of engineering 4.4. `test/e2e.sh` runs on Linux.
   - **Slice 5: release and CI policy.** The bash port of the scripts, the `macos` job on
     `main` and tags only, no PR job on macOS, the upgrade check, the four archives, the
     draft-then-publish release, the required notes file, and the README platform table.

   Suggestion: approve slice 1 as written, and let `spec-draft` write slice 2 next.
2. **The `start` value in run JSON.** The `processes` list in a run's JSON
   (`internal/cli/cli.go:570`) shows `start`. It is microseconds since the epoch on macOS
   and clock ticks since boot on Linux. Suggestion: keep it, and list it in the README
   platform table in slice 5. A script that reads it as a time is wrong today too, because
   the field is an identity value.
3. **More tests that assume macOS.** This spec found one (`TestSymlinkedCwd`). The
   spec-draft run could not build or run tests (the job has no build step), so the build
   may find more. Suggestion: the build fixes each in the test, as section 7 says, and
   lists them in its PR. A fix that would change a guard rule stops the build and becomes
   a question.
4. **Required checks.** `ci.yml:1-2` says to merge a code PR when "test" passes. Should
   `linux` become a required check in the branch protection now? Suggestion: yes, from
   this slice, so that later slices cannot break the Linux build. Only the repository
   owner can change branch protection; the build cannot.
