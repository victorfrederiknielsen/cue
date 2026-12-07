---
id: CUE-7.5
title: 'Release and CI policy for Linux'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: [CUE-7.4]
---

## Description

Slice 5 of CUE-7: Support Linux. The approved documents are `docs/specs/cue-7/` and `docs/specs/cue-7.md`. Build on the code of the slices before this one, as it landed on main.

The bash port of the scripts, the `macos` CI job on `main` and tags only, no PR job on macOS, the upgrade check, the four archives (linux/amd64 and linux/arm64 next to darwin), the draft-then-publish release, the required notes file, and the README platform table, which also lists the `start` value of a run's processes (Open question 2). The input is Open questions 1 and 2 of `docs/specs/cue-7.md` and section 8 of `docs/specs/cue-7/engineering.md`.
