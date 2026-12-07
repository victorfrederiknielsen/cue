---
id: CUE-7.2
title: 'The service manager and cue doctor on Linux'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: [CUE-7]
---

## Description

Slice 2 of CUE-7: Support Linux. The approved documents are `docs/specs/cue-7/` and `docs/specs/cue-7.md`. Build on the code of the slices before this one, as it landed on main.

The systemd user units (`cue-daemon.service` with `KillMode=process`, `cue-watchdog.service`, `cue-watchdog.timer`), install, uninstall, status, lingering, the watchdog alert on a `failed` service, logs to the journal, the `<4>` alert priority, logging of notification errors, the R8 text, the doctor checks except the sandbox probe, the socket path check, the CI install job, and the e2e reinstall test. No signing on Linux. The input is Open question 1 of `docs/specs/cue-7.md` and section 8 of `docs/specs/cue-7/engineering.md`.
