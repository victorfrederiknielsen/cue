---
id: CUE-26.2
title: 'Record `started` in the shim'
status: Ready
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-26]
---

## Description

Slice 2 of CUE-26: Give a run its item context in the prompt. The approved documents are `docs/specs/cue-26/` and `docs/specs/cue-26.md`. Build on the code of the slices before this one, as it landed on main.

Today every run reports `cue report started <ref>` itself. In the sample, 223 of 228 runs did,
as one of their first calls. This slice lets the shim record it for a run with one item. It
follows the section "`started` (slice 2)" of `docs/specs/cue-26/engineering.md`.

The daemon does not record `started` at launch. `EndRunItems` (`internal/store/items.go:623`)
moves a `started` item to `unsure` when its run ends without a report. An `unsure` item waits
for a person, so a crash in the first turn would need a person (`docs/design.md`, "Doubt goes
to you"). The shim records it at the first call that can change something.

Scope:

- Only for a run with one item, of kind run, not interactive, and not gone.
- In `handleGuard` (`internal/shim/shim.go:295`): at the first allowed call that is not
  read-only (Read, Glob, Grep, Agent, ToolSearch, and a Bash `cue report` command). The shim
  writes the `started` entry and sets `CurrentItem` before it answers the guard. No side
  effect comes before `started`.
- `handleReport` (`shim.go:215`) answers OK to a second `started` for the same item and writes
  no entry, so a skill that still reports it keeps working.
- A run with several items keeps the explicit report. The per-item egress limit needs
  `CurrentItem` (`internal/guard/guard.go:164`), and the shim cannot know which item a call is
  for.
- The system prompt gets the line: "cue records `started` for you at your first call that can
  change something." A golden test holds it.
- The probe does not change.

Tests: the first Write marks the one item `started` before the guard answers; a Read, a Glob,
and `cue report progress` do not; a duplicate `started` writes no entry; a run with two items
is unchanged. In `internal/store`, a run that ends before its first such call puts the item
back to `ready`.

Rollout: release after slice 1. Old skills still report `started`, and that is a no-op. Remove
the `started` steps from single-item skills after the release.

Open question for the reviewer of this slice: the maintainer suggests keeping `started` as a
skill call, because it saves one turn and touches the "doubt goes to you" rule. The council
suggests shipping it, because the shim's moment is never earlier than today's report. To
decline, close this slice's task.
