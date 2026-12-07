---
id: CUE-16.4
title: 'Show a lifecycle in the TUI Jobs tab'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: [CUE-16.3]
---

## Description

Slice 4 of CUE-16: Group jobs into a lifecycle. The approved documents are `docs/specs/cue-16/` and `docs/specs/cue-16.md`. Build on the code of the slices before this one, as it landed on main.

Slice 4 of CUE-16. It builds on slices 1 to 3. It is the TUI part of the UX document.

Scope:

- A heading row for each lifecycle on the Jobs tab, with its jobs under it in stage order,
  and the jobs outside any lifecycle after them. The heading glyph is the worst glyph of
  its jobs. TRIGGER shows the job count, and STATE counts the exceptions. (UX document:
  screens 2 to 5.)
- The row model. The Jobs tab picks a row by index into the job list
  (`internal/tui/view.go:197`, `:925`, `:943`). A heading is a second kind of row, so the
  selection, the key bar, and the detail block need a row model. This is the main cost of
  the slice.
- The detail block for a heading (the flow in one line and the jobs that need you) and
  for a job (the handover and the sources of its values).
- `p` and `u` on a heading act on the whole lifecycle through the slice 3 endpoint. The key
  bar labels them `lifecycle`. The flash line says how many jobs changed. No new key,
  glyph, or colour.
- The lifecycle condition (UX document: screen 6): the heading and each held job show
  `lifecycle` in STATE, with the file and line in the detail block.
- Captures in `internal/tui/drive_test.go` of the screens at 80x24 and 100x30. Golden tests
  that the Jobs tab with no lifecycle does not change. The `test/jobs-fixture.sh` fixture
  gains the `dev-cue` lifecycle, so that a person can see the real screens.
- Out of this slice: the graph (the UX document, "Not in scope").
