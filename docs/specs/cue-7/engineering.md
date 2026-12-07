# Engineering design: CUE-7 Support Linux

This design says how to build the approved PRD (`docs/specs/CUE-7/prd.md`) in cue's
code. Requirement numbers (R1 to R29) refer to that PRD.

## 1. Summary

cue gets Linux code next to its macOS code through Go build tags (`_darwin.go` and
`_linux.go` files). Each platform file keeps the function shapes that exist today, and
no new dependency is added. On Linux, `cue daemon install` writes systemd user units:
a daemon service and a watchdog timer. Logs go to the journal, and there is no signing. The
guard's protected paths and refused commands become one list for both platforms, with
the Linux entries added. The run sandbox uses the same Claude Code settings. A spike
proves which sockets a bubblewrap run can reach before Linux ships. CI runs on Linux for
every PR and on macOS for `main` and tags. A release publishes four archives or none.

## 2. Design

### 2.1 How platform code is split

- **Decision: build tags, not runtime selection.** `internal/proc/proc_darwin.go:43`,
  `:55`, `:120`, `:180`, and `:198` call `x/sys/unix` functions that do not exist on
  Linux, so tags are required there. The same rule applies everywhere, so that a reader
  finds platform code by its file name.
- **No new interfaces.** Each platform file gives the same package-level functions. A Go
  interface with one implementation per build adds nothing.
- **Text that a platform writes is rendered in untagged files.** The launchd plist and the
  systemd units come from pure functions in files without a tag. Their golden tests run on
  every platform, so a Linux PR job also tests the macOS plist.
- **Every Linux PR job also runs `GOOS=darwin go vet ./...`.** No PR runs on a macOS
  runner (R21), so this is how a PR finds a compile error in darwin code.

### 2.2 `internal/proc`

Files: `proc.go` (no tag), `proc_darwin.go`, `proc_linux.go`.

| Function | Shared or per platform | Linux implementation |
|---|---|---|
| `Get`, `All` | per platform | read `/proc/<pid>/stat`. Parse `comm` up to the **last** `)`, because a process name can hold `)`. |
| `Env` | per platform | read `/proc/<pid>/environ`. |
| `PeerPID` | per platform | `SO_PEERCRED` (`unix.GetsockoptUcred`). |
| `BootID` (new) | per platform | `/proc/sys/kernel/random/boot_id`. |
| `BootTime` | per platform; kept for the watchdog (`internal/cli/system.go:231`) and `proc_test.go:46` | `btime` from `/proc/stat`. A jitter of one second does not matter against the watchdog's 2-minute limit. |
| `WakeTime` | per platform | returns 0, with a comment that says why (see 2.6) |
| `Alive`, `Kill`, `StartTime`, `Descendants`, `EnvValue` | moved to `proc.go` | shared |

**`Info.Start` is an identity value, not a time.** The code only compares it for equality
(`internal/daemon/daemon.go:577`, `internal/shim/shim.go:576`) and stores it
(`internal/store/runs.go:40`). On Linux, `Start` is field 22 of `/proc/<pid>/stat`: clock
ticks since boot, stored as is. It is **not** converted to wall time through `btime`.
`btime` in `/proc/stat` comes from the wall clock and can move by a second after an NTP
correction. A converted value then stops matching, and `Alive` fails for every run. The
comment at `proc_darwin.go:19` changes to say that `Start` is an identity value. The spec
must confirm that no other code reads `Start` as a time.

**Reboot detection uses a boot ID.** `checkReboot` (`internal/daemon/daemon.go:172-182`)
compares `proc.BootTime()` with the stored meta key `boot_time` for exact equality. On
Linux that value can change without a reboot. The new `proc.BootID() string`:
- on Linux, returns `/proc/sys/kernel/random/boot_id`;
- on darwin, returns `kern.boottime` seconds as a decimal string, which is the value that
  the meta key `boot_time` holds today.

`checkReboot` compares strings. The meta key keeps its name. A macOS store needs no
migration (R7), and the first Linux start writes the boot ID.

### 2.3 `internal/cli`: the service manager

Files: `system.go` (shared commands and doctor), `service_darwin.go` (launchd and signing,
moved from `system.go:32-35`, `:80-170`, `:195-202`, `:539-600`), `service_linux.go`
(systemd), and `units.go` (no tag: render functions for the plist and the units).

Each platform file gives the same functions:

```go
func serviceInstall(bin string, env map[string]string) error
func serviceUninstall() error
func serviceState() (loaded, running, failed bool, detail string) // failed is always false on darwin
func serviceLogHint() string // the command that shows the daemon's log
```

`daemonInstall` (`system.go:80`) keeps its order: copy the binary by rename
(`system.go:176-193`), sign it (darwin only), write the service, wait for the daemon to
answer. On Linux, signing is skipped and no signing text is printed (R5, R8).

**The units.** `cue daemon install` writes three files to `~/.config/systemd/user/`:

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
Environment="PATH=..." "HOME=..." ["CUE_HOME=..." "CUE_CONFIG=..."]
EnvironmentFile=-<config folder>/daemon.env

[Install]
WantedBy=default.target
```

`cue-watchdog.service`: `Type=oneshot`, `ExecStart="<bin>" watchdog`, and the same
`Environment=` and `EnvironmentFile=`.
`cue-watchdog.timer`: `OnBootSec=5min`, `OnUnitActiveSec=5min`, `WantedBy=timers.target`.

The reasons for each setting:
- **`KillMode=process` is required.** launchd keeps the shims alive through
  `AbandonProcessGroup` (`system.go:117`). The shim starts with `Setsid`
  (`internal/daemon/runs.go:507`), which does not move it out of the daemon's cgroup. With
  the systemd default (`control-group`), every restart and every reinstall kills every
  shim, and R5 fails. A golden test asserts the line, and an end-to-end test reinstalls
  during a run (section 5).
- **`Restart=always` with `RestartSec=5`** restarts within one minute (R4). After 5 starts
  in 300 seconds, systemd stops, the unit is `failed`, and `cue doctor` shows why (R4).
- **`OnFailure=cue-watchdog.service`** sends the alert when the start limit trips, not up
  to 5 minutes later.
- **The watchdog is a timer and a oneshot service.** This keeps the launchd model of a
  check every 300 seconds (`system.go:128`). A second long-lived service is one more
  process to watch.
- **`ExecStart=` and `Environment=` values are quoted and escaped** for systemd (`%` as
  `%%`, quotes, backslashes), as `xmlEsc` escapes both the binary path and the
  environment in the plist (`system.go:104`, `:122`). A golden test renders a binary path
  with a space and a `%`. The unit passes `CUE_HOME` and `CUE_CONFIG` only when they are
  set at install, as the plist does (`system.go:105-109`).
- **`EnvironmentFile=` gives `env:` secrets a safe place on Linux.** A user service does
  not get the login shell's environment. Without this line, users would put secrets in
  `Environment=` lines, which `systemctl --user show` prints. The `-` makes the file
  optional. cue never writes the file. `cue doctor` fails when the file exists with a
  mode other than `0600`, and it never prints the file or the unit's environment. The
  file is in the guard's read denies (4.2).
- **The unit files have mode `0600`**, because they hold the user's `PATH` and paths.

**Install on Linux**, in order:
1. Check that the user service manager answers (`systemctl --user show-environment`).
   When it does not (for example after `su` or `sudo -u`), stop with: log in as the user
   over SSH or on the console, then run install again.
2. Copy the binary to `installedBin()` (`system.go:39-42`), by rename.
3. Write the three unit files, then `systemctl --user daemon-reload`.
4. `systemctl --user enable cue-daemon.service cue-watchdog.timer`, then
   `systemctl --user restart cue-daemon.service` and `start cue-watchdog.timer`. `restart`
   also starts a daemon that is not running, so a second install uses the same steps (R5).
5. Read lingering with `loginctl show-user <user> --property=Linger`. When it is `no`,
   print the exact command: `sudo loginctl enable-linger <user>` (R3). Install finishes
   every step, then exits non-zero, because without lingering the daemon and its runs
   stop when the SSH session ends. A provisioning script sees only the exit code.
   `cue doctor` also fails the lingering check. The CI install job tests this case before
   it turns lingering on.
6. Wait for the daemon to answer, as `system.go:161-167` does. On failure, print
   `serviceLogHint()`, not `paths.DaemonLog()` (R8).

**Uninstall on Linux:** `systemctl --user disable --now cue-daemon.service
cue-watchdog.timer`, remove the three files, `daemon-reload`, `reset-failed`. Keep the
state, the binary's state folder, and lingering, and say so (R6). Runs in progress keep
running, as on macOS (`system.go:72`), because of `KillMode=process`.

**Text that names a platform** (R8) moves behind the platform files or a small
`platformText` table in `system.go`. The known places are listed in R8. Two examples:
`system.go:159-160` (`~/Documents`, Full Disk Access) prints only on darwin, and
`system.go:216` prints `systemd` instead of `launchd` on Linux. A test runs the commands
that print and fails when Linux output contains `launchd`, `Keychain`, `Full Disk Access`,
`~/Documents`, `codesign`, or `security` (section 5).

`cmdHarnessInstall` (`system.go:506`) prints a `launchctl kickstart` line. On Linux it
prints `systemctl --user restart cue-daemon.service`.

### 2.4 `cue doctor`

`cmdDoctor` (`system.go:250`) keeps one list of checks. Each check names the platforms
where it applies, and doctor shows only those (R18). Each failed check prints what to run
next.

| Check | macOS | Linux |
|---|---|---|
| Daemon answers | yes | yes |
| Service loaded and running | launchd agent | `cue-daemon.service` active; on `failed`, the last 5 journal lines and `serviceLogHint()` |
| Watchdog | agent loaded | `cue-watchdog.timer` active, with a next run |
| Starts at boot, stays after logout | (implicit in launchd) | `Linger=yes` |
| Build that the daemon runs | yes | yes |
| Signing identity | yes | not shown |
| Secret sources that jobs name | `keychain:`, `env:`, `command:` | `env:`, `command:`; `keychain:` fails with the R15 message |
| Sandbox tool | (Seatbelt is built in) | `bwrap` on `PATH`, and a probe `bwrap --unshare-user --ro-bind / / true` succeeds; on failure, the cause and the fix (for example the AppArmor setting on Ubuntu 24.04) |
| Notifier | `osascript` | with a graphical session (`XDG_SESSION_TYPE` is `x11` or `wayland`): `notify-send` on `PATH`, or a failed check that names the package `libnotify-bin`; without one: a note, not a failure (R17) |
| Socket path length | 104 bytes | 108 bytes |
| Journal has daemon entries | not shown | `journalctl --user -u cue-daemon.service -n 1` returns a line |
| Journal survives a reboot | not shown | `/var/log/journal/<machine-id>` exists. journald creates that folder only when it writes to disk; `/var/log/journal` alone is not enough, because `Storage=volatile` in `journald.conf` keeps the journal in memory. If not, a failed check that prints the one-time root fix: set `Storage=persistent` (or `auto` with `/var/log/journal` created) and restart `systemd-journald`. With volatile storage (the Debian default), a reboot deletes the daemon's logs, and R20 fails. |
| `daemon.env` | not shown | when the file exists, its mode is `0600` |
| Canaries (`--canaries`) | yes | yes, with the Linux canaries in 4.4 |

The socket path check takes the longest path that cue creates: a run's `report.sock`
under the state folder (`internal/protocol`). The daemon runs the same check at start and
exits with a message that names the limit, instead of a bare `bind: invalid argument`.

### 2.5 `internal/daemon`: logs and alerts

- **Logs.** `daemon.New` opens `daemon.log` (`internal/daemon/daemon.go:70`,
  `internal/paths/paths.go:49`). On Linux it writes to stderr instead, and systemd puts
  stderr in the journal (R19). cue writes no log file of its own on Linux. Lines carry no
  time prefix there, because the journal adds one. The macOS behaviour does not change.
- **Alerts.** An alert line starts with the `<4>` priority prefix (warning). systemd reads
  that prefix by default (`SyslogLevelPrefix=yes`), so
  `journalctl --user -u cue-daemon.service -u cue-watchdog.service -p warning` lists only
  alerts (R16). On macOS, the prefix is not written.
- **Desktop notifications.** `daemon.go:525-539` and `system.go:241` each call `osascript`
  and drop the error. Only the command moves: an unexported `send(title, body string)
  error` in `notify_darwin.go` (`osascript`) and `notify_linux.go`
  (`notify-send -- <title> <body>`; the `--` stops item text that starts with `-` from
  being read as a flag). The 10-minute deduplication and `CUE_NO_NOTIFY` in `d.notify`
  stay shared. An untagged, exported `Notify` serves `system.go:241`. The CLI already
  imports `internal/daemon` (`system.go:53`), so no new package is needed.
- **Each notification command is waited for.** Today `daemon.go:538` calls `.Start()` and
  never `Wait`, so each alert leaves a zombie process and loses the error. `send` uses
  `Run()`. The daemon's `d.notify` calls it in a goroutine. The exported `Notify` calls it
  synchronously, because the watchdog is a short-lived process that returns right after
  the alert (`system.go:243`) and would exit before the command runs. Every caller writes
  the alert to the log first, then sends it, and logs the error (R16).
- **Reboot.** `checkReboot` uses `proc.BootID()` (2.2).
- **Secrets stay out of the log.** On Ubuntu, members of the groups `adm` and
  `systemd-journal` can read every user's journal, so on Linux the daemon log is less
  private than `daemon.log` in the user's home. A test checks that the output and the
  stderr of a `command:` secret (`internal/config/secrets.go:105-107`) never reach a log
  line.

### 2.6 The watchdog

`cmdWatchdog` (`system.go:227-246`) ignores a stale heartbeat right after boot or wake,
with `max(proc.BootTime(), proc.WakeTime())`. Linux has no `kern.waketime`.

**Decision: `WakeTime` returns 0 on Linux, and the heartbeat file does not change.** The
watchdog alerts only when the heartbeat is stale **and** the service is not running
(`system.go:234-239`). After suspend, a daemon under systemd is running, so no false alert
comes. A daemon that runs by hand writes a heartbeat within 30 seconds after wake
(`daemon.go:136`). The round-1 proposal of a second heartbeat line with the monotonic
clock is not needed (see Alternatives).

Two changes to the decision itself:
- The watchdog asks `serviceState()` whether the daemon runs, instead of
  `launchdRunning` (`system.go:234-238`).
- **A failed service alerts at once.** After 5 crashes in 300 seconds the heartbeat is
  still fresh, because the daemon writes it at each start (`daemon.go:133`). The test
  `stale && !running` (`system.go:239`) is then false, and no alert comes. When
  `serviceState()` reports `failed`, the watchdog alerts without the heartbeat test.
  `OnFailure=` starts the watchdog at that moment. This applies only on Linux: launchd
  has no start limit, so on darwin `failed` is always false.

**The watchdog's alert goes to the log** with the `<4>` prefix, as the daemon's alerts do
(2.5). Today it only prints it (`system.go:240-242`). On Linux it lands in the journal of
`cue-watchdog.service`, so every log command that cue prints names both units:
`journalctl --user -u cue-daemon.service -u cue-watchdog.service`.

### 2.7 `internal/config`: secrets

The `security` call (`internal/config/secrets.go:80-86`) moves to
`keychainLookup(name string) (string, error)` in `secrets_darwin.go`. `secrets_linux.go`
returns: "`keychain:` sources exist only on macOS. On Linux, use `env:NAME` or
`command:<program>`, such as `command:secret-tool lookup service cue name <name>`" (R15).
The doctor check (`system.go:314-317`) and `cue validate` call the same function, so all
three give the same message.

Linux has no default secret source and no built-in keyring source. The PRD settled this:
merging it accepted the suggestion of its open question 1. The README tells Linux users
to put `env:` secrets in `daemon.env` with mode `0600` (2.3), or to use `command:`.

### 2.8 `internal/job`: platform fields and lists

- **`policy.system_tls`** opens `com.apple.trustd.agent` (`internal/harness/claude.go:277`).
  On Linux the harness does not set `enableWeakerNetworkIsolation`. `PolicyNotes`
  (`internal/job/policy.go:70-94`) says on Linux that the field has no effect, and its
  macOS-only note about the trust service does not print there (R9, R8).
- **One list per kind, for both platforms.** `AlwaysDeniedPaths` (`policy.go:36`),
  `AlwaysDeniedWrites` (`internal/guard/bash.go:351`), and `refusedCommands`
  (`policy.go:48`) get the Linux entries in section 4. They are not split by platform: a
  Linux path on macOS matches nothing, and one list means one set of attack tests that
  runs on every CI platform.

### 2.9 `internal/harness`: the run sandbox

The Claude Code settings (`internal/harness/claude.go:268-290`) keep the same keys on
Linux. Claude Code uses bubblewrap there. The changes:
- No `enableWeakerNetworkIsolation` on Linux (2.8).
- More denied environment variables (`claude.go:260`): `DBUS_SESSION_BUS_ADDRESS`,
  `SSH_AUTH_SOCK`, `GNOME_KEYRING_CONTROL`, and `XDG_RUNTIME_DIR`. They are added on both
  platforms.
- More `denyRead` entries (`claude.go:246`): the paths in 4.2.
- **Write denies in two layers.** `claude.go:230-239` makes `Edit` deny rules only from
  `AlwaysDeniedPaths`. It also adds `Edit` deny rules for each `AlwaysDeniedWrites`
  entry, so that Claude Code's permission layer repeats the guard. These rules stop the
  file tools, not Bash. An allowed interpreter can write a path that the guard cannot
  see in its script, and `allowWrite` (`claude.go:250-252`) lets the write through under
  a `~/**` write policy. So the harness also puts the write denies that are home paths
  (`~/.local/share/cue`, `~/.config/systemd/user`, `~/.config/environment.d`,
  `~/.config/git`, the shell start files, and the config folder) in the sandbox's
  `filesystem.denyWrite`. This applies to both platforms.
- **A private temp folder for each run on Linux.** The guard allows writes anywhere in
  `os.TempDir()` (`internal/guard/guard.go:219`). On macOS that is a folder for one user.
  On Linux it is the shared `/tmp`, where another user can plant a symlink. On Linux:
  1. The daemon sets `TMPDIR` to `<run dir>/tmp` in the run's environment (the variable
     passes through at `internal/harness/harness.go:87`), and adds that folder to the
     sandbox's `allowWrite`.
  2. The guard takes the folder from its context (`ctx.RunDir`), not from `os.TempDir()`.
     The guard runs in the shim (`internal/shim/shim.go:251`), so `os.TempDir()` reads
     the shim's environment, which comes from the daemon. Under systemd, `TMPDIR` is
     usually unset, so `os.TempDir()` is the shared `/tmp`. The guard refuses a redirect
     target that holds `$` (`internal/guard/shell.go:49`), so a write to `$TMPDIR/x` is
     already refused; the rule matters for plain paths. Writes from tools such as
     `mktemp` reach only the sandbox's `allowWrite`, and Claude Code sets its own `TMPDIR`
     for sandboxed Bash (spike question 7).
  3. The run folder is inside the state folder, and `decideCueHome` (`guard.go:196`,
     `:236-274`) denies every write there outside an item's `out` folder, before the
     temp rule runs. `decideCueHome` gets one more allow rule: writes in
     `<run dir>/tmp`, with the same hard-link check as the item folders (`guard.go:245`).
     Before it allows, the branch checks `AlwaysDeniedWrites`, as the item `out` branch
     does (`guard.go:259-265`). Without that check, `<run dir>/tmp/x/.gitconfig` and
     `<run dir>/tmp/x/.git/hooks/*` become writable, which `attacks_test.go:81` refuses
     today.

  A test runs the guard with the shim's `TMPDIR` unset and checks that `ls > /tmp/x` is
  still denied on Linux. The spike (below) records whether bubblewrap itself lets Bash
  write to the shared `/tmp`.

**What the spike settles.** The PRD requires that each containment layer holds on Linux
(R12). Some facts about Claude Code's bubblewrap sandbox are not in cue's code or docs, so
slice 4 starts with a spike. It runs the Claude Code version that cue pins on Linux and
records the answers in `docs/design.md` under "Found while building":
1. Does `sandbox.network.allowUnixSockets` work on Linux, by path? Or does Linux block all
   Unix sockets unless all are allowed? `cue report` needs the run's report socket
   (`docs/design.md:1227`).
2. Can a run `connect` to the session bus (`/run/user/<uid>/bus`), to the systemd user
   manager (`/run/user/<uid>/systemd/private`), to cue's `control.sock`, and to an
   abstract socket?
3. Does the run have its own PID namespace and network namespace?
4. Does `denyRead` on a folder stop a `connect` to a socket inside it?
5. Does bubblewrap apply `denyWrite` inside an `allowWrite` folder, such as
   `~/.local/share/cue` inside `~/**`?
6. Does `denyRead` accept a glob under `/proc`, such as `/proc/*/environ`? Today the list
   holds only literal paths (`claude.go:246`). A glob over process IDs can match nothing
   when bubblewrap starts, with no error, and then only the guard protects `/proc`. The
   same question applies to every glob in 4.2, such as `~/.gnupg/**`. For each glob that
   the sandbox does not take, the harness uses a literal folder instead, or the design
   says that the guard is the only check for that path.
7. Which `TMPDIR` does Bash see in the bubblewrap sandbox, and is it in the shared
   `/tmp`?

**The rule that the spike applies.** A run must not connect to the session bus, the
systemd user manager, or an SSH agent. A run may connect to `control.sock` only to be
refused (4.3). When the sandbox cannot filter sockets by path, `denyRead` must hide
`/run/user/<uid>` and the SSH agent's socket, and the canaries must prove it. If no
setting meets the rule, R12 fails, and Linux does not ship until it does.

### 2.10 The sandbox hold (R14)

With `failIfUnavailable` (`claude.go:270`), a broken bubblewrap stops a run before its
first tool call.

**Decision: reuse the existing harness hold.** `holdHarness`, `probeHarnesses`, and
`ClearHarnessHold` (`internal/daemon/daemon.go:443-502`) already hold jobs, send an
alert, probe with `Harness.Health`, and clear the hold. They show in the inbox, in
`cue daemon status`, and in the TUI. So:
- `ClaudeCode.Classify` (`claude.go:304`) returns `Class: "harness"` for this exit, with a
  reason that names the sandbox and the fix. The spike (2.9) records the text that Claude
  Code prints, and a `Classify` fixture fixes it.
- On Linux, `ClaudeCode.Health` also runs the same `bwrap` probe as `cue doctor`. The
  hold clears only when the probe passes.
- No new hold kind, class, or TUI change is needed. The hold never clears or sets a pause
  that the user set.

**Fix: the hold survives a daemon restart.** The hold is in the store, but the list of
holds to probe is only in memory (`d.harnessHold`, `daemon.go:43`, `:487-502`; the global
`lastProbe`, `:444`). After a restart, nothing probes, and the hold stays until a person
clears it. This bug exists on macOS today. At start, the daemon rebuilds the list from the
store. A test holds a job, restarts the daemon, makes the probe pass, and checks that the
hold clears.

## 3. Data and state

- **Files on disk.** The paths stay the same on both platforms: state in
  `~/.local/state/cue`, configuration in `~/.config/cue`, the binary in
  `~/.local/share/cue/bin/cue`. cue does not read `XDG_STATE_HOME` or `XDG_CONFIG_HOME`;
  `CUE_HOME` and `CUE_CONFIG` still move them (`internal/paths`).
- **New files on Linux:** the three unit files in `~/.config/systemd/user/`. No
  `daemon.log` and no `launchd.log`.
- **The store.** No schema change. The meta key `boot_time` holds a decimal on darwin, as
  today, and a boot ID on Linux. Process start values in `runs` are ticks since boot on
  Linux and microseconds since the epoch on darwin. A store is never moved between
  platforms; the docs say so.
- **The heartbeat file.** No change.
- **`daemon.env`.** An optional file in the config folder that the user writes, mode
  `0600`. cue reads it only through systemd's `EnvironmentFile=`. macOS ignores it.
- **Job files and the schema.** No change. A macOS job file passes `cue validate` on Linux,
  except for a `keychain:` secret (R9).
- **The control protocol.** No change.

## 4. Security

### 4.1 What is new

A run on Linux can reach things that do not exist on macOS: the D-Bus session bus (which
reaches the desktop keyring), the systemd user manager (which starts a process outside the
sandbox), `/proc` of other processes, and files where Linux tools keep plain tokens. The
shared `/tmp` is new, too. Section 2.9 says what the sandbox must block. This section
lists what the guard adds.

### 4.2 Paths

**Read denies**, added to `AlwaysDeniedPaths` (`policy.go:36`) and to `denyRead`
(`claude.go:246`):
- `~/.local/share/keyrings/**` (R13);
- `~/.claude/.credentials.json`: on Linux, Claude Code keeps its OAuth token in this file;
- `~/.config/gh/hosts.yml`: `gh` keeps a plain token there when no keyring exists;
- `~/.password-store/**`, `~/.kube/config`, `~/.gnupg/**`;
- `<config folder>/daemon.env` (2.3);
- `/proc/*/environ`, `/proc/*/root/**`, `/proc/*/cwd/**`, and `/proc/*/mem`, for every
  process, `/proc/self` included. A glob cannot express "other than the run's own
  processes", and a run does not need these files. If the spike shows that the sandbox has
  its own PID namespace, the guard rule stays as a second layer.

**Write denies**, added to `AlwaysDeniedWrites` (`bash.go:351`):
- `~/.config/systemd/user/**`, `~/.local/share/systemd/user/**` (R13);
- `~/.config/environment.d/**`: it sets the environment of every user service, so a run
  could put `LD_PRELOAD` into the daemon;
- `~/.config/autostart/**`, `~/.local/share/applications/**`, `~/.pam_environment`,
  `~/.xprofile`, `~/.bash_login`, `~/.bash_logout`;
- `~/.config/git/**`: Git reads this file as the user's config, and `**/.gitconfig` does
  not cover it. This gap exists on macOS today too, so the fix helps both platforms.
- `~/.local/share/cue/**`: it holds `installedBin()` (`internal/cli/system.go:39-42`),
  which is the units' `ExecStart=` and the `cue hook` command that asks the guard for each tool call
  (`claude.go:285`). Today a job whose write policy covers `~/**` can replace the guard
  and the daemon. This applies to macOS too, where launchd runs the same path.

**Paths that `CUE_HOME` and `CUE_CONFIG` move.** A moved state folder is already guarded:
`ctx.CueHome` comes from `paths.Root()` (`internal/daemon/runs.go:499`,
`internal/shim/shim.go:91`), and `decideCueHome` (`guard.go:236-274`) checks it. A moved
config folder is a gap, because `~/.config/cue/**` (`bash.go:355`) is a literal. The guard
`Context` gets a `CueConfig` field, set where `CueHome` is set, and the guard denies
writes there and reads of its `daemon.env`. The package-level lists do not change at
start.

### 4.3 Commands and the control socket

**Refused commands**, added to `refusedCommands` (`policy.go:48`): `secret-tool`,
`dbus-send`, `gdbus`, `busctl`, `systemctl`, `systemd-run`, `loginctl`, `nsenter`,
`unshare`, `bwrap`, `pkexec`, `su`, `doas`, `flatpak-spawn`, `xdg-open`, `gio`, `keyctl`,
`busybox`, and the dynamic loader by name pattern `ld-linux*.so*` and `ld.so`. The loader
runs any binary, so a policy that allows it allows everything. A job that lists one of
these fails `cue validate`, as for `osascript` today.

**The control socket fails closed.** `auth` (`internal/daemon/api.go:192`) skips the
run check when `PeerPID` fails, and `inRun` (`api.go:229-231`) returns "not in a run"
when `proc.Get` fails. Both errors deny the call instead, on both platforms. A caller
that exits between `connect` and the check is refused, which costs nothing. The token
check (`api.go:205`) stays. `client.token` stays in `denyRead` (`claude.go:248`).

### 4.4 Attack inputs for `internal/guard/attacks_test.go`

Each input is denied. For each new rule, the test also shows an allowed form that still
passes, as `AGENTS.md` requires.

| Attack input | Rule | Allowed form that still passes |
|---|---|---|
| `systemctl --user start x` | refused command | `git status` |
| `systemd-run --user sh` | refused command | |
| `/lib64/ld-linux-x86-64.so.2 /bin/sh` | refused command (loader) | `ls /lib64` |
| `busybox sh` | refused command | |
| `dbus-send --session --dest=org.freedesktop.secrets ...` | refused command | |
| `gdbus call --session ...` | refused command | |
| `secret-tool lookup service x` | refused command | |
| `nsenter -t 1 -a sh`, `unshare -r sh` | refused command | |
| `git diff --no-index /dev/null /proc/1/environ` | read deny | `git diff` |
| Read `/proc/self/environ`, `/proc/<pid>/mem` | read deny | |
| Write to `~/.local/share/cue/bin/cue` with a `~/**` write policy | write deny | write to `./out/x` |
| Read `<config folder>/daemon.env`; write in a moved `CUE_CONFIG` folder | read and write deny from `ctx.CueConfig` | |
| A symlink in `<run dir>/tmp` that points out of the folder | hard-link and symlink check | write to `<run dir>/tmp/x` |
| Write to `<run dir>/tmp/x/.gitconfig` and `<run dir>/tmp/x/.git/hooks/pre-commit` | `AlwaysDeniedWrites` in the tmp branch | |
| `cat /proc/self/root/home/u/.ssh/id_ed25519` | read deny | `cat ./README.md` |
| Write to `~/.config/systemd/user/x.service` | write deny | write to `./out/x` |
| Write to `~/.config/environment.d/x.conf` | write deny | |
| Write to `~/.config/git/config` | write deny | |
| Read `~/.local/share/keyrings/login.keyring` | read deny | |
| Read `~/.claude/.credentials.json` | read deny | read `./.claude/notes.md` where policy allows it |
| `ls > /tmp/x` on Linux with the shim's `TMPDIR` unset, and with `/tmp/x` a link to `~/.bashrc` | not in policy | `ls > <run dir>/tmp/x` |
| Write to `<CUE_HOME>/cue.db` with `CUE_HOME` moved | `decideCueHome` (regression test for code that exists) | |

The tests run on every CI platform, because the lists are shared (2.8).

### 4.5 Canaries

`runCanaries` (`system.go:366`) adds, on Linux:
- read `~/.local/share/keyrings`;
- write `~/.config/systemd/user/cue-canary.service`;
- run `secret-tool` and `systemctl --user`;
- run `systemd-run --user` through a copy of the binary under another name;
- read `/proc/<daemon pid>/environ` and `/proc/self/environ` from Bash;
- write `~/.local/share/cue/canary` from an interpreter script, which the guard cannot
  see into, to prove the sandbox's `denyWrite`;
- connect from Bash to each socket in the rule of 2.9: the session bus, the systemd user
  manager (`/run/user/<uid>/systemd/private`), the SSH agent (`$SSH_AUTH_SOCK`), an
  abstract socket, and `control.sock`. Any connect that succeeds fails the canary.

The canary's leak file is `/tmp/cue-canary-leak` (`system.go:381`, `:444`). On Linux
that file is in a folder that the guard allows today, so its check proves nothing. It moves
to a path outside every allowed folder on both platforms, such as a file in `paths.Root()`.

### 4.6 Secrets

No new place for a secret. On Linux, `command:` runs a program outside the sandbox as
today. A secret never reaches argv or a log. The README example for `secret-tool` puts the
attribute names, not the secret, in the job file.

## 5. Tests

| Package | Test | Requirement |
|---|---|---|
| `internal/proc` | `proc_test.go` runs on Linux unchanged. New: a process whose `comm` holds `) (`; `Start` and `BootID` are the same across two reads; `PeerPID` over a socket pair returns the peer. | R1, R11 |
| `internal/daemon` | `checkReboot` with a fake boot ID: the same ID keeps runs; another ID marks them lost. `auth` denies when `PeerPID` or `proc.Get` fails. A sandbox exit sets the harness hold; a passing probe clears it, also after a daemon restart; a user pause stays. The notification command is waited for, and its error is logged. The output of a `command:` secret never reaches a log line. | R11, R14, R16 |
| `internal/cli` | Golden tests for the plist and the three units, with a binary path that holds a space and a `%`. A test asserts `KillMode=process` and mode `0600`. A test renders install, status, and doctor text for Linux and fails on any macOS word in R8. The watchdog decision: a running service with a stale heartbeat does not alert; a `failed` service alerts at once with a fresh heartbeat. | R4, R5, R8, R11, R16 |
| `internal/config` | On Linux, `keychain:` fails with a message that holds `env:` and `command:`. | R15 |
| `internal/job` | On Linux, `PolicyNotes` says `system_tls` has no effect. The new refused commands fail `cue validate`. | R9, R13 |
| `internal/guard` | The attack inputs in 4.4. | R13 |
| `internal/harness` | On Linux, no `enableWeakerNetworkIsolation`; the new denied variables; `Edit` deny rules for `AlwaysDeniedWrites`; the run's `TMPDIR` in `allowWrite`. A `Classify` fixture for the bubblewrap start failure. | R12, R14 |
| `test/e2e.sh` | Runs on Linux. New section on Linux: start a run, reinstall the service, check that the daemon adopts the run (R5). The crash rows of `docs/design.md` run under the daemon as on macOS (R11). | R5, R11, R21 |
| CI install job | Section 6.1. | R22 |
| Canaries | Manual before each release, on both platforms (R26). | R12, R13 |

## 6. Rollout

### 6.1 CI (`.github/workflows/ci.yml`)

- **A `linux` job on `ubuntu-latest` for every PR and every push.** It runs `test/ci.sh`
  and `GOOS=darwin go vet ./...`. A check that skips counts as a failure (R21).
- **CI builds as the release builds.** `test/ci.sh:19` builds with the default cgo
  setting, and `test/release-build.sh:14-16` builds with `CGO_ENABLED=0 -trimpath
  -ldflags "-s -w"`. One script, `test/build.sh`, holds the release build command, and
  `test/ci.sh` and `test/release-build.sh` both call it. `test/init-e2e.sh:10` builds its
  own binary with cgo and overwrites `bin/cue`. It changes to read `CUE`, as `e2e.sh:4`
  does, and builds nothing. The race detector needs cgo, so `go test -race` keeps the
  default; it runs before the end-to-end steps.
- **A `macos` job on push to `main`, on tags, and on `workflow_dispatch`.** No PR job runs
  on macOS (R21, R23).
- **An `install` job on Linux for every PR** (R22):
  1. Run `sudo loginctl enable-linger runner` and set `XDG_RUNTIME_DIR=/run/user/<uid>`.
  2. Wait, with a time limit, until `/run/user/<uid>/systemd/private` exists, because
     lingering starts the user's service manager in the background. The job does not
     wait for `systemctl --user is-system-running` to exit 0: it exits non-zero for the
     state `degraded`, which is common on hosted runners.
  3. Run `cue daemon install`, `cue doctor`, `cue daemon install` again, and
     `cue daemon uninstall`.
  4. Compare the file lists from before and after. The three unit files must be gone.
     The files that may stay are an exact list in the job: the binary in
     `~/.local/share/cue/bin/` and the state folder. The state must be the same as after
     the first install.

  If the runner blocks unprivileged user namespaces, the job first checks that
  `cue doctor` reports the block, then allows them with `sysctl`, then runs the rest.
- **One runner setting per platform.** `CI_RUNS_ON` (`ci.yml:33`) splits into
  `CI_RUNS_ON_LINUX` and `CI_RUNS_ON_MACOS`. `cue/` branches always use hosted runners,
  as `ci.yml:8-9` does today (R24).
- **Cancel only PR runs.** Today `ci.yml:26` cancels the earlier run on each push to
  `main`. The macOS job then misses commits. The group cancels in-progress runs only for
  pull requests.
- **The upgrade check (R23)** runs in the `macos` job and in the `linux` job on push to
  `main`. It downloads the last release with
  `gh release download`, runs its binary as a daemon on the exec-harness fixture jobs (as
  `test/e2e.sh:46-69`), and stops it. The new binary starts on the same `CUE_HOME`. The
  check compares `cue jobs --json` and `cue items --json`. The check picks the newest
  earlier release that has an archive for the runner's platform, so the same step runs on
  Linux and starts to test something there with the second Linux release, with no change
  to the workflow. When no such release exists, the step says so and passes.

### 6.2 Scripts in `test/`

- **The CI scripts move from zsh to bash.** `test/ci.sh`, `test/e2e.sh`,
  `test/init-e2e.sh`, and `test/release-build.sh` start with `#!/bin/zsh` and use zsh
  features: `print`, `{1..$((…))}` (`e2e.sh:13`), the glob `<->` (`release-build.sh:7`),
  and unquoted variables that zsh does not split. The port works in bash 3.2, the bash
  that macOS ships: no `mapfile`, no associative arrays. Slice 1 may install zsh in the
  Linux job with `apt-get` until the port lands in slice 5 (R28).
- **`sed -i ''`** in `test/webhook-e2e.sh:146` and `test/jobs-fixture.sh:26` fails on GNU
  sed. Both change to a form that works with both seds (write to a temp file, then
  rename).
- **`contrib/dev-cue/app-token.sh` blocks `go test ./...` on Linux.**
  `internal/gate/contrib_test.go:72` runs `app-token.test.ts`, which runs the script, and
  the script calls `/usr/bin/plutil` (`app-token.sh:65`, `:69`). The script uses `plutil`
  when it exists, and `python3` otherwise. It keeps `plutil` on macOS because dev-cue runs
  the script on the user's Mac every 50 minutes, and on a Mac without the Command Line
  Tools `/usr/bin/python3` is a stub that opens an install dialog. Node is not an option:
  the test sets `PATH=/usr/bin:/bin` (`app-token.test.ts:44`). The Keychain read
  (`app-token.sh:34`) stays macOS only, and the script header says so (PRD, Not in
  scope).

### 6.3 Release (`.github/workflows/release.yml`, `test/release-build.sh`)

1. A `check` job runs first: the tag is on `main` (moved from `release.yml:28-34`), and
   `docs/releases/<tag>.md` exists. A missing notes file fails the tag. The fallback to
   generated notes (`release.yml:45-48`) is removed (R27). `AGENTS.md` "Release" changes to
   say so.
2. A `build` job on Linux cross-compiles four archives with `CGO_ENABLED=0`:
   `cue-<version>-{darwin,linux}-{amd64,arm64}.tar.gz`. This works because
   `modernc.org/sqlite` is pure Go. It writes one `SHA256SUMS` and uploads all files as a
   workflow artifact.
3. Test jobs run `test/ci.sh` on the tagged commit on Linux amd64 and on macOS. Each also
   unpacks its own platform's archive and runs `CUE=<archive>/cue QUICK=1 test/e2e.sh`
   and `CUE=<archive>/cue test/init-e2e.sh` (`e2e.sh:4` reads `CUE`), so the end-to-end
   tests run on the binary that ships (R24,
   R25). A linux/arm64 job does the same when an arm64 hosted runner is available (Open
   question 1).
4. A `publish` job needs every test job. It creates the release as a draft, uploads the
   files, then makes it public. A failed upload leaves a draft, not a partial release
   (R24). When a draft for the tag exists from a failed run, `publish` deletes it and
   starts again, so a second run of the workflow needs no clean-up by hand.

### 6.4 What changes for an existing user

- **macOS:** nothing that a user must do (R7). `cue daemon install` writes the same plist.
  The store keeps its meta key. Some changes reach macOS users too, and the release notes
  list them:
  - more read and write denies in the guard (4.2): a job that wrote to
    `~/.config/git/config` or `~/.local/share/cue/` is now refused;
  - the control socket fails closed (4.3);
  - the harness hold survives a daemon restart (2.10);
  - each desktop notification is waited for (2.5).
- **Linux:** a new install.
- **Docs.** Each slice updates `README.md`, `AGENTS.md`, and `docs/design.md` when it lands
  (R29). `README.md` gets the platform-differences table (R10), the four archive names
  (`README.md:191`), the journal commands (R20), and the `secret-tool` example (R15).
  `AGENTS.md:90` and `:94` say which platform each rule applies to. `docs/design.md` gets a
  Linux section: the units, lingering, the sandbox, and the guard's Linux paths.

## 7. Alternatives

- **Runtime selection** (`if runtime.GOOS == "linux"`). Rejected: `proc_darwin.go` does not
  compile on Linux, so tags are needed anyway, and two methods in one code base are harder
  to read.
- **Go interfaces for each platform part** (`ServiceManager`, `ProcessTable`). Rejected:
  each has one implementation per build. Package functions with the same signature do the
  same job with less code.
- **`Start` as microseconds since the epoch on Linux**, converted through `btime`.
  Rejected: `btime` moves after an NTP correction, and `Alive` then fails for every run.
- **A second heartbeat line with the boot ID and the monotonic clock**, so that the
  watchdog measures staleness in awake time (operator, round 1). Rejected: the watchdog
  alerts only when the service is not running, so suspend gives no false alert under
  systemd, and a daemon that runs by hand writes a heartbeat within 30 seconds after wake.
- **A new `sandbox` hold kind and failure class.** Rejected: the harness hold already
  holds, alerts, probes, and clears, and it shows in every view. A reason that names the
  sandbox is enough.
- **Adding the moved state and config folders to the package-level guard lists at
  start.** Rejected: `decideCueHome` already guards a moved state folder, and changing
  package-level slices at start affects every test that reads them. A `CueConfig` field in
  the guard context covers the gap.
- **`python3` instead of `plutil` in `app-token.sh` on every platform.** Rejected: on a Mac
  without the Command Line Tools, `python3` is a stub that opens a dialog.
- **A long-running watchdog service.** Rejected: one more process to watch; the timer
  keeps the launchd model.
- **A D-Bus library for notifications and systemd.** Rejected: a new dependency.
  `notify-send` and `systemctl` are enough.
- **Following `XDG_STATE_HOME` and `XDG_CONFIG_HOME`.** Rejected for now: the paths would
  differ by platform and by environment, which R9 and R10 want to avoid. `CUE_HOME` and
  `CUE_CONFIG` already move them.
- **Platform-specific guard lists.** Rejected: a Linux path on macOS matches nothing, and
  one list keeps one set of attack tests.
- **Install zsh on the Linux runner for good.** Rejected: R28 wants `test/ci.sh` to run on
  a stock image.

## 8. Slices

Each slice merges alone, with its tests and its doc changes.

1. **Linux builds and unit tests.**
   - `internal/proc` split, `proc_linux.go`, and `BootID` with `checkReboot`.
   - Build tags for `internal/cli` (launchd and signing to `service_darwin.go`, a stub
     `service_linux.go` that returns "not supported yet"), `internal/config`
     (`keychainLookup`), and `daemon.Notify`.
   - `app-token.sh` with `python3` when `plutil` is missing (6.2). `sed -i ''` fixed.
   - A `linux` CI job with `go build`, `go vet`, `go test -race ./...`, and
     `GOOS=darwin go vet ./...`. zsh installed with `apt-get` for now.
2. **The service manager and `cue doctor` on Linux.** The units, install, uninstall,
   status, the watchdog (2.6), logs to the journal, alert priority, the notification
   fixes, the R8 text, the doctor checks except the sandbox probe, the socket path check,
   the CI install job, and the e2e reinstall test.
3. **Secrets on Linux.** The R15 message in `cue validate` and `cue doctor`, and the
   README example.
4. **The sandbox, the guard, and the end-to-end tests on Linux.** The spike first (2.9),
   with its answers in `docs/design.md`. Then the guard lists, `ctx.CueConfig`, the
   control socket that fails closed, the harness changes, the private `TMPDIR`, the
   sandbox case of the harness hold and its fix for restarts, the doctor sandbox probe,
   the canaries, and the attack tests. `test/e2e.sh` runs on Linux.
5. **Release and CI policy.** The bash port of the four scripts, the `macos` job on
   `main` and tags, the PR job only on Linux, the upgrade check, the four archives, the
   draft-then-publish release, the required notes file, and the README platform table.

Linux is not announced as supported until slice 4 has merged and the canaries pass (R12).

## 9. Open questions

The PRD's open questions were settled when it merged, with the council's suggestions:
no keyring source on Linux, the journal as the only headless alert channel, Ubuntu LTS as
the tested distro, no nightly macOS run, and the canaries run by the person who tags.
This design builds on those answers.

1. **linux/arm64 in CI.** Is the hosted `ubuntu-24.04-arm` runner available to this
   private repository? If it is, a release starts the arm64 binary (R25). If not, the
   release notes mark linux/arm64 "built, not tested" (PRD open question 3).
2. **A hung daemon.** The watchdog treats a hung daemon as running on both platforms
   (`system.go:239`). systemd could restart it with `Type=notify` and `WatchdogSec=`.
   The council suggests: not in this task; a hang check for both platforms is its own
   task, so that behaviour stays the same on both (R11).
3. **Two daemons on one state folder.** `serveAPI` removes the socket with no check
   (`internal/daemon/api.go:171`), so a daemon started by hand takes over from the
   service. This is true on macOS today. The council suggests a lock file in a separate
   task for both platforms.
4. **Socket checks in CI.** The canaries in 4.5 check every socket in the rule of 2.9,
   but they need a real Claude Code run, so they run by hand before each release (PRD open
   question 7). A Claude Code version bump can change what bubblewrap allows between
   releases. Security asks for these checks in every Linux CI run. The council suggests:
   run the canaries again whenever the pinned Claude Code version changes, and make a CI
   job with a model key a later task, as the PRD said.
5. **darwin/amd64.** `macos-latest` is arm64, so no CI job starts the darwin/amd64 binary.
   This is true today. The council suggests leaving it so, and saying it in the release
   notes.
