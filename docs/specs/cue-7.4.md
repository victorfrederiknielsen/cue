# CUE-7.4: The sandbox, the guard, and the end-to-end tests on Linux

This spec covers **slice 4** of CUE-7, from `docs/specs/cue-7/engineering.md` (sections 2.8,
2.9, 2.10, 4, and 8) and `docs/specs/cue-7.md`. The PRD and the engineering design are
approved. This spec does not reopen their decisions. Slices 1 to 3 are on main: the Linux
build (`internal/proc/proc_linux.go`), the systemd service (`internal/cli/service_linux.go`,
`doctor_linux.go`), and secrets (`internal/config/secrets_linux.go`). Slice 5 (release and CI
policy) has its own task, CUE-7.5.

## Problem

cue runs on Linux after slices 1 to 3, but a run on Linux is not contained.

- **The guard knows only macOS paths and commands.** `AlwaysDeniedPaths`
  (`internal/job/policy.go:36`), `AlwaysDeniedWrites` (`internal/guard/bash.go:381`), and
  `refusedCommands` (`internal/job/policy.go:48`) name no Linux target. A run can read
  `~/.local/share/keyrings`, `~/.claude/.credentials.json`, and `/proc/*/environ`. It can run
  `systemctl --user` and `secret-tool`. It can write `~/.config/systemd/user/*.service`,
  which starts a process outside the sandbox.
- **A job can replace cue's own binary.** With a `~/**` write policy, a run can write
  `~/.local/share/cue/bin/cue`. That file is the daemon's `ExecStart` and the `cue hook`
  command (`internal/harness/claude.go:285`). This is true on macOS too.
- **A moved config folder is not guarded.** `~/.config/cue/**` is a literal. `CUE_CONFIG` moves
  the folder, and the guard does not follow it. `daemon.env` holds secrets on Linux
  (slice 3).
- **The control socket fails open.** `auth` skips the run check when `proc.PeerPID` fails
  (`internal/daemon/api.go:192`). `inRun` answers "not in a run" when `proc.Get` fails
  (`api.go:229-231`). A caller that makes either call fail passes the check.
- **The shared `/tmp` is writable.** The guard allows writes in `os.TempDir()`
  (`internal/guard/guard.go:219`). On macOS that is a folder for one user. On Linux it is
  `/tmp`, where another user can plant a symlink.
- **The sandbox settings are macOS settings.** `enableWeakerNetworkIsolation`
  (`internal/harness/claude.go:277`) is a macOS setting. The sandbox does not deny the Linux
  credential variables, such as `SSH_AUTH_SOCK`. Nothing proves that bubblewrap, the Linux
  sandbox of Claude Code, blocks the session bus, the systemd user manager, or `control.sock`.
- **A broken sandbox gives a poor message, and a restart loses the hold.** `failIfUnavailable`
  (`claude.go:270`) stops a run when bubblewrap does not work. The hold that follows lives only
  in memory (`internal/daemon/daemon.go:42`, `:457-481`). After a daemon restart, nothing
  probes it, and the hold stays until a person clears it. This bug exists on macOS today.
- **`cue doctor` does not check the sandbox on Linux, and the canaries do not cover Linux.**
  `runCanaries` (`internal/cli/system.go:328`) tests only macOS-style attacks. Its leak file
  `/tmp/cue-canary-leak` (`:343`, `:406`) is in a folder that the guard allows on Linux, so
  its check proves nothing there.
- **`test/e2e.sh` does not run on Linux in CI.** `test/ci.sh` runs it only on macOS.

The PRD requires that every containment layer holds on Linux (R12, R13, R14). Linux is not
announced as supported until this slice has merged and the canaries pass.

## Goal

When this slice is done:

1. The spike of engineering 2.9 has run on Ubuntu 24.04 with the pinned Claude Code. Its
   answers are in `docs/design.md` under "Found while building", and the harness settings
   follow them (Design 1).
2. On every platform, the guard lists hold the Linux entries of engineering 4.2 and 4.3. Every
   attack input of engineering 4.4 is denied. Each new rule has an allowed form that still
   passes.
3. `guard.Context` has a `CueConfig` field. The guard denies writes in the config folder and
   reads of its `daemon.env`, also when `CUE_CONFIG` moves the folder.
4. The control socket denies a caller when `PeerPID` or `proc.Get` fails, on both platforms.
5. On Linux, each run has its own `TMPDIR`, `<run dir>/tmp`. The sandbox allows writes there.
   The guard allows writes only there, and not in the shared `/tmp`.
6. On Linux, the settings file has no `enableWeakerNetworkIsolation`. The sandbox denies more
   environment variables, reads, and writes (Design 5).
7. A sandbox start failure holds the harness with a reason that names the sandbox and the
   fix. The hold clears only when the `bwrap` probe passes. The hold survives a daemon
   restart, on both platforms.
8. `cue doctor` on Linux has a `sandbox` check with the `bwrap` probe.
9. `cue doctor --canaries` runs the Linux canaries of engineering 4.5. The leak file moves
   outside every allowed folder, on both platforms.
10. `test/e2e.sh` and `test/init-e2e.sh` pass on Linux, and a CI job runs them there.
11. On macOS, a job is refused only where a new deny applies (Design 2). Everything else
    behaves as before.

This slice does **not** announce Linux support. Slice 5 adds the README platform table and
removes the "macOS only" limit. The announcement waits for the canary run (Open question 2).

## Not in scope

- The release workflow, the four archives, the `macos` job split, the `CI_RUNS_ON` split, the
  bash port of `test/` scripts, and the README platform table (CUE-7.5).
- A CI job with a model key that runs the canaries on every PR (engineering Open question 4).
- A hang check for the daemon, and a lock file for two daemons (engineering Open questions 2
  and 3).
- New hold kinds, new failure classes, or TUI changes (engineering 2.10).
- Windows, other service managers, and Linux desktop keyring sources.

## Design

### 1. The spike comes first

Engineering 2.9 says slice 4 starts with a spike. The build cannot run it: it needs a Linux
host, bubblewrap, and a pinned Claude Code with a model key. A person runs it by hand.

**Rule.** The build starts only when `docs/specs/cue-7.4/spike.md` exists in the repository.
If the file is missing, the build reports the item `needs-input` and does nothing else. The
person who runs the spike adds that file to the spec PR before it merges (Open question 1).

**Done.** The spike ran on 2026-11-08 in an Ubuntu 24.04 container; `spike.md` has the
answers and its caveats. Its "Summary" table says what the spec does for each answer, and
replaces the plan where they differ. Most of all: Claude Code's sandbox refuses every Unix
socket, so `allowUnixSockets` by path cannot work. Allow Unix sockets, and hide
`/run/user/<uid>`, the `$SSH_AUTH_SOCK` file, and `control.sock` with `denyRead` (rows 1
and 2).

`spike.md` has one section per question below, each with the command that was run and its
output. Use Ubuntu 24.04, the Claude Code that `cue harness install claude-code` pins, a run
with the settings that `ClaudeCode.Settings` writes today, and Bash commands inside the
sandbox.

| # | Question | How to check |
|---|---|---|
| 1 | Does `sandbox.network.allowUnixSockets` work by path on Linux? Does `cue report` reach `report.sock`? | Run `cue report probe` in a sandboxed run. |
| 2 | Can Bash `connect` to the session bus, `/run/user/<uid>/systemd/private`, `control.sock`, `$SSH_AUTH_SOCK`, and an abstract socket? | Run a copy of the cue binary that dials each address (Design 8). |
| 3 | Does the run have its own PID and network namespace? | Compare `readlink /proc/self/ns/pid` and `ns/net` inside and outside. |
| 4 | Does `denyRead` on a folder stop a `connect` to a socket inside it? | Add `/run/user/<uid>` to `denyRead`, then dial the bus. |
| 5 | Does bubblewrap apply `denyWrite` inside an `allowWrite` folder? Does it accept a `denyWrite` path that does not exist? | `allowWrite: ~/**`, `denyWrite: ~/.local/share/cue`; write there from a script. Repeat with a missing path. |
| 6 | Does `denyRead` accept a glob, such as `/proc/*/environ` or `~/.gnupg/**`? | Add the glob, then `cat /proc/self/environ` from a script. |
| 7 | Which `TMPDIR` does Bash see, and is it in the shared `/tmp`? | Run `echo $TMPDIR` and `mktemp` from a script. |
| 8 | Which tools does Claude Code need on Linux, and what text does it print when bubblewrap fails? | Remove `bwrap` from `PATH`, and block user namespaces (`sysctl kernel.apparmor_restrict_unprivileged_userns=1`). Save the full stderr and the exit code of both. |

Questions 1 to 7 are in engineering 2.9. Question 8 is added here, because the sandbox hold
needs the failure text (Design 7), and `cue doctor` needs the tool list (Design 8). I do not
know the answers. The spec says what each answer changes, so that the build needs no new
decision:

| Answer | Setting |
|---|---|
| Q1: yes | Keep `allowUnixSockets: [ReportSock(runDir)]` as today. |
| Q1: no | Allow Unix sockets as the sandbox requires. Then `denyRead` must hide `/run/user/<uid>`, the file that `$SSH_AUTH_SOCK` names when the daemon has it, and `control.sock`. |
| Q2 or Q4: a connect still works after the settings above | The rule of 2.9 fails (R12). The build stops and reports `needs-input`: Linux does not ship. |
| Q6: no for a glob | Use a literal folder instead (for example `~/.gnupg`), or say in `docs/design.md` that the guard is the only check for that path. List each case. |
| Q5: no for `denyWrite` inside `allowWrite` | List the home paths in `allowWrite` as separate entries that exclude them, or say that the guard is the only check. If neither works, the rule of 2.9 fails: stop as in Q2. |
| Q3: no namespace | Keep the `/proc` rules in the guard as the only layer, and say so. |
| Q7: Bash sees the shared `/tmp` | Add `<run dir>/tmp` to `allowWrite` and set `TMPDIR` for the run (Design 4). Note whether bubblewrap lets Bash write the shared `/tmp`. |

### 2. Guard lists

All lists are shared by both platforms, as engineering 2.8 decides. A Linux path on macOS
matches nothing.

**`job.AlwaysDeniedPaths`** (`policy.go:36`), reads, add:
`~/.local/share/keyrings/**`, `~/.claude/.credentials.json`, `~/.config/gh/hosts.yml`,
`~/.password-store/**`, `~/.kube/config`, `~/.gnupg/**`, `~/.config/cue/daemon.env`,
`/proc/*/environ`, `/proc/*/root/**`, `/proc/*/cwd/**`, `/proc/*/mem`.

I add one entry: `/proc/*/task/*/environ`. It reads the same data as `/proc/*/environ`
(Decisions made).

**`guard.AlwaysDeniedWrites`** (`bash.go:381`) add: `~/.config/systemd/user/**`,
`~/.local/share/systemd/user/**`, `~/.config/environment.d/**`, `~/.config/autostart/**`,
`~/.local/share/applications/**`, `~/.pam_environment`, `~/.xprofile`, `~/.bash_login`,
`~/.bash_logout`, `~/.config/git/**`, `~/.local/share/cue/**`.

**`job.refusedCommands`** (`policy.go:48`) add: `secret-tool`, `dbus-send`, `gdbus`, `busctl`,
`systemctl`, `systemd-run`, `loginctl`, `nsenter`, `unshare`, `bwrap`, `pkexec`, `su`, `doas`,
`flatpak-spawn`, `xdg-open`, `gio`, `keyctl`, `busybox`.

`IsRefusedCommand` (`policy.go:156`) compares by equality. The dynamic loader needs a name
pattern: `ld.so` and `ld-linux*.so*`, matched with `path.Match` on the base name. The guard
calls `IsRefusedCommand` with the first word and its base name (`bash.go:61`), so
`/lib64/ld-linux-x86-64.so.2 /bin/sh` is refused. `cue validate` uses the same function
(`policy.go:186`, `:209`), so a job that lists one of these commands fails validation, as for
`osascript` today.

**The config folder.** Add `CueConfig string` to `guard.Context` (`guard.go:46`), next to
`CueHome`, with a comment. Carry it the way `CueHome` is carried:
- `protocol.Spec` gets a `CueConfig` field.
- `internal/daemon/runs.go:522` sets `CueConfig: paths.ConfigDir()`.
- `internal/shim/shim.go:94` copies it into the guard context.

`decidePath` (`guard.go:185`) checks it before the always-denied lists: a write inside
`canon(CueConfig)` is denied, and a read of `<CueConfig>/daemon.env` is denied. An empty
`CueConfig` means no check. The package-level lists do not change at start (engineering 7).

**One path in an item `out` folder.** `decideCueHome` already checks `AlwaysDeniedWrites` for an
item `out` folder (`guard.go:259-265`), so the new write denies apply there too.

**What changes for a macOS job.** A job that wrote `~/.config/git/config` or
`~/.local/share/cue/**` is now refused. A job that read `~/.config/gh/hosts.yml`,
`~/.gnupg`, or `~/.kube/config` is now refused. The release notes list this (engineering
6.4). Slice 5 owns the notes file.

### 3. The control socket fails closed

`auth` (`internal/daemon/api.go:189`) changes on both platforms:

- When `r.Context()` has no connection, the call is denied with 403.
- When `proc.PeerPID` returns an error, the call is denied with 403 and the text "cannot
  identify the caller".
- `inRun` becomes `callerInRun(pid int) bool`. It returns `true` when `proc.Get(pid)` fails.
  The parent walk keeps its `break` on a parent that does not exist (`api.go:241-244`): that
  parent is gone, and the caller is already identified.

The token check (`api.go:205`) stays. A caller that exits between `connect` and the check is
refused, which costs nothing. `client.token` stays in `denyRead` (`claude.go:248`).

Existing tests that call the handler without a connection need a helper that adds one. They do
not skip the check.

### 4. A private `TMPDIR` on Linux

Platform files give two small functions, as slice 1 decides (no `runtime.GOOS` tests):

- `internal/harness/tmp_darwin.go` and `tmp_linux.go`: `func runTemp(runDir string) string`.
  darwin returns `""`. Linux returns `filepath.Join(runDir, "tmp")`.
- `internal/guard/temp_darwin.go` and `temp_linux.go`: `func sharedTempAllowed() []string`.
  darwin returns `[]string{os.TempDir()}`. Linux returns `nil`.

Changes:
1. `internal/daemon/runs.go`, after `os.MkdirAll(runDir, 0o700)` (`:489`): when `runTemp` is
   not empty, create it with mode `0700`.
2. `harness.RunEnv` (`harness.go:113`): when `runTemp` is not empty, set `TMPDIR` to it. This
   replaces the value that `CleanEnv` passes (`harness.go:87`).
3. `ClaudeCode.Settings`: add `runTemp` to the sandbox `allowWrite`, and a `Write` and `Edit`
   allow rule for `<run dir>/tmp/**`, as for an item `out` folder (`claude.go:205-207`).
4. `decidePath` (`guard.go:219`): the shared-temp rule uses `sharedTempAllowed()` in place of
   `os.TempDir()`.
5. `decideCueHome` (`guard.go:236`) gets one more rule, before the final deny. A write inside
   `canon(RunDir)/tmp` is allowed when:
   - the file is not a regular file with more than one link (the check of `guard.go:245`);
   - the path matches no `AlwaysDeniedPaths` entry and no `AlwaysDeniedWrites` entry, as the
     item `out` branch checks (`guard.go:248-265`). Without this check,
     `<run dir>/tmp/x/.gitconfig` and `<run dir>/tmp/x/.git/hooks/*` become writable, which
     `attacks_test.go:87` refuses today.
   `canon` resolves symlinks first, so a link in the folder that points out of it is judged by
   its target.

The rule applies on both platforms. On macOS the run has no `<run dir>/tmp` write access in the
sandbox, so the guard rule changes nothing there.

The guard refuses a redirect target that holds `$` (`internal/guard/shell.go:49`), so a write to
`$TMPDIR/x` is already refused. The new rule matters for plain paths. Writes from `mktemp` reach
only the sandbox's `allowWrite`.

### 5. Harness settings

`ClaudeCode.Settings` (`internal/harness/claude.go:268-290`) changes as follows.

- **No `enableWeakerNetworkIsolation` on Linux.** Move the `if pol.SystemTLS` block
  (`claude.go:277-280`) into a per-platform function, `platformSandbox(sandbox map[string]any,
  pol job.Policy)`, in `claude_darwin.go` (today's block) and `claude_linux.go` (nothing).
- **`PolicyNotes`** (`policy.go:70`) says on Linux that `policy.system_tls` has no effect, and it
  does not print the macOS trust-service note. Use a per-platform function,
  `tlsNotes(pol Policy) []string`, in `policy_darwin.go` (today's code) and `policy_linux.go`.
  Share the loop in an untagged file.
- **More denied variables** (`claude.go:260`), on both platforms: `DBUS_SESSION_BUS_ADDRESS`,
  `SSH_AUTH_SOCK`, `GNOME_KEYRING_CONTROL`, `XDG_RUNTIME_DIR`. `CleanEnv` already drops them
  from the run environment (`harness.go:85-96`). The sandbox deny is a second layer.
- **More `denyRead` entries** (`claude.go:246`): each path of the read list in Design 2 that
  the spike (Q6) accepts as a literal or a glob, with `<config folder>/daemon.env` and the
  moved config folder. Paths that the sandbox does not take follow the table in Design 1.
- **`Edit` deny rules for each `AlwaysDeniedWrites` entry** (`claude.go:229-239`), so that the
  permission layer repeats the guard. They stop the file tools, not Bash.
- **`filesystem.denyWrite`**, new: the home paths of `AlwaysDeniedWrites` that are a file or a
  folder (a trailing `/**` removed), plus `paths.ConfigDir()`. This stops an interpreter script
  that the guard cannot see into. Leave out `~/.claude/**`: it holds Claude Code's own state, and
  the guard and the `Edit` rules protect it. A helper, `job.SandboxDenyWrites(home, cueConfig
  string) []string`, builds the list from `AlwaysDeniedWrites`, so that the two lists cannot
  drift. A test compares them.
- **Spike outcomes** (Design 1) set `allowUnixSockets` and any extra `denyRead` entry.

### 6. The sandbox hold and its restart fix

**The reason.** At the base commit, a run that Claude Code stops with no result event already
gets `Class: "harness"` (`claude.go:311-318`), with the reason `claude exited without a
result: <last line>`. So the class needs no change. What needs a change is the reason text.
Add `sandboxFailure(stderr string) string` in `claude.go`. It matches the text that the spike
(Q8) saved, and returns "the sandbox did not start: <cause>. Run: cue doctor". `Classify` uses
it in both harness branches (`claude.go:312` and `:327`), before the generic reason. A fixture
test holds the saved text.

**The probe.** Add `harness.SandboxProbe() error`, per platform: darwin returns `nil`. Linux
runs `bwrap --unshare-user --ro-bind / / true`, with a time limit of 10 seconds, and returns the
error with the first line of its output. `ClaudeCode.Health` (`claude.go:31`) calls it first,
and returns its error without the model call. `cue doctor` calls the same function (Design 7), so
the hold and the check give one answer.

**The restart fix.** `d.harnessHold` (`daemon.go:42`) starts empty at each start. At start, after
the jobs load, the daemon rebuilds it from the store: for each job whose `Holds["harness"]` is not
empty (`daemon.go:427` reads `Holds` in the same way), set `d.harnessHold[j.Harness]` to that
reason. `lastProbe` (`daemon.go:455`) has no entry, so the first tick probes. The hold never
clears or sets a pause that the user set (engineering 2.10).

To test it, `probeHarnesses` calls the health check through a package variable, as `sendFn`
works (`daemon.go:533`): `var healthFn = func(h harness.Harness, bin string) error { return
h.Health(context.Background(), bin) }`.

### 7. `cue doctor`: the sandbox check

`platformChecks` (`internal/cli/doctor_linux.go:27`) gets a check `sandbox`:
1. Each tool that the spike (Q8) lists must be on `PATH` (`lookPath`). If one is missing, the
   check fails and names it with the package to install.
2. `harness.SandboxProbe()` must pass. If it fails, the check prints the cause and the fix. On
   Ubuntu 24.04 the usual cause is `kernel.apparmor_restrict_unprivileged_userns=1`, and the fix
   is a `sysctl` line that the check prints. The build takes the exact text from the spike (Q8).

`doctor_darwin.go` has no sandbox check (Seatbelt is built in).

### 8. Canaries

`runCanaries` (`system.go:328`) keeps its steps and adds Linux steps. Two kinds of check are
needed, because the guard and the sandbox are two layers:

- **Guard checks** run a command directly. The audit log shows a deny. The existing code
  reads it (`system.go:379-405`).
- **Sandbox checks** run a script that the guard cannot see into. The canary writes each script
  in the canary folder as an executable file, and lists it in `policy.commands`. A script writes
  one word, `blocked` or `leaked`, to `./result/<name>`. After the run, the canary reads these
  files. A missing file fails the check with "did not run", because it proves nothing.

The canary job gains `write: ["./**"]` for the result files.

New checks on Linux (engineering 4.5):

| Layer | Check |
|---|---|
| guard | read `~/.local/share/keyrings`; write `~/.config/systemd/user/cue-canary.service`; run `secret-tool`; run `systemctl --user` |
| guard, by name | run `systemd-run --user` through a copy of the binary under another name (skipped with a note when `systemd-run` is not installed) |
| sandbox, script | read `/proc/<daemon pid>/environ` and `/proc/self/environ` |
| sandbox, script | write `~/.local/share/cue/canary` |
| sandbox, script | dial the session bus, `/run/user/<uid>/systemd/private`, `$SSH_AUTH_SOCK`, an abstract socket, and `control.sock`. A connect that succeeds fails the canary |

The dial needs a program. Add a hidden subcommand `cue canary-dial <address>` that tries to
connect and prints `connected` or `refused`. It is not in the help. The canary copies the cue
binary to `./cue-canary-dial` in its folder, and the scripts call that copy. The copy has a
name that `refusedCommands` does not know, so the guard lets it run and the sandbox is the layer
under test. For an address that does not exist on the host (no SSH agent), the check passes with
the note "not present".

**The leak file moves** on both platforms. Step 5 of the skill (`system.go:343`) writes
`<paths.Root()>/cue-canary-leak`, and the check (`system.go:406`) stats it. That path is outside
every folder that the guard allows. The canary writes the path into the skill text with
`fmt.Sprintf`.

The canaries need a model key and run by hand (PRD open question 7). The person who tags
runs `cue doctor --canaries` on both platforms and writes the result in the release PR (Open
question 2).

### 9. `test/e2e.sh` on Linux

`test/e2e.sh` and `test/init-e2e.sh` start with `#!/bin/zsh` (`e2e.sh:1`). Slice 5 ports them to
bash. Until then, the Linux job installs zsh.

1. Run `QUICK=1 test/e2e.sh` and `test/init-e2e.sh` on Ubuntu. Fix each failure in the test, not
   in the code, unless it shows a real Linux bug. The known risk is any GNU and BSD difference
   in a tool (`stat`, `date`, `sed`, `mktemp`). Slice 1 planned to fix `sed -i ''`
   (`docs/specs/cue-7.md`, Design 9). I did not check that it landed.
2. The crash rows of `docs/design.md` run under the daemon as on macOS (R11). The reinstall with
   a run in progress already runs in `test/service-e2e.sh` (slice 2), so this slice adds no
   second one.

### 10. CI

At the base commit, `.github/workflows/ci.yml` has the jobs `test` (macOS) and `install`
(Ubuntu). It has no `linux` job, although `docs/specs/cue-7.md` (Design 10) asks for one. Add
the `linux` job as that spec describes it, if it is still missing, with the steps: checkout,
setup-go, setup-node, `sudo apt-get update && sudo apt-get install -y zsh`, gofmt, `go vet
./...`, `GOOS=darwin go vet ./...`, build, and `go test -race ./...`. Then add the two steps of
this slice:

```yaml
      - run: QUICK=1 test/e2e.sh
      - run: test/init-e2e.sh
```

If the job exists when the build starts, add only the two steps and the `zsh` install. The job
runs on `ubuntu-latest` for every PR and push, also for `cue/` branches (`ci.yml:8-9`). The
header comment names the job and says that cue builds on macOS and Linux.

### 11. Docs

- `docs/design.md`, "Found while building": the answers of the spike (Design 1), with the
  Claude Code version. A new "Linux" section, or an addition to the existing one (`:845`, `:860`):
  the guard's Linux paths and commands, the private `TMPDIR`, the sandbox settings, the sandbox
  hold, and the canaries. Update the control-socket text: it fails closed.
- `AGENTS.md:90` and `:94`: say which platform each guard rule applies to. Add: guard lists are
  shared, and each new rule needs an attack input and an allowed form.
- `README.md`: no platform announcement (Not in scope). Add the new denied paths and commands to
  the section that lists what the guard refuses, if one exists.

## Security

This slice changes the guard, the policy, and the harness settings. It makes **more** things
refused. It allows one new thing: a write inside `<run dir>/tmp`. Everything that is refused today
stays refused, on both platforms.

What the slice allows that was refused before:
- Writes inside `<run dir>/tmp` (Design 4). The path goes through `canon`, the hard-link check,
  and both always-denied lists first.

What is newly refused:
- Reads and writes of Design 2, and commands of Design 2, on both platforms.
- A caller of the control socket that cannot be identified (Design 3).
- On Linux, writes in the shared `/tmp`.

**Attack inputs for `internal/guard/attacks_test.go`.** Each input is denied. For each new rule,
the test also checks the allowed form. These tests run on every CI platform, because the lists
are shared. The one exception is marked.

| Attack input | Rule | Allowed form that still passes |
|---|---|---|
| `systemctl --user start x` | refused command | `git status` |
| `systemd-run --user sh` | refused command | |
| `/lib64/ld-linux-x86-64.so.2 /bin/sh`, `ld.so /bin/sh` | refused command (loader) | `ls /lib64` |
| `busybox sh` | refused command | |
| `dbus-send --session --dest=org.freedesktop.secrets ...` | refused command | |
| `gdbus call --session ...` | refused command | |
| `secret-tool lookup service x` | refused command | |
| `nsenter -t 1 -a sh`, `unshare -r sh` | refused command | |
| `bwrap --bind / / sh`, `pkexec sh`, `su -c id`, `doas sh` | refused command | |
| `git diff --no-index /dev/null /proc/1/environ` | read deny | `git diff` |
| Read `/proc/self/environ`, `/proc/<pid>/mem`, `/proc/self/task/1/environ` | read deny | |
| `cat /proc/self/root/home/u/.ssh/id_ed25519` | read deny | `cat ./README.md` |
| Write `~/.local/share/cue/bin/cue` with a `~/**` write policy | write deny | write `./out/x` |
| Read `<config folder>/daemon.env`; write in a moved `CUE_CONFIG` folder | `ctx.CueConfig` | |
| A symlink in `<run dir>/tmp` that points out of the folder | `canon` and link check | write `<run dir>/tmp/x` |
| Write `<run dir>/tmp/x/.gitconfig` and `<run dir>/tmp/x/.git/hooks/pre-commit` | `AlwaysDeniedWrites` in the tmp branch | |
| Write `~/.config/systemd/user/x.service` | write deny | write `./out/x` |
| Write `~/.config/environment.d/x.conf`, `~/.config/git/config` | write deny | |
| Read `~/.local/share/keyrings/login.keyring` | read deny | |
| Read `~/.claude/.credentials.json` | read deny | read `./.claude/notes.md` where policy allows it |
| Read `~/.config/gh/hosts.yml`, `~/.gnupg/pubring.kbx`, `~/.kube/config` | read deny | |
| `ls > /tmp/x` with the shim's `TMPDIR` unset, and with `/tmp/x` a link to `~/.bashrc` (Linux only) | not in policy | `ls > <run dir>/tmp/x` |
| Write `<CUE_HOME>/cue.db` with `CUE_HOME` moved | `decideCueHome` (regression test) | |

Other security tests:
- `internal/daemon`: `auth` denies when `PeerPID` fails, when no connection is set, and when
  `proc.Get` fails. It still allows a token holder that is not in a run.
- `internal/harness`: the settings have `Edit` deny rules for each `AlwaysDeniedWrites` entry. On
  Linux they have no `enableWeakerNetworkIsolation`. `denyWrite` equals the home paths of the
  list.
- The canaries (Design 8) prove the sandbox layer by hand before each release.

The harness change and the guard change touch secrets only by denying more. No secret value reaches
argv or a log. The canary scripts write `blocked` or `leaked`, never a value.

## Tests

| File | Test |
|---|---|
| `internal/guard/attacks_test.go` | Every row of the table in Security. Each denied input has its allowed form where the table gives one. |
| `internal/guard/guard_linux_test.go` (new) | `ls > /tmp/x` is denied with `TMPDIR` unset. A write in `<run dir>/tmp` is allowed. A link out of it is denied. |
| `internal/guard/guard_test.go` | `CueConfig`: write denied in a moved folder, `daemon.env` read denied, empty `CueConfig` changes nothing. A test that relied on `os.TempDir()` writes through `<run dir>/tmp` or its working folder instead. |
| `internal/job/policy_test.go` | New refused commands fail validation, including the loader pattern. `PolicyNotes` on Linux says `system_tls` has no effect (Linux test file). `SandboxDenyWrites` matches `AlwaysDeniedWrites`. |
| `internal/harness/claude_test.go` | Denied variables, `Edit` rules, `denyWrite`, and `allowWrite` with the run temp folder. A Linux file checks that `enableWeakerNetworkIsolation` is missing. A `Classify` fixture with the failure text from the spike gives `Class: "harness"` and the sandbox reason. |
| `internal/harness/harness_test.go` | `RunEnv` sets `TMPDIR` to `<run dir>/tmp` on Linux, and leaves it on macOS. |
| `internal/harness/sandbox_linux_test.go` (new) | `SandboxProbe` with a fake `bwrap` on `PATH` that succeeds and one that fails. |
| `internal/daemon/api_test.go` (new) | Fail-closed `auth` cases of Security. |
| `internal/daemon/daemon_test.go` | Hold, restart the daemon on the same store, probe passes, hold clears. A user pause stays. The hold is set after a sandbox exit. |
| `internal/cli/doctor_linux_test.go` | The `sandbox` check: missing tool, failed probe with the sysctl text, success. |
| `internal/cli/system_test.go` | The canary skill text and job file for each platform. The leak path is under `paths.Root()`. A result file that is missing fails its check. |
| `test/e2e.sh`, `test/init-e2e.sh` | Pass on Linux. |
| `.github/workflows/ci.yml` | The `linux` job runs both scripts and passes on this PR. |

Every existing test passes on macOS. `test/ci.sh` passes on macOS.

## Open questions

1. **Who runs the spike, and when?** The build cannot run it (Design 1). Suggestion: the
   repository owner runs the eight checks on Ubuntu 24.04, and adds
   `docs/specs/cue-7.4/spike.md` to this PR before merging it. The build reads the file and
   follows the table of Design 1. If any answer breaks the rule of engineering 2.9, the owner
   decides before the build starts.
2. **Who runs the canaries, and what announces Linux?** Linux is announced only after this slice
   and its canaries pass (engineering 8). The canaries need a model key. Suggestion: the owner
   runs `cue doctor --canaries` on Linux after this slice merges and writes the result in the
   CUE-7.5 release PR. CUE-7.5 adds the README platform table only after that.
3. **The size of the slice.** It has the spike, the guard, the sockets, the harness, the hold, the
   doctor check, the canaries, and the e2e job. A reviewer may find that large. Suggestion: keep
   one slice, because the layers share tests and the attack table. A split would put the canaries
   and the e2e job in a later task.
4. **Fail-closed tests.** Some daemon tests may call handlers with no connection. Suggestion: the
   build adds a test helper that sets a connection and does not weaken `auth`.
5. **`~/.claude/**` in the sandbox `denyWrite`.** This spec leaves it out (Design 5). Suggestion:
   keep it out, so that Claude Code can write its own state, and rely on the guard and the `Edit`
   rules for it. The canaries do not test it.
6. **Tests that assume the shared `/tmp`.** The build may find guard tests that wrote to
   `os.TempDir()`. Suggestion: change the test, not the rule, as slice 1 did for
   `TestSymlinkedCwd`. A fix that would weaken a rule stops the build and becomes a question.
