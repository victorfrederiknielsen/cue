---
id: CUE-21.2
title: 'Capture the real TUI in the build and review jobs'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-21]
---

## Description

Slice 2 of CUE-21: Real screenshots of prototypes in design reviews. The approved documents are `docs/specs/cue-21/` and `docs/specs/cue-21.md`. Build on the code of the slices before this one, as it landed on main.

This slice follows slice 1 (renderer, gate checks, and `council-ux` output). It uses `internal/shot`, `cue shot`, `renderShots`, `checkShot`, and `commitShots` as slice 1 leaves them on main. It covers the "Slice 2" section of `docs/specs/cue-21/engineering.md`.

**`internal/tui`.** Move the fixture of `goldenModel` (`internal/tui/jobrows_test.go:758-785`) to a non-test file, `internal/tui/snapshot.go`. Export `Snapshot(w, h int) string`. It renders `View()` of the unexported `model` (`tui.go:205`) with the dark palette and ANSI256, and restores both package settings before it returns. Its output equals today's goldens.

**Build run.** When `docs/specs/<task>/ux.md` has images, the build run runs a new test, `TestShots`. The test writes the real TUI's `.ans` file for each key screen to `CUE_SHOTS` (`<dir>/out/shots`).

**Build gate.** The gate renders the approved `docs/specs/<task>/screens/<k>.ans` and the real `.ans` with the same `cue` binary, so a `cue` upgrade between stages shows no false difference. It posts one comment with the two images side by side, each with its text twin, and pushes them to `cue/<task>-build-screens`. The same `checkShot` limits apply.

**Review job.** The review job reads that comment. It runs no renderer.

Tests: `Snapshot` equals today's goldens (`internal/tui`); the build gate's comment with two images, with text only when the probe or push fails; a run-written image in `out/shots` is ignored; the review job runs no renderer.
