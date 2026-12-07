# CUE-7.2: The service manager and cue doctor on Linux

This spec covers **slice 2** of CUE-7. The approved documents are `docs/specs/cue-7/prd.md`,
`docs/specs/cue-7/engineering.md` (sections 2.3 to 2.6, 6.1, and 8), and `docs/specs/cue-7.md`
(slice 1). This spec turns them into work and does not reopen their decisions. It builds on
the code of slice 1 as it is on `main` now.

## Problem

On Linux, `cue daemon install` stops with "not supported on Linux yet"
(`internal/cli/service_linux.go:12`). A Linux user can run `cue daemon run` in a terminal,
and nothing more:

- Nothing starts the daemon at boot, keeps it after logout, or restarts it after a crash
  (PRD R4).
- The daemon writes `daemon.log` with no size limit (`internal/daemon/daemon.go:69`). A
  server that runs for months fills its disk (R19).
- The daemon does not write an alert to its log. `d.notify` only sends a desktop
  notification (`internal/daemon/daemon.go:534-547`), so an alert on a headless server goes
  nowhere. The watchdog only prints its alert (`internal/cli/system.go:174-176`). Both drop
  the error of the notification command (R16).
- A `failed` service gives no alert. After 5 crashes in 300 seconds, systemd stops the
  service. The heartbeat is still fresh, because the daemon writes it at each start
  (`daemon.go:132`). The test `stale && !running` (`system.go:173`) stays false (engineering
  2.6).
- `cue doctor` on Linux shows "not supported on Linux yet" for the watchdog
  (`service_linux.go:35`) and checks nothing that Linux needs (R18).
- Some text names macOS: `internal/tui/view.go:564` ("launchd agent"), `daemon.go:241-246`
  ("launchd agents cannot read ~/Documents", "Full Disk Access"), `system.go:60` ("agents"),
  `system.go:441` (`launchctl kickstart`), and `system.go:49` (`daemon.log`) (R8).

Slice 1 left a seam for this work: the functions `serviceSupported`, `serviceInstall`,
`serviceUninstall`, `serviceState`, `serviceLogHint`, `watchdogState`, and `signBinary` in
`internal/cli/service_darwin.go` and `service_linux.go`.

## Goal

When this slice is done, on a Linux machine with systemd user services:

1. `cue daemon install` writes three unit files, starts the daemon, and starts the watchdog
   timer. It prints no macOS text and does no signing.
2. A second `cue daemon install` replaces the binary and the units, restarts the daemon,
   and keeps state. A run that is active during the restart is adopted again, because the
   service uses `KillMode=process`.
3. `cue daemon uninstall` removes the three unit files, stops the daemon and the timer,
   keeps state, and says so.
4. `cue daemon install` exits non-zero and prints `sudo loginctl enable-linger <user>` when
   lingering is off. It finishes every other step first.
5. The daemon and the watchdog write their logs to stderr, and systemd puts that in the
   journal. cue writes no log file on Linux. Every alert starts with `<4>`, so
   `journalctl --user -u cue-daemon.service -u cue-watchdog.service -p warning` lists only
   alerts.
6. Every alert goes to the log first. A failed notification command is logged, not dropped.
7. The watchdog alerts at once when `cue-daemon.service` is `failed`, even with a fresh
   heartbeat. It does not alert when the service runs and the heartbeat is stale.
8. `cue doctor` on Linux runs the checks of engineering 2.4, except the sandbox probe. Each
   failed check says what to run next.
9. No output of install, uninstall, status, doctor, the TUI's "daemon not running" screen,
   or the unreadable-`cwd` condition names a macOS mechanism on Linux. No output names a
   Linux mechanism on macOS.
10. A CI job `install` runs the install, doctor, second install, and uninstall on a hosted
    Ubuntu runner, and checks what stays behind. The same job runs an end-to-end reinstall
    test with a run in progress.
11. On macOS, the output and behaviour of install, uninstall, status, watchdog, and doctor
    stay the same, except for the wording changes in Design 9. The macOS plists do not
    change.

Linux is **not** announced as supported after this slice. The README keeps its "macOS only
for now" limit until slice 4 merges (engineering section 8).

## Not in scope

- The sandbox probe in `cue doctor`, the `bwrap` check, and user namespaces (slice 4).
- Guard lists, harness settings, the control socket that fails closed, and the canaries
  (slice 4). The unit folder `~/.config/systemd/user` is not in the guard's write denies
  until slice 4. Linux stays unannounced until then.
- The `keychain:` message in `cue validate` and `cue doctor`, and the `secret-tool`
  example (slice 3). The `secret` row of `cmdDoctor` (`system.go:249-253`) keeps its code.
- The text at `internal/job/policy.go:90` (`system_tls`) (slice 4), and the platform table
  in the README (slice 5).
- The bash port of the `test/` scripts, the `macos` job on `main`, the `CI_RUNS_ON` split,
  and the release (slice 5). `test/service-e2e.sh` is new and is written in bash from the
  start.
- A hang check for the daemon (`Type=notify`), and a lock for two daemons on one state
  folder (engineering, Open questions 2 and 3).
- `internal/initaudit/source.go:12` treats `~/Documents`, `~/Desktop`, and `~/Downloads` as
  unreadable on every platform. On Linux that only makes `cue init` use a mirror it does not
  need. It prints no macOS text. This slice leaves it.

## Design

### 1. How the platform code is split

Follow slice 1: `_darwin.go` and `_linux.go` files give the same package functions, and no
code tests `runtime.GOOS` (`AGENTS.md:109`). New files:

| File | Content |
|---|---|
| `internal/cli/service_linux.go` | Replaces the stubs with systemd code (Design 2 to 4). |
| `internal/cli/units.go` (no tag) | Adds `systemdUnits` and its quoting helpers. |
| `internal/cli/doctor_linux.go`, `doctor_darwin.go` | `platformChecks(check checkFunc)`. darwin has an empty body. |
| `internal/daemon/platform_darwin.go`, `platform_linux.go` | `alertPrefix`, `cwdHint`, `LogTarget()`, and `openLog()`. |
| `internal/daemon/socketcheck.go` (no tag) | `CheckSocketPaths() error`. |
| `test/service-e2e.sh` | The end-to-end reinstall test (Design 11). |

`service_darwin.go` gains `serviceRestartHint()` and `uninstallText()` (Design 9). Its
launchd code does not change.

### 2. The units

`systemdUnits(bin string, env map[string]string, envFile string) (daemon, watchdogService, watchdogTimer string, err error)`
in `units.go` renders the three files. It uses `sortedEnv` (`units.go:23`) for the order of
`Environment=`. `envFile` is `filepath.Join(paths.ConfigDir(), "daemon.env")`.

`cue-daemon.service`:

```ini
[Unit]
Description=cue daemon
StartLimitIntervalSec=300
StartLimitBurst=5
OnFailure=cue-watchdog.service

[Service]
ExecStart="<bin>" daemon
Restart=always
RestartSec=5
KillMode=process
Environment="PATH=..." "HOME=..." "CUE_HOME=..." "CUE_CONFIG=..."
EnvironmentFile=-<envFile>

[Install]
WantedBy=default.target
```

`cue-watchdog.service`:

```ini
[Unit]
Description=cue watchdog

[Service]
Type=oneshot
ExecStart="<bin>" watchdog
SuccessExitStatus=1
Environment=...      # the same line as the daemon
EnvironmentFile=-<envFile>
```

`cue-watchdog.timer`:

```ini
[Unit]
Description=cue watchdog timer

[Timer]
OnBootSec=5min
OnUnitActiveSec=5min

[Install]
WantedBy=timers.target
```

The reasons for each setting are in engineering 2.3. This spec adds two points:

- **`SuccessExitStatus=1`** on the watchdog. `cmdWatchdog` exits 1 when it alerts
  (`system.go:177`). Without this line, each alert leaves the oneshot unit in the `failed`
  state, and `systemctl --user --failed` shows a failure that is only an alert. The alert
  is in the journal.
- **`CUE_HOME` and `CUE_CONFIG` appear only when set at install**, as `serviceEnv` does
  (`system.go:104-116`). `CUE_HOME` and `CUE_CONFIG` also move `envFile`, through
  `paths.ConfigDir()`.

**Quoting.** A value in `ExecStart=` and `Environment=` is wrapped in `"` and escaped for
systemd:

- `\` becomes `\\`, `"` becomes `\"`, and `%` becomes `%%`.
- In `ExecStart=` only, `$` becomes `$$`, because systemd expands `$VAR` there.
- In `Environment=`, each `KEY=value` pair is one quoted word: `"KEY=value"`.
- `EnvironmentFile=` has no quotes. Only `%` becomes `%%`.
- A value with a newline, a carriage return, or a NUL byte makes `systemdUnits` return an
  error. A path with a newline cannot go in a unit file, and cue does not guess a fix.

The unit text never holds a secret. The install environment holds only `PATH`, `HOME`,
`CUE_HOME`, and `CUE_CONFIG` (`serviceEnv`).

### 3. Install, uninstall, and status on Linux

The functions keep the signatures of slice 1. Commands run through three variables, so that
tests replace them:

```go
var systemctl = func(args ...string) (string, error) // runs: systemctl --user <args>
var loginctl  = func(args ...string) (string, error)
var journalctl = func(args ...string) (string, error) // runs: journalctl --user <args> --no-pager
```

Each runs the command with a 20-second timeout and returns its combined output.

**`serviceSupported()`** (called first by `daemonInstall`, `system.go:69`) runs
`systemctl --user show-environment`. When the command fails or `systemctl` is missing, it
returns this error, so that install stops before it copies the binary:

> The systemd user service manager does not answer. Log in as the user over SSH or on the
> console, then run `cue daemon install` again. Run `cue doctor` for more.

**`serviceInstall(bin, env)`** runs these steps in order. A failed step stops install with
its error, except step 7.

1. Make `~/.config/systemd/user` (mode `0755`).
2. Render the units with `systemdUnits`. Write each file to a temp file in the same folder
   with mode `0600`, then rename it over the unit file. The units hold the user's `PATH`
   and paths.
3. `systemctl --user daemon-reload`.
4. Check the unit loaded: `systemctl --user show -p LoadState cue-daemon.service` must
   print `LoadState=loaded`. When it does not, return an error that names the folder, and
   says that systemd reads user units from `$XDG_CONFIG_HOME/systemd/user` when
   `XDG_CONFIG_HOME` is set. cue does not read `XDG_CONFIG_HOME` (engineering 3).
5. `systemctl --user reset-failed cue-daemon.service cue-watchdog.service`. Ignore its
   error. A service in the start-limit state refuses `restart` until this runs.
6. `systemctl --user enable cue-daemon.service cue-watchdog.timer`, then
   `systemctl --user restart cue-daemon.service`, then
   `systemctl --user start cue-watchdog.timer`. `restart` also starts a daemon that does
   not run, so the first and the second install use the same steps (R5).
7. Read lingering with `loginctl show-user <uid> --property=Linger`. When the output is not
   `Linger=yes`, or the command fails, print the text below, and return `errNoLinger` after
   it prints the success line.

   > Lingering is off, so the daemon and its runs stop when your last login session ends.
   > Run: `sudo loginctl enable-linger <user>`

   `<user>` comes from `os/user.Current()`. A failed read counts as "off": the safe answer
   is to tell the user, and the command is harmless when lingering is already on.

Step 6 prints `Installed the daemon (<bin>) and the watchdog (every 5 minutes).`

**`daemonInstall`** (`system.go:68`) treats `errNoLinger` as follows: print the lingering
text, still wait for the daemon to answer (`system.go:91-97`), and return exit code 1. A
provisioning script sees only the exit code. `errNoLinger` is a package variable in
`system.go`. macOS never returns it. When the daemon does not answer in 5 seconds,
`daemonInstall` prints `See <serviceLogHint()>`, as it does now.

**`serviceUninstall()`**:

1. Run `systemctl --user show-environment`. When it fails, return the error of
   `serviceSupported`. cue then removes no file, because unit files that cue removes
   while the services run would leave both running with no unit.
2. `systemctl --user disable --now cue-daemon.service cue-watchdog.timer`. Ignore the error
   when the units do not exist, so that a second uninstall succeeds.
3. Remove the three unit files. Ignore "not exist".
4. `systemctl --user daemon-reload`, then
   `systemctl --user reset-failed cue-daemon.service cue-watchdog.service` (ignore errors).

`KillMode=process` makes `disable --now` stop only the daemon's main process. Shims and runs
keep running, as on macOS (`system.go:60`). Uninstall keeps the state folder, the binary
under `~/.local/share/cue/bin`, and lingering, and its text says so (R6).

**`serviceState()`** runs
`systemctl --user show cue-daemon.service -p LoadState -p ActiveState -p SubState -p Result`
and parses the output with a pure function `parseShow(out string) map[string]string`:

- `loaded` is `LoadState=loaded`.
- `running` is `ActiveState=active` and `SubState=running`.
- `failed` is `ActiveState=failed`. A unit that waits to restart has `ActiveState=activating`
  and is not `failed`.
- `detail` is
  `systemd    daemon loaded: <b>, running: <b>, failed: <b> · watchdog loaded: <b> · lingering: <yes|no>`.
  The label `systemd` has the same width as `launchd` on macOS, so the columns of
  `daemonStatus` line up (`system.go:149-152`).

**`watchdogState()`** runs
`systemctl --user show cue-watchdog.timer -p ActiveState -p NextElapseUSecRealtime`. `loaded`
is `ActiveState=active`. The detail is `cue-watchdog.timer active, next run <time>`, with the
next run left out when the property is empty.

**`serviceLogHint()`** returns
`journalctl --user -u cue-daemon.service -u cue-watchdog.service`.

**`signBinary`** stays `"", nil` (R5).

### 4. The daemon: logs

`daemon.New` (`daemon.go:69-73`) calls `openLog() (*log.Logger, error)` from the platform
file:

- `platform_darwin.go`: opens `paths.DaemonLog()` as today (mode `0600`, append) and returns
  `log.New(lf, "", log.LstdFlags)`.
- `platform_linux.go`: returns `log.New(os.Stderr, "", 0)`. No time prefix, because the
  journal adds one, and because a `<4>` prefix must be the first bytes of the line.

`cue daemon run` (`system.go:49`) prints `log: <daemon.LogTarget()>`. darwin returns
`paths.DaemonLog()`. Linux returns `stderr`.

The daemon logs the first line `cue daemon started, pid N` (`daemon.go:113`) as today.

**Secrets stay out of the log.** Members of the groups `adm` and `systemd-journal` can read
all users' journals on some distros (engineering 2.5). A test checks that the output and the
stderr of a `command:` secret never reach a log line. See Tests.

### 5. The daemon: alerts and notifications

`d.notify` (`daemon.go:534-547`) becomes the one place for an alert. New order:

1. `d.logf("%s%s: %s", alertPrefix, title, body)`. This runs on every call, **before** the
   `CUE_NO_NOTIFY` check and before the 10-minute deduplication. The log is the headless
   alert channel (R16), so it is not deduplicated.
2. Return when `CUE_NO_NOTIFY` is set.
3. Deduplicate the desktop notification per title and body for 10 minutes, as today.
4. `go func() { if err := send(title, body); err != nil { d.logf("notification failed: %v", err) } }()`.

`alertPrefix` is `""` on darwin and `"<4>"` on Linux. systemd reads the prefix when
`SyslogLevelPrefix=yes`, which is the default. The `notification failed` line has no prefix:
it is a log line, not an alert.

A body with a newline gives a second journal line at the default priority. This is
acceptable: no caller of `d.notify` passes a newline today, and the first line holds the
alert.

`send`, `Notify`, and the `--` guard exist from slice 1 (`internal/daemon/notify*.go`) and do
not change.

### 6. The watchdog

`cmdWatchdog` (`system.go:161-180`) changes in three ways.

**The decision moves to a pure function** in `system.go`:

```go
// watchdogAlert reports whether the watchdog alerts.
func watchdogAlert(stale, loaded, running, failed bool) bool {
	if failed {
		return true
	}
	if !loaded {
		running = !stale // the daemon runs by hand; only the heartbeat counts
	}
	return stale && !running
}
```

`failed` is always false on darwin (`service_darwin.go:77`), so macOS behaves as before.

**The message depends on the cause.** When `failed` is true, the message is
`The cue daemon service failed and systemd stopped restarting it. Run: cue doctor`. Otherwise
it is today's text (`system.go:174`).

**The alert goes to the log.** `cmdWatchdog` prints `daemon.AlertPrefix() + msg` to stdout
and then calls `daemon.Notify`. When `Notify` returns an error, it prints
`notification failed: <err>` to stdout. systemd puts stdout in the journal of
`cue-watchdog.service`, and the `<4>` prefix sets the priority. On darwin the prefix is
empty, so the line is the same as today; the added line appears only when `osascript`
fails. `daemon.AlertPrefix()` is a new exported function in `platform_*.go` that returns
`alertPrefix`.

`OnFailure=cue-watchdog.service` starts the watchdog at the moment the start limit trips.
The daemon unit has `StartLimitBurst=5` in 300 seconds, so the alert comes within seconds,
not at the next 5-minute tick.

### 7. The socket path check

`daemon.CheckSocketPaths() error` (new file `socketcheck.go`, no tag) checks the longest
socket path that cue creates: `protocol.ReportSock(paths.RunDir("rzzzzz"))`. A run ID is
`r` plus 4 characters (`internal/store/store.go:283`). It also checks `paths.ControlSocket()`.
A path of `limit` bytes or more fails, because `sun_path` holds the terminating NUL byte.
`limit` is a per-platform constant in `platform_*.go`: 104 on darwin, 108 on Linux
(`sockPathMax`).

The error names the limit, the path, its length, and the fix:

> The longest socket path is 112 bytes: /home/.../runs/rzzzzz/report.sock. The limit on
> Linux is 108 bytes. Set CUE_HOME to a shorter folder and run cue daemon install again.

`daemon.Run` calls it first (before `d.checkReboot()`, `daemon.go:114`) and returns the error,
so the daemon exits with this text, not with `bind: invalid argument`. `cue doctor` runs the
same function (Design 8). It runs on both platforms, with each platform's limit.

### 8. `cue doctor` on Linux

`cmdDoctor` (`system.go:184`) keeps its shape. After the watchdog check
(`system.go:204-205`), it calls `platformChecks(check)`, where `check` is the existing
closure. The closure type gets a name, `type checkFunc func(ok bool, what, detail string)`.
`doctor_darwin.go` has an empty `platformChecks`: macOS output does not change.

`doctor_linux.go` adds these checks, in this order. A name is at most 12 characters, as the
format `%-12s` needs (`system.go:192`).

| Name | Passes when | On failure, the detail says |
|---|---|---|
| `service` | `cue-daemon.service` is running | not loaded: `Run: cue daemon install`. `failed`: the last 5 lines of `journalctl --user -u cue-daemon.service -n 5`, then `Run: cue daemon install`. Other state: the state, and `Run: cue daemon install`. |
| `linger` | `Linger=yes` | `lingering is off; the daemon stops when you log out. Run: sudo loginctl enable-linger <user>` |
| `daemon.env` | not shown when the file is missing. When it exists: mode is `0600` | `<path> has mode <mode>. Run: chmod 600 <path>` |
| `socket path` | `daemon.CheckSocketPaths()` returns nil | the error text of Design 7 |
| `notifier` | With a graphical session: `notify-send` is on `PATH`. Without one: always passes. | `notify-send is missing. Install libnotify-bin (Debian, Ubuntu) or libnotify (Fedora, Arch).` Without a session, the passing detail is `no graphical session; alerts go to the journal only`. |
| `journal` | `journalctl --user -u cue-daemon.service -n 1` prints a line | `no entries for the daemon in your journal. Run: journalctl --user -u cue-daemon.service` |
| `journal disk` | `/var/log/journal/<machine-id>` exists | the one-time root fix (below) |

- A **graphical session** is `XDG_SESSION_TYPE` equal to `x11` or `wayland`, or `DISPLAY` or
  `WAYLAND_DISPLAY` set.
- The `journal disk` failure detail reads: `The journal is in memory, so a reboot deletes the daemon's log. As root, set Storage=persistent in /etc/systemd/journald.conf and run: systemctl restart systemd-journald`. journald creates `/var/log/journal/<machine-id>` only when it writes to disk;
  `/var/log/journal` alone is not enough (engineering 2.4). `<machine-id>` is the trimmed
  content of `/etc/machine-id`. A missing `/etc/machine-id` fails the check.
- `cue doctor` never prints the content of `daemon.env` or the environment of a unit.
- The checks `daemon`, `heartbeat`, `watchdog`, `claude-code`, `pin`, `job:*`, and
  `canaries` are shared, as today. The `watchdog` check now works on Linux through
  `watchdogState`.
- Each check reads its commands through the variables of Design 3, so tests replace them.

The row "Signing identity" of engineering 2.4 does not exist in `cmdDoctor` today. This
spec adds none.

### 9. The text that names a platform (R8)

Each place below changes. Where a text differs by platform, it moves behind the platform
files. Where one neutral text works, it stays shared.

| Place | Change |
|---|---|
| `system.go:60` (uninstall text) | `fmt.Println(uninstallText())`, with `uninstallText()` in the platform files. darwin: today's text. Linux: `Removed the daemon service, the watchdog service, and the watchdog timer. Runs that are in progress keep running. State stays in <root>, and so do the binary under ~/.local/share/cue/bin and lingering.` |
| `service_darwin.go:57-58` | Stays: it is in the darwin file. |
| `system.go:441` (`cmdHarnessInstall`) | `serviceRestartHint()` per platform. darwin: today's `launchctl kickstart` text. Linux: `systemctl --user restart cue-daemon.service`. |
| `system.go:49` (`cue daemon run`) | `daemon.LogTarget()` (Design 4). |
| `internal/tui/view.go:564` | The text becomes `Install it as a background service:  cue daemon install`. One neutral text for both platforms. |
| `internal/daemon/daemon.go:245-246` (cwd condition) | `"the daemon cannot read "+j.Cwd+": "+err.Error()+cwdHint`. `cwdHint` is today's parenthesis on darwin and `""` on Linux. |
| `system.go:27-28`, the comment of `installedBin` | The comment says "launchd agents cannot read ~/Documents" and stays: it is a comment, not output. |
| `serviceLogHint()` | Linux returns the `journalctl` command (Design 3). |

The places that other slices own are in Not in scope. `internal/cli/cli.go:1334` (the
`env:` line of the job template names `security add-generic-password`) is a slice 3 place.

### 10. Docs

Each slice updates the docs when it lands (R29).

- `README.md:66`, `:70`: the Daemon row says `launchd (com.cue.daemon, KeepAlive) on macOS,
  a systemd user service (cue-daemon.service) on Linux`. The Watchdog row says `launchd, every
  5 minutes` for macOS and `a systemd timer, every 5 minutes` for Linux.
- `README.md:188`: the install comment says `loads two launchd agents on macOS and installs
  three systemd user units on Linux`.
- `README.md:197-198`: the `~/Documents` and Full Disk Access paragraph starts with `On
  macOS,`.
- New short README section "On Linux" under the install steps. It lists: systemd with user
  services, lingering (`sudo loginctl enable-linger $USER`, and that install prints it), the
  journal commands for the daemon and the watchdog (R20), `journalctl --user ... -p warning`
  for alerts, `Storage=persistent` for a log that survives a reboot, `notify-send` for
  desktop alerts, and `~/.config/cue/daemon.env` (mode `0600`) for `env:` secrets. The
  section ends with "Linux is not supported yet: the sandbox and the guard come in later
  slices". It does not announce Linux.
- `docs/design.md:88`, `:92`: the Daemon and Watchdog rows name both service managers.
- `docs/design.md:834-853` ("Watchdog and doctor"): add the Linux rules: the `failed` state
  alerts at once, `KillMode=process`, `SuccessExitStatus=1`, the `<4>` alert priority, and
  the doctor checks of Design 8.
- `AGENTS.md`: the Build and test section lists `test/service-e2e.sh` and says that it needs
  `CUE_SERVICE_E2E=1` and a systemd user session.

The units and their reasons stay in `docs/specs/cue-7/engineering.md`. The full Linux
section of `docs/design.md` grows when slice 4 lands (R29).

### 11. CI and the end-to-end test

**Job `install` in `.github/workflows/ci.yml`**, on `ubuntu-latest`, for every pull request and
every push to `main`, with `timeout-minutes: 20`:

```yaml
  install:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod
      - run: go build -o bin/cue ./cmd/cue
      - run: CUE_SERVICE_E2E=1 test/service-e2e.sh
```

The job always runs on the hosted runner, also for `cue/` branches (`ci.yml:8-9`). The header
comment of `ci.yml` lists the job. The `paths-ignore` rule stays.

**`test/service-e2e.sh`** (`#!/bin/bash`, works with bash 3.2, no `mapfile`, no associative
arrays). It changes the real user's service folder, so it stops unless `CUE_SERVICE_E2E=1`
is set. Steps:

1. **No user manager.** Run `cue daemon install` before lingering is on. Expect exit 1 and the
   text `systemd user service manager does not answer`. Check that no file is in
   `~/.config/systemd/user` and that `~/.local/share/cue/bin/cue` does not exist (install
   stopped before the copy).
2. **Start the user manager.** `sudo loginctl enable-linger "$(id -un)"`. Export
   `XDG_RUNTIME_DIR=/run/user/<uid>` and
   `DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/<uid>/bus`. Wait up to 30 seconds for
   `/run/user/<uid>/systemd/private`. Do not wait for `systemctl --user is-system-running`:
   it exits non-zero for `degraded`, which is common on hosted runners (engineering 6.1).
3. Set a short `CUE_HOME` and `CUE_CONFIG` under `$(mktemp -d)`, so that the socket path check
   passes. Write the exec-harness fixture job `slow` (as `test/e2e.sh:135-143`) whose run
   sleeps 40 seconds.
4. Record the file list of `~/.config` and `~/.local` (`find ... | sort`) as `before`.
5. `cue daemon install`: exit 0, the daemon answers. `cue doctor`: the `service`, `linger`,
   `watchdog`, `socket path`, and `journal` checks pass. Skip nothing: a failed check fails
   the script. The `journal disk` and `notifier` checks may fail on the runner; the script
   asserts only that `cue doctor` prints them, and runs the other checks by name.
6. **Reinstall with a run in progress.** `cue resume job:slow`, `cue run job:slow --param n=1`.
   Record the PID of the run's shim from `cue show run:<id> --json` (`processes`). Run
   `cue daemon install` again. Check that the PID is alive and that the run is still
   `running`. Wait for the run to end `done`. Check that the journal of the daemon holds
   `re-adopted` (as `test/e2e.sh:153` checks the log).
7. **A kill.** `kill -9` the daemon's main PID (`systemctl --user show -p MainPID`). Check that
   the daemon answers again within 60 seconds (R4).
8. **A failed service.** Trip the start limit: kill the daemon's main PID with `SIGKILL`
   six times in 300 seconds. Check that the unit is `failed`, and that the journal of
   `cue-watchdog.service` holds a `<4>` line with `failed and systemd stopped`. Run
   `cue daemon install` to recover, and check that the daemon answers. Open question 7
   covers the case that this step is slow or flaky.
9. `cue daemon uninstall`. Check that the three unit files are gone and
   `systemctl --user is-enabled cue-daemon.service` fails. Run `uninstall` a second time: exit 0.
10. Compare the file list with `before`. The extra paths must match an exact list in the
    script: `~/.local/share/cue/bin/cue`, its folders, and the folders `~/.config/systemd/user`
    and `~/.config/systemd`. The state folder is under the temporary `CUE_HOME` and stays; the script
    checks that the store file is still there.

The script prints `ok` or `FAIL` for each step, as `test/e2e.sh` does, and exits non-zero on
any `FAIL`. It stops the daemon and removes its temporary folders on exit, also on failure.

## Security

The guard, the job policy, and the secret sources do not change. Nothing that the guard
refuses today becomes allowed. This slice adds no attack input to
`internal/guard/attacks_test.go`. Slice 4 adds the Linux inputs (engineering 4.4), among
them the write deny on `~/.config/systemd/user/**` that protects these unit files.

Points that touch security, each with a test:

- **The unit files are mode `0600`**, and the writes are atomic (temp file, then rename).
  A test checks the mode.
- **No secret reaches a unit or the log.** The unit holds only `PATH`, `HOME`, `CUE_HOME`,
  and `CUE_CONFIG`. `cue doctor` prints the mode of `daemon.env`, never its content. A test
  runs a `command:` secret that prints a marker, and checks that the marker is in no log
  line (engineering 2.5).
- **Quoting.** A `%`, `$`, `"`, or `\` in a path cannot change the meaning of a unit line, and
  a newline is refused. Golden tests cover each.
- **Until slice 4, Linux has no sandbox and no new guard rule.** A job on Linux is not
  contained as on macOS. The README says that Linux is not supported yet. This is the
  reason the slice does not announce Linux.
- **`cue daemon install` runs `systemctl`, `loginctl`, and `journalctl` by name from `PATH`.** It is a command that the user runs, not a job. No job policy
  changes.

## Tests

| File | Test | Platform |
|---|---|---|
| `internal/cli/units_test.go` | New `TestSystemdUnits`: golden text of the three units for a binary path with a space, `%`, `$`, `"`, and `\`, and with and without `CUE_HOME` and `CUE_CONFIG`. Assert `KillMode=process`, `OnFailure=cue-watchdog.service`, `SuccessExitStatus=1`, and `EnvironmentFile=-` with `%%`. | both |
| `internal/cli/units_test.go` | New: `systemdUnits` returns an error for a value with a newline, `\r`, or NUL. | both |
| `internal/cli/units_test.go` | `TestLaunchdPlists` is unchanged and still passes on both platforms. | both |
| `internal/cli/service_linux_test.go` | Replace `TestServiceOnLinux`. With fake `systemctl`, `loginctl`, and `journalctl`, and `HOME` set to a temp folder: install writes three files with mode `0600`; the commands run in the order of Design 3; a second install gives the same files and the same commands; a `LoadState` other than `loaded` returns the `XDG_CONFIG_HOME` error. | Linux |
| `internal/cli/service_linux_test.go` | New: `Linger=no` and a failed read both make install return `errNoLinger` after step 6. `serviceSupported` returns the "log in" error when `show-environment` fails. | Linux |
| `internal/cli/service_linux_test.go` | New: uninstall removes the files and runs `disable --now`, `daemon-reload`, `reset-failed`. With `show-environment` failing, it removes no file. A second uninstall returns nil. | Linux |
| `internal/cli/service_linux_test.go` | New: `parseShow` and `serviceState` for the states `active/running`, `activating/auto-restart`, `failed`, and `LoadState=not-found`. `signBinary` returns `"", nil`. | Linux |
| `internal/cli/system_test.go` (new) | New `TestWatchdogAlert`: a running service with a stale heartbeat does not alert; `failed` with a fresh heartbeat alerts; not loaded and a stale heartbeat alerts; not loaded and a fresh heartbeat does not alert. Also, a stopped service with a stale heartbeat alerts. | both |
| `internal/cli/doctor_linux_test.go` (new) | New: each check of Design 8, passing and failing, with fakes. `daemon.env` with mode `0644` fails and `0600` passes; the output holds the mode and never the file content. `notifier` fails with a session and no `notify-send`, and passes without a session. `journal disk` fails when the machine-id folder is missing. | Linux |
| `internal/cli/text_linux_test.go` (new) | New `TestLinuxTextHasNoMacWords`: render the install, uninstall, status, `serviceLogHint`, `serviceRestartHint`, and doctor texts (with fakes). Fail when the text holds `launchd`, `launchctl`, `Keychain`, `Full Disk Access`, `~/Documents`, `codesign`, `security`, or `daemon.log`. | Linux |
| `internal/cli/text_darwin_test.go` (new) | New: the darwin install, uninstall, and status texts hold no `systemd`, `journalctl`, or `loginctl`. | darwin |
| `internal/daemon/notify_test.go` (new) | New: `d.notify` writes the alert to the log before `CUE_NO_NOTIFY` returns, and before the deduplication: two calls with the same text give two log lines and, with a fake `send`, one notification. On Linux, the log line starts with `<4>`; on darwin it does not. A `send` that returns an error gives a `notification failed` log line. To fake `send`, use a package variable `sendFn = send`. | both |
| `internal/daemon/log_linux_test.go` (new) | New: `openLog` returns a logger that writes to stderr with no time prefix, and creates no file in `paths.Root()`. | Linux |
| `internal/daemon/log_darwin_test.go` (new) | New: `openLog` opens `daemon.log` with mode `0600`. | darwin |
| `internal/daemon/secrets_test.go` | New case: the output and the stderr of a `command:` secret are in no log line. | both |
| `internal/daemon/socketcheck_test.go` (new) | New: a short `CUE_HOME` passes. A `CUE_HOME` that makes `report.sock` reach the limit fails, and the error holds the limit, the length, and `CUE_HOME`. A path one byte under the limit passes. The limit differs by platform. | both |
| `internal/tui/view_test.go` or `drive_test.go` | The "daemon not running" screen holds `background service` and no `launchd`. Update any existing capture. | both |
| `test/service-e2e.sh` | Design 11. Runs in CI job `install`. | Linux |
| `.github/workflows/ci.yml` | The job `install` passes on the PR of this slice. | Linux |

Every existing test passes on macOS. `test/ci.sh` passes on macOS, and `go test ./...` passes
on Linux. `GOOS=darwin go vet ./...` and `GOOS=linux go vet ./...` pass.

The spec-draft run cannot build or run tests. The build runs them, and CI runs them again.

## Open questions

1. **The `linux` job is missing from `ci.yml` on `main`.** `docs/specs/cue-7.md` (section 10)
   asked slice 1 to add a `linux` job, and `.github/workflows/ci.yml` at the base commit has
   only the macOS `test` job. Suggestion: this slice adds the `install` job and also the
   `linux` job as `docs/specs/cue-7.md` section 10 gives it, if it is still missing when the
   build starts. A change to `.github/workflows/` may need a token scope that the build job
   does not have. If the push is refused, the build reports it, and the owner applies the
   YAML from this spec by hand.
2. **The unit folder when `XDG_CONFIG_HOME` is set.** Engineering 3 says that cue does not
   read `XDG_CONFIG_HOME`, and the units go to `~/.config/systemd/user`. systemd reads
   `$XDG_CONFIG_HOME/systemd/user` when the variable is set. Suggestion: keep the design,
   and make install fail with a clear error (Design 3, step 4). Following the variable
   would put the units in a folder that the guard of slice 4 does not deny.
3. **Alerts are logged on every call.** Design 5 writes an alert to the log each time, and
   deduplicates only the desktop notification. A harness that fails every minute would give
   a warning line every minute. Suggestion: log every call. The journal has its own size
   limits (R19), and an operator who reads the journal must see the real count.
4. **The `SuccessExitStatus=1` line on the watchdog.** Engineering 2.3 does not list it. It
   keeps an alert from marking the oneshot unit `failed`. Suggestion: add it. Remove it if
   the reviewer wants the unit state to show the alert as well.
5. **Does the user journal hold the daemon's lines?** `journalctl --user -u cue-daemon.service`
   shows a line only when the user can read the journal file that holds it. With
   `SplitMode=uid`, journald writes a user journal only for users with a login session on
   some distros, and system-wide lines go to `system.journal`, which needs the group `adm`
   or `systemd-journal`. The `journal` check and the e2e test find out on Ubuntu. Suggestion:
   if the runner shows a gap, the build keeps the check as designed, makes the failure text
   name the two groups, and adds the finding to `docs/design.md` under "Found while
   building". It does not add a log file (R19).
6. **The CI install job and unprivileged user namespaces.** Engineering 6.1 adds a `sysctl`
   step to the install job when the runner blocks user namespaces. That belongs to the
   sandbox probe, which is slice 4. Suggestion: this job has no `sysctl` step, and slice 4
   adds it with the probe.
7. **The step "a failed service" of `test/service-e2e.sh`.** The script must trip the start
   limit on a real runner. The design gives the build the choice of method. Suggestion: if
   it takes more than 3 minutes or makes the job flaky, move step 8 to a manual check, and keep
   the unit-level tests of `watchdogAlert` as the proof.
