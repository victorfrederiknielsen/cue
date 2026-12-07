---
id: CUE-7.4
title: 'The sandbox, the guard, and the end-to-end tests on Linux'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: [CUE-7.3]
---

## Description

Slice 4 of CUE-7: Support Linux. The approved documents are `docs/specs/cue-7/` and `docs/specs/cue-7.md`. Build on the code of the slices before this one, as it landed on main.

The spike of engineering section 2.9 comes first. Then the guard lists, `ctx.CueConfig`, the control socket that fails closed, the harness changes, the private `TMPDIR`, the sandbox case of the harness hold and its restart fix, the doctor sandbox probe, the canaries, and the attack inputs of engineering section 4.4. `test/e2e.sh` runs on Linux. Linux is announced as supported only after this slice and its canaries pass. The input is Open question 1 of `docs/specs/cue-7.md` and section 8 of `docs/specs/cue-7/engineering.md`.
