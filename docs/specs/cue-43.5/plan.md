---
size: simple
stages: []
---

# Plan for CUE-43.5: Run analytics: the TUI stats screen

## Why this size
A slice of CUE-43, whose design is approved in `docs/specs/cue-43/` and `docs/specs/cue-43.md`. It needs no council.

## spec
Slice 5 of CUE-43. It shows the slice 4 report parts in the TUI.

In `internal/tui/stats.go`, add panels for the percentiles, the tool errors and denials, the
files and commands, the startup tokens and subagent share, and the outcome mix. Add the
lifecycle filter to the screen if the screen has a filter row for jobs today. Show "no
detail" for a run whose record has `Detail: none`, not zero. Follow the council's TUI rules
in AGENTS.md: one meaning per key, glyph, and colour; only valid keys in the key bar; the
detail block at the bottom; `fit`, `cell`, and `rcell` for widths; no line wider than the
screen.

Covers the "`internal/cli` and `internal/tui`" TUI part of
`docs/specs/cue-43/engineering.md`.

Tests: extend `internal/tui/view_test.go` and `internal/tui/stats_test.go`; capture the
screens at 80x24 with `TestDrive` (`internal/tui/drive_test.go`) for the PR summary.
