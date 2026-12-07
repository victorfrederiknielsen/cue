---
id: CUE-7
title: Support Linux
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

cue runs only on macOS. Make it platform-agnostic, and support Linux next to macOS.
Windows is out of scope.

Two reasons. More people can use cue: Linux desktops, and Linux servers that run jobs
all day. And CI gets cheaper and more reliable: GitHub bills macOS minutes at 10 times
the Linux rate on a private repository, and on 2026-11-06 a CI run on `main` waited 15
minutes for a macOS runner and was cancelled.

What ties cue to macOS today, from a survey of the code:

- `internal/proc` has only `proc_darwin.go`: the BSD process table and process start
  times. It is the only package that stops `GOOS=linux go build ./...`.
- `internal/cli/system.go`: `cue daemon install` loads launchd agents (the daemon and
  the watchdog), signs the binary with a local identity, and `cue doctor` checks those.
  Linux needs a service manager, such as a systemd user service, and no signing.
- `internal/config/secrets.go`: the default secret source is the macOS Keychain, through
  `security`. Linux needs another default, such as libsecret (`secret-tool`), or only the
  `env:` and `command:` sources.
- The run sandbox: Claude Code uses Seatbelt on macOS and bubblewrap on Linux. cue's
  settings (`internal/harness`), the guard, and the end-to-end tests assume macOS.
- macOS rules in the docs and code: launchd cannot read `~/Documents`, and Unix socket
  paths have a 104-byte limit (108 on Linux).
- CI and release: `ci.yml` and `release.yml` run on `macos-latest`, and
  `test/release-build.sh` builds only darwin archives.
- `contrib/dev-cue/app-token.sh` uses `/usr/bin/security`, `plutil`, and LibreSSL.

The result: one codebase whose platform parts sit behind small interfaces, CI that runs on
Linux on every PR (and on macOS less often), release archives for linux/amd64 and
linux/arm64, and install and doctor steps that work on both. A user on either platform has
the same jobs, commands, and TUI.
