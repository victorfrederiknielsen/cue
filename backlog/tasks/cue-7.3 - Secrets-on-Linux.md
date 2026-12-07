---
id: CUE-7.3
title: 'Secrets on Linux'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: [CUE-7.2]
---

## Description

Slice 3 of CUE-7: Support Linux. The approved documents are `docs/specs/cue-7/` and `docs/specs/cue-7.md`. Build on the code of the slices before this one, as it landed on main.

The default secret source on Linux: the R15 message in `cue validate` and `cue doctor`, the `daemon.env` guidance, and the README `secret-tool` example. The input is Open question 1 of `docs/specs/cue-7.md` and section 8 of `docs/specs/cue-7/engineering.md`.
