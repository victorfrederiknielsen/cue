---
id: CUE-39.2
title: 'The Board tab and the merge kind in the inbox'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-39]
---

## Description

Slice 2 of CUE-39: A board of tasks and what waits for you. The approved documents are `docs/specs/cue-39/` and `docs/specs/cue-39.md`. Build on the code of the slices before this one, as it landed on main.

Slice 1 (CUE-39) gives the `Board` type, `GET /board`, `cue board`, and the board line of
`cue show lifecycle:x`. This slice draws the same `Board` in the TUI and moves the `merge`
entries into the inbox. It covers "Decisions" 1, 2, and 5, the screens, "Rules check", and
open question 1 of `docs/specs/cue-39/ux.md`.

The scope:

- A third top-level tab, **Board**: Waits for you, then In flight, with the done rows of the
  last 24 hours. `tab` cycles Jobs, Runs, Board (`internal/tui/tui.go:958-964`). `⏎` on a
  lifecycle heading opens the Board tab (`tui.go:1025`). The tab shows only when a lifecycle is
  loaded; without one, every screen prints the same bytes as today, and the golden files
  `jobs-80x24.golden` and `jobs-100x30.golden` stay.
- The rows, keys, and layout of screens 1 to 4 of the UX document, at 80x24 and 100x30. The
  key bar lists only the keys that act on the selected row. A new key `o` opens the PR link.
- The `merge` kind. `Daemon.Inbox()` (`internal/daemon/actions.go:515`) returns the merge
  entries that slice 1 builds, so `i`, `cue inbox`, `GET /status` `inbox`, and the header
  count `◆ n in inbox` include them. The board's `waits` then filter the inbox only. The row
  has the amber glyph `◊` (`inboxKind`, `internal/tui/view.go:1589`) and the legend
  (`view.go` legend) lists it. A merge row takes no `d` and no `R`: the daemon refuses
  `d` and `R` on it, because its reference is an item that is done. A test shows both.
- The glyph `◊` in the screenshot font: run the generator in `internal/shot/gen` again, and
  check that `font.bin` has the rune (`internal/shot/atlas.go:94`).
- The TUI opens on the Board tab when a lifecycle is loaded and something waits (UX question
  1, decided by its suggestion). Change the README rule about the first screen, and
  `docs/design.md` ("Control API" row for `GET /board` gets its key, "Inbox" gets the merge
  kind).
- Tests in `internal/tui/view_test.go` (the board at both sizes, the key bar for each kind of
  row, `o`, `tab` cycle, no-lifecycle bytes) and `drive_test.go` captures. Guard changes: none.

The build for this slice reads the screens in `docs/specs/cue-39/screens/` and the
prototype notes in `ux.md`, and fixes its two known defects (no space after a cut STAGE
cell; the `◊` image).
