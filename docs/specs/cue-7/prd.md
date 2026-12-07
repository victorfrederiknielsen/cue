# PRD: CUE-7 Support Linux

## 1. Problem

cue runs only on macOS. People who work on Linux cannot use it, and running cue's own CI
costs more and is less reliable than it needs to be.

- **Linux users have no cue at all.** cue does not build for Linux:
  `internal/proc` has only `proc_darwin.go`. The README says "macOS only"
  (`README.md:536`), and its download step names only a darwin archive (`README.md:191`).
- **Nothing tells a Linux user what is wrong.** The install, the alerts, the secrets, and
  `cue doctor` all assume macOS:
  - `cue daemon install` loads launchd agents and signs the binary
    (`internal/cli/system.go:92-160`).
  - Both alert paths call `osascript` and ignore the error
    (`internal/daemon/daemon.go:538`, `internal/cli/system.go:241`).
  - The default secret source is the macOS Keychain (`internal/config/secrets.go:80-86`).
- **CI costs 10 times more than it has to.** CI and release run only on `macos-latest`
  (`.github/workflows/ci.yml:33`, `release.yml:15`). GitHub bills macOS minutes at 10
  times the Linux rate on a private repository. On 2026-11-06 a CI run on `main` waited 15
  minutes for a macOS runner and was cancelled.

Evidence: the CI cost and the cancelled run are measured. The demand from Linux users is
the task author's judgment; no named Linux user has asked yet.

This task reverses a stated non-goal. `docs/design.md:29` and `README.md:41-43` list
"Linux, servers" as not in version 1, and `docs/design.md:34` says "on one developer's
machine (macOS)". The change is on purpose.

## 2. Users

| ID | User | Needs |
|---|---|---|
| U1 | **Linux desktop user**: a developer on a Linux workstation with a graphical session. | The same install, jobs, TUI, and inbox as on macOS. Alerts on the desktop. Errors that name Linux tools, not macOS tools. |
| U2 | **Linux server operator**: runs cue all day on a headless machine over SSH. Nobody is logged in most of the time. | The daemon starts at boot, keeps running after logout, and restarts after a crash. Secrets resolve with no person present. Failures and runs are visible over SSH. Logs do not fill the disk. |
| U3 | **macOS user**: today's user. | No change in behaviour, and an upgrade with no manual step. |
| U4 | **cue maintainer**: develops and releases cue. | Cheap, fast CI on every PR that tests what ships, on both platforms. Docs that match the code. |

The headless server (U2) is the main design case. A machine that works with nobody logged
in also works on a desktop. The desktop (U1) adds only desktop notifications.

## 3. Vision

cue stays a local daemon for one user on one machine. That machine runs macOS or Linux,
with or without a desktop. The words "one user" and "local" in the README goals stay; only
the operating system changes. A user on either platform has the same jobs, commands, TUI,
and containment, and the few differences are listed in one place.

## 4. Requirements

Each requirement names its users. "Must" blocks the release that adds Linux. "Should" is
expected in this task but does not block. "Could" is optional.

Terms used here:
- An **alert** is an event that cue tells the user about, such as an unhealthy harness or a
  dead daemon. A **desktop notification** is one way to deliver an alert.
- A **secret source** is where cue reads a secret: `keychain:`, `env:`, or `command:`
  today. This document adds no new term for it.

### Supported targets

- **R1 (must; U1, U2).** cue runs on Linux on amd64 and arm64, on a distro with systemd,
  as one user's service. It supports a desktop with a graphical session and a headless
  server with no session.
- **R2 (must; U1, U2).** The README names what Linux needs: systemd with user services and
  lingering, the sandbox tool that Claude Code uses on Linux (bubblewrap), and
  unprivileged user namespaces. `cue doctor` checks each one (R18).

### Install, upgrade, remove

- **R3 (must; U1, U2).** A Linux user installs from a release archive with the same steps
  as on macOS (`README.md:186-194`): check `SHA256SUMS`, unpack, run `cue daemon install`,
  run `cue doctor --canaries`. The README download step names the archive for each
  platform. No step needs root, except a one-time system setting such as lingering; then
  `cue daemon install` prints the exact command to run.
- **R4 (must; U2).** After `cue daemon install` on Linux, the daemon and the watchdog:
  - start at boot, with nobody logged in;
  - keep running when the user logs out;
  - restart within one minute after a crash or a kill, with no person present.
  Restarts stop after a set number of tries in a short time, and `cue doctor` then shows
  why the daemon is down.
- **R5 (must; U1, U2).** `cue daemon install` is safe to run again. On a second run it
  replaces the binary and the service, and restarts the daemon. It keeps jobs, state, and
  the store. A run that is active during the restart is adopted again or becomes
  `unsure`, as after a daemon restart on macOS. No run is lost without a record. An
  upgrade from an earlier Linux release needs no manual migration step. Linux needs no
  signing step.
- **R6 (must; U1, U2).** `cue daemon uninstall` removes everything that install added on
  Linux, and keeps state, as on macOS (`internal/cli/system.go:72`).
- **R7 (must; U3).** A macOS user who upgrades from the last release keeps their jobs,
  state, secrets, and launchd agents. The steps stay the same as today. There is no manual
  migration.
- **R8 (must; U1, U2).** On Linux, no output of install, status, doctor, validate, the TUI,
  or an error names a macOS mechanism: launchd, signing, Full Disk Access, `~/Documents`,
  the Keychain, the macOS trust service, or `security`. On macOS, no output names a Linux
  mechanism. On Linux, no output points at a log file that does not exist there. Known
  places today: `internal/cli/system.go:59`, `:159-160`, `:168`, `:216`, `:270`,
  `:314-317`; `internal/tui/view.go:564`; `internal/daemon/daemon.go:232-237`;
  `internal/cli/cli.go:1232`, `:1306`; `internal/job/policy.go:90`.

### Same jobs, commands, and TUI

- **R9 (must; U1, U2, U3).** Commands, flags, the TUI, the inbox, job files, and the job
  schema are the same on both platforms. A job file from macOS passes `cue validate` on
  Linux without edits. The only exception is a secret source that exists on one platform.
  A job field that has no effect on one platform, such as `policy.system_tls`
  (`internal/job/policy.go:64-91`), is in the table of R10, and `cue validate` says so on
  that platform.
- **R10 (must; U1, U2, U4).** One table in the README lists every behaviour that differs by
  platform, with what the user does about it. Each difference also shows where it matters:
  in `cue doctor`, in `cue validate`, or in an error. A difference that is not in the table
  is a bug.
- **R11 (must; U1, U2, U3).** Recovery is the same on both platforms:
  - After a crash or a reboot, runs that were active become `unsure`, as on macOS
    (`docs/design.md:627-631`). This needs the boot time on Linux.
  - After suspend and resume, the watchdog gives no false "daemon is down" alert and
    misses no real one, as on macOS (`internal/cli/system.go:231`). This needs the wake
    time on Linux.
  - Budgets (`daily_cost`, `max_cost`) and limits hold in the same way.
  The test suite covers each crash row of `docs/design.md` under systemd, as it does under
  launchd.

### Containment

- **R12 (must; U1, U2).** Containment on Linux is equal to containment on macOS. Each
  layer of the Containment table (`README.md:413-420`) holds on Linux, and
  `cue doctor --canaries` proves it. If one layer cannot hold, Linux does not ship.
- **R13 (must; U1, U2).** The guard's built-in protections cover the Linux equivalents of
  what it protects on macOS today. The minimum, each with a canary:
  - the service folder: `~/.config/systemd/user/**`, as `~/Library/LaunchAgents/**`
    (`internal/guard/bash.go:355`);
  - the desktop keyring: `~/.local/share/keyrings/**`, as `~/Library/Keychains/**`
    (`internal/job/policy.go:38`);
  - the desktop scripting and secret tools: `secret-tool`, `dbus-send`, and `gdbus`, as
    `osascript` (`internal/job/policy.go:50`).
  The engineering stage may add to this list. It may not remove from it without a reason
  in the design.
- **R14 (must; U1, U2).** When the sandbox cannot start on Linux, for example because
  bubblewrap is missing or user namespaces are blocked, no run starts.
  - Before the first job, `cue doctor` shows the cause and the fix.
  - If the sandbox breaks later, for example after a distro upgrade, the daemon holds the
    affected jobs with an automatic hold, next to the existing holds for harness, budget,
    and failures (`README.md:408`). The hold shows in the inbox, in `cue daemon status`, and in the TUI,
    with the cause and the fix, and cue sends an alert. The hold clears when the sandbox
    works again. It never clears a pause that the user set.

### Secrets

- **R15 (must; U1, U2).** On Linux, secrets resolve with nobody at the keyboard, through
  the `env:` and `command:` secret sources. A `keychain:` reference on Linux fails with an
  error that names `env:` and `command:`, not "unknown source". A secret with no source
  fails at `cue validate` and `cue doctor` with a message that says how to give it one. The
  README shows how a desktop user reads the desktop keyring through `command:`. Whether
  Linux has a built-in keyring secret source or a default is open question 1.

### Alerts, logs, and checks

- **R16 (must; U1, U2).** Every alert that the daemon or the watchdog sends is also written
  to the log, with a time and a reason; on Linux that is the systemd journal (R19). An
  alert that cannot be delivered is logged, not dropped. A dead daemon is visible to
  `cue doctor` and to every `cue` command. `cue doctor`, the README, and every failed
  watchdog check print the exact command that shows the log.
- **R17 (must; U1).** On a Linux machine with a graphical session, each alert that shows a
  desktop notification on macOS also shows one on Linux. When the session has no notifier,
  `cue doctor` shows a failed check with the package to install. On a headless machine,
  `cue doctor` shows a note, not a failed check.
- **R18 (must; U1, U2).** `cue doctor` on Linux checks the same things as on macOS, in
  Linux words: the daemon, the watchdog, start at boot and after logout (lingering), the
  build that the daemon runs, the secret sources that jobs name, the sandbox tool and user
  namespaces, the notifier (R17), and the canaries. It shows only the checks that apply to
  its platform. Each failed check says what to run next.
- **R19 (must; U2).** On Linux, the daemon and the watchdog write their logs only to the
  systemd journal. cue writes no log file of its own on Linux, so the journal's own size
  limits apply with no person present. Today the daemon appends to `daemon.log` with no
  limit (`internal/daemon/daemon.go:70`, `internal/paths/paths.go:49`); that stays the
  macOS behaviour (see Not in scope).
- **R20 (must; U2).** The README says how to read the journal for the daemon and the
  watchdog. Over SSH, an operator finds the start, the end, the exit reason, and the cost
  of any run with the same `cue` commands as on macOS.

### CI and release

- **R21 (must; U4).** CI runs the full `test/ci.sh` on Linux for every pull request:
  format, vet, build, unit tests with the race detector, and the end-to-end scripts. A
  check that skips on Linux counts as a failure, as `test/ci.sh:8-9` already does for
  node. No PR job runs on a macOS runner.
- **R22 (must; U1, U2, U4).** CI on Linux runs the install path on a hosted runner:
  `cue daemon install`, `cue doctor`, `cue daemon install` again, and
  `cue daemon uninstall`. It checks that the state survives, and that uninstall leaves
  nothing behind that install added (R6).
- **R23 (must; U3, U4).** CI runs on macOS for every push to `main` and for every release
  tag. A check starts the new binary on state that the last release wrote, and confirms
  that jobs and items are unchanged (R7).
- **R24 (must; U1, U2, U3).** A release tag runs `test/ci.sh` on both platforms on the
  tagged commit. It publishes four archives, darwin and linux for amd64 and arm64, named
  `cue-<version>-<os>-<arch>.tar.gz`, with one `SHA256SUMS`, only when both platforms
  pass. If one archive fails, the release publishes none. A self-hosted runner setting
  for one platform never moves another platform's job.
- **R25 (must; U4).** CI starts each Linux binary that the release ships at least once.
  Open question 3 covers linux/arm64.
- **R26 (must; U1, U2, U4).** Before each release, someone runs the containment canaries on
  both platforms and records the result in the release notes. Who runs them, and whether
  CI runs them, is open question 7.
- **R27 (must; U1, U2).** The release that adds Linux has release notes in
  `docs/releases/<tag>.md`. They say which Linux targets are supported and list the
  platform differences (R10). A tag for that release does not publish without the file.
  Today `release.yml:45-47` falls back to generated notes when the file is missing.
- **R28 (should; U4).** A contributor on Linux can run `test/ci.sh` on a stock CI image,
  without installing a shell by hand.

### Docs

- **R29 (must; U4).** Each slice of the work updates `README.md`, `AGENTS.md`, and
  `docs/design.md` when it lands, not at the end.
  - The non-goal "Linux, servers" and the "macOS only" limit are removed.
  - Each platform rule in the docs says which platform it applies to, such as the launchd
    rule about `~/Documents` and the Unix socket path limit (104 bytes on macOS, 108 on
    Linux).
  - `docs/design.md` gets a Linux section before the release. It explains the systemd
    units, lingering, the sandbox on Linux, and the guard's Linux paths, so that the next
    person can change them.

## 5. Not in scope

- **Windows.** The task excludes it.
- **Service managers other than systemd** (OpenRC, runit, s6), and containers with no
  init system. One service manager keeps one install path to test.
- **A system-wide service** run by root for another account. cue stays one user's service;
  more than one user stays a non-goal.
- **Remote access.** No access to the daemon, the TUI, or the inbox from another machine.
  An operator reaches a server over SSH and runs `cue` there. "Servers" does not mean a
  networked service.
- **Distro packages** (deb, rpm, AUR, Homebrew on Linux). The archive is the one install
  path, as on macOS.
- **Linux code signing.** Linux has no equivalent of the macOS local identity.
- **New alert channels**, such as a user-set alert command, email, or chat. R16 makes
  alerts visible in the journal; a new channel is open question 2.
- **Disk-full behaviour.** It is not specific to Linux. It belongs in its own task for both
  platforms. R19 only makes sure that cue's logs do not cause it.
- **Log limits on macOS.** `launchd.log` and `daemon.log` have no limit today
  (`internal/cli/system.go:119-122`). That is a macOS task.
- **`contrib/dev-cue/app-token.sh`.** It is a contributor tool, not part of the product.
  It may stay macOS only, if its header says so.

## 6. Success

- Before the release, one person who did not write the Linux work installs cue on a
  headless Linux machine, with only the README, and gets a passing
  `cue doctor --canaries`.
- On a headless Linux server, a job with an `every` trigger runs after a reboot, with
  nobody logged in. After `kill -9` of the daemon, it runs again within one minute.
- The containment canaries pass on both platforms before each release, and the release
  notes record it.
- No PR job runs on a macOS runner. Billed macOS minutes in the first full month after the
  change are at most a quarter of the macOS minutes billed in October 2026.
- A macOS user upgrades to the first release with Linux and sees no change.
- The platform-differences table in the README matches what `cue doctor` and
  `cue validate` check.

## 7. Risks

- **Weaker containment on Linux.** The sandbox moves from Seatbelt to bubblewrap, and the
  guard's protected paths are macOS paths today. A silent gap breaks cue's main promise.
  R12 to R14 are the controls.
- **Silent failure on a server.** A dead daemon whose alert goes nowhere looks the same as
  a healthy one. R4 and R16 are the controls.
- **The service stops at logout.** A user service without lingering passes a test in a
  terminal and fails on the first night. R4 and R18 are the controls.
- **Blocked user namespaces.** Some distros block unprivileged user namespaces by default.
  The sandbox then cannot start, on a user's machine or on a CI runner. R14 makes it
  visible; it does not fix it.
- **macOS regressions after merge.** When PRs run only on Linux, macOS code (launchd,
  signing, the Keychain, wake time) runs less often, and a break sits on `main` until the
  next macOS run. R23 and R24 limit the time.
- **Sandbox not in CI.** The end-to-end scripts do not exercise Seatbelt or bubblewrap, so
  CI can pass while the Linux sandbox is open. Only the canaries prove it (R26).
- **Two products in one.** Each platform difference makes cue harder to explain and to
  maintain. R10 keeps the list closed and in one place.
- **Untrusted branches.** CI forces hosted runners for `cue/` branches
  (`.github/workflows/ci.yml:8-9`). A hosted Linux runner keeps that guarantee; a
  self-hosted one does not.
- **Weak demand evidence.** No named Linux user has asked. The CI saving stands on its own,
  and the outside install test in Success is the first check of the install path.

## 8. Open questions

1. **The secret source on Linux.** Should Linux have a built-in desktop keyring secret
   source (libsecret) or a default secret source? The council suggests no: `env:` and
   `command:` only, with no implicit default, and a README example that calls
   `secret-tool` through `command:`. A keyring needs a session bus and an unlocked
   keyring, which a headless server does not have, and one rule for both Linux targets is
   simpler. The user persona dissents: a desktop user expects the keyring to be the
   default, as the Keychain is on macOS.
2. **A headless alert channel.** Is the journal (R16) enough for a server operator, or
   does this task also add a user-set alert command? The council suggests the log only,
   and a separate task for an alert command on both platforms.
3. **linux/arm64.** Is linux/arm64 tested or only built in the first release? The council
   suggests: test it on a hosted arm64 runner if one is available to the repository;
   otherwise ship it and mark it "built, not tested" in the release notes.
4. **Which distro "supported" means.** The binary is static, so it does not depend on a
   glibc version. The council suggests: CI tests on the Ubuntu LTS runner; any distro that
   meets R2 is expected to work, and `cue doctor` says when it does not.
5. **macOS CI frequency.** R23 runs macOS on `main` and on tags. Is a nightly macOS run
   also needed? The council suggests no, while pushes to `main` are frequent.
6. **When to drop Linux.** The council suggests a rule: if Linux CI stays red on `main`
   for 30 days and nobody fixes it, Linux support is removed. The product persona asks to
   close this now, either by adopting the rule or by deleting it.
7. **Who runs the canaries before a release.** The canaries start a real Claude Code run
   (`internal/cli/system.go:366`), which needs credentials and costs money. The council
   suggests: the person who tags the release runs them on both platforms and records the
   result (R26). A CI job with a model key is a later task.
