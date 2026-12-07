---
id: CUE-20.3
title: 'Confirms for settings that widen a run'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-20.2]
---

## Description

Slice 3 of CUE-20: Change settings quickly, globally and per job. The approved documents are `docs/specs/cue-20/` and `docs/specs/cue-20.md`. Build on the code of the slices before this one, as it landed on main.

This slice makes the rows under **Widens a run** editable and makes each change deliberate. It builds on slices 1 and 2.

**The rows.** `permission`, `policy.*` lists, `cwd`, `gate.env`, and `mcp_servers` become editable at the levels where they exist. List settings edit one entry per line in a multi-field form; `ctrl+s` saves. Each new value passes the loader of `cue job` load, and a policy also passes the checks of `cue validate`. The form shows the reason in those words when a value fails.

**The widen confirm.** A change widens when it adds a `policy` entry, a `gate.env` name, or an MCP server; clears `mcp_servers`; changes `cwd`; or moves `permission` to a mode that asks less. The app opens the danger form that `D` uses (`internal/tui/tui.go:1028-1058`). It shows what is added, one plain sentence about what runs can now do, and the `writes` lines. On the Lifecycle tab, it names the jobs that change. The user types the job name, the lifecycle name, or `global`. A wrong name keeps the confirm open with `✗ the name does not match`. `esc` goes back to the edit form with the edits kept. A change that only removes needs no confirm. The tests include a widening change that planted source and install-folder inputs try to slip through (engineering "Attack inputs").

**Undo and the budget hold.** `z` undoes the last change of the TUI session through the same path and the same confirm. It keeps no state on disk, and it shows in the key bar only after a change. A raise of a job's limit clears the job's budget hold when the limit is above today's spend; the edit form names the hold, and the flash says that it cleared. The clear must not unpause a job that the user paused, so it needs its own daemon call rather than `POST /jobs/{job}/resume` (`internal/daemon/api.go:466`).

Sections of the documents that this slice covers: UX decisions 8, 10, 12 (clear that widens), 13, and journey J3; the engineering "Widening" paragraph and the widening rows of the settings table. Add the widening cases to `internal/settings/attacks_test.go`, and add a `TestDrive` capture of the widen confirm. Update the README and `docs/design.md` for the confirms.
