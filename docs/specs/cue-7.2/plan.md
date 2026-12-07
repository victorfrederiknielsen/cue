---
size: simple
stages: []
---

# Plan for CUE-7.2: The service manager and cue doctor on Linux

## Why this size
A slice of CUE-7, whose design is approved in `docs/specs/cue-7/` and `docs/specs/cue-7.md`. It needs no council.

## spec
The systemd user units (`cue-daemon.service` with `KillMode=process`, `cue-watchdog.service`, `cue-watchdog.timer`), install, uninstall, status, lingering, the watchdog alert on a `failed` service, logs to the journal, the `<4>` alert priority, logging of notification errors, the R8 text, the doctor checks except the sandbox probe, the socket path check, the CI install job, and the e2e reinstall test. No signing on Linux. The input is Open question 1 of `docs/specs/cue-7.md` and section 8 of `docs/specs/cue-7/engineering.md`.
