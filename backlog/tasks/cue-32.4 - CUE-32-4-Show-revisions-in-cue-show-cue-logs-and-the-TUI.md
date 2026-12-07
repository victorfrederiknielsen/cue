---
id: CUE-32.4
title: 'CUE-32.4: Show revisions in `cue show`, `cue logs`, and the TUI'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-32.3]
---

## Description

Slice 4 of CUE-32: Revisions as a feature of cue. The approved documents are `docs/specs/cue-32/` and `docs/specs/cue-32.md`. Build on the code of the slices before this one, as it landed on main.

This slice follows CUE-32 (slice 1). Its design is in
`docs/specs/cue-32/engineering.md`, section "`cmd/cue` and the TUI".

`cue show item:<id>` prints one line under the status, such as
`revision 2 of 3: writer vic, review 2381234567`, and one line per refused request, such as
`request 2381234599 refused: limit`. The TUI item detail shows the same lines, and the item
row shows `r2`. The lines hold only validated fields, so no review text or terminal escape
reaches the screen. `cue logs item:<id>` gets one line per request decision: `n/max`, the
request ID, the login, and the state. Add screen captures to the tests
(`TestDrive` in `internal/tui/drive_test.go`) and cover a login with an escape sequence.
