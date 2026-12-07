---
id: CUE-44.2
title: 'Show the lifecycle graph in the TUI'
status: Ready
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-44]
---

## Description

Slice 2 of CUE-44: Show a lifecycle as a graph. The approved documents are `docs/specs/cue-44/` and `docs/specs/cue-44.md`. Build on the code of the slices before this one, as it landed on main.

Slice 2 of CUE-44. It follows slice 1, which adds `internal/flow`, `gate.Kinds`,
`StageView.kinds`, and the graph in `cue show lifecycle:x`. The design is in
`docs/specs/cue-44/engineering.md`, sections "`internal/tui`", "Glyphs and colours", and "Slices".

Scope:

- `⏎` on a lifecycle heading of the Jobs tab opens the graph view, and `esc` goes back to the
  heading. CUE-16 kept this key for the flow (`docs/specs/cue-16/ux.md:95`). The view draws
  `flow.Graph(lc, jobs, width)` and maps each role to one style: amber for `wait`, blue for
  `run`, and the colours of the Jobs tab for the state glyphs. Edges, kind lines, and edge text
  have no colour. Under `NO_COLOR`, the count words keep the meaning.
- The view scrolls. The cursor moves over the node lines only. The selected node shows the detail
  block of its job, as a job row does.
- Move the glyph rule of `jobGlyph` (`internal/tui/view.go:822-836`) into the call of
  `flow.JobGlyph`, so the Jobs tab and the graph have one rule. The TUI replaces the first
  spinner frame with its animated spinner.
- Delete `flowLine` (`internal/tui/jobrows.go:295-332`). The heading detail block shows
  `⏎ graph` in its place.
- The counts refresh with the Jobs tab, which already polls `GET /jobs` and `GET /lifecycles`.
- Change `README.md:147`, which says that `⏎` does nothing on a heading, and the TUI section of
  `docs/design.md` (lines 541-553).

Tests: one test gives the CLI path and the TUI path the same `LifecycleView` and `JobView` list,
strips the styles from the TUI output with `ansi.Strip`, and compares the bytes with the stages
block of `cue show lifecycle:dev-cue`. `internal/tui/view_test.go`: `⏎` on a heading opens the
graph, `esc` goes back, and the cursor skips kind and edge lines. `drive_test.go` captures the
screen at 80x24 and 100x30. The graph has 21 lines for `dev-cue`, so the view scrolls at 80x24.
Each role maps to one style, and no two roles share a glyph.

Follow-ups, out of scope: the board of CUE-39 and the rendered image of CUE-21.
