---
size: large
stages: prd, engineering
---

# Plan for CUE-7: Support Linux

## Why this size
Linux is a new platform, and the change crosses many packages: process inspection, the
service manager, the secret source, the run sandbox, the guard, CI, and release. The
sandbox moves from Seatbelt to bubblewrap, so the security model changes too. Product
questions are open as well: which Linux targets (desktop, headless server) count as
supported, and what the default secret source is there.

## prd
- Personas: product, user (as a Linux desktop user), operator (as a person who runs cue
  all day on a headless Linux server), release-engineer, maintainer
- Rounds: at most 3
- Focus:
  - Which Linux targets are supported: desktop with a session bus, headless server
    without one, or both? Which distros and init systems (systemd only)?
  - Which architectures ship: linux/amd64 and linux/arm64, as the task says?
  - What "same jobs, commands, and TUI" means. Which behaviour may differ by platform,
    and how does a user learn of the difference?
  - The default secret source on Linux: libsecret (`secret-tool`), or only `env:` and
    `command:`? What does a headless server use?
  - The CI policy: Linux on every PR, macOS how often, and what blocks a release.
  - What is out of scope: Windows, other service managers, distro packages.
  - How a user knows that it works: what `cue doctor` checks on each platform.

## engineering
- Personas: go-engineer, security, operator, release-engineer
- Rounds: at most 3
- Focus:
  - The platform interfaces: process table and start times (`internal/proc`), service
    install (launchd and systemd user units), binary signing (macOS only), and the
    secret source. Use build tags or runtime selection, and keep each interface small.
  - The run sandbox on Linux: what `internal/harness` writes to Claude Code settings for
    bubblewrap, and how the guard and the end-to-end tests stop assuming macOS. Which
    attacks go into `internal/guard/attacks_test.go` for Linux?
  - Platform rules in code and docs: the Unix socket path limit (104 bytes on macOS, 108
    on Linux), and the launchd rule about `~/Documents`.
  - The watchdog on Linux: a systemd timer, a second unit, or a different design.
  - Behaviour after a reboot and a crash on systemd, including user lingering on a
    server without a login session.
  - CI: `ci.yml` on `ubuntu-latest` for each PR, macOS on a schedule or on `main`;
    `release.yml` and `test/release-build.sh` for the linux archives.
  - `contrib/dev-cue/app-token.sh`: make it portable, or keep it macOS only and say so.

## spec
The spec must cover each platform interface and its two implementations, the Linux
service and watchdog, the Linux default secret source, the sandbox and guard changes with
their attack tests, `cue doctor` checks for each platform, the CI and release changes, and
the doc changes in `README.md`, `AGENTS.md`, and `docs/design.md`.

Split the work into slices that each merge on their own:
1. Make `GOOS=linux go build ./...` pass: a Linux `internal/proc`, and build tags for
   the other macOS code. Add a Linux build and unit-test job to CI.
2. The service manager and `cue doctor` on Linux (systemd user units, no signing).
3. The secret source default on Linux.
4. The sandbox, the guard, and the end-to-end tests on Linux.
5. Release archives for linux/amd64 and linux/arm64, CI on Linux for each PR with macOS
   less often, and the docs.
