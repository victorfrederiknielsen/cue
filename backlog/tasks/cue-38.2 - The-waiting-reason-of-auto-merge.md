---
id: CUE-38.2
title: 'The waiting reason of auto-merge'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-38]
---

## Description

Slice 2 of CUE-38: Choose which kinds of PR merge automatically. The approved documents are `docs/specs/cue-38/` and `docs/specs/cue-38.md`. Build on the code of the slices before this one, as it landed on main.

Slice 2 of CUE-38. It builds on slice 1, which adds `verdict()` and `reasonLine()` in
`contrib/dev-cue/auto-merge.gate.ts` and `lib.ts`, and logs one reason line for each PR. Read the
code of slice 1 as it is on main.

Scope: show the reason of each open PR in `cue show job:auto-merge` and in the PR, from the same
`reasonLine()`. Follow `docs/specs/cue-38/engineering.md`, sections "`cue show` and the cursor"
and "The commit status", and `docs/specs/cue-38/ux.md`, decisions 7 to 9 and the sections
"Commands" and "The commit status in the PR".

- **Cursor.** The gate returns a cursor `{ at, prs: { <number>: { head, kind, task, state, reason,
  status? } } }`, up to 64 KiB. A `migrate` turns the old null cursor into an empty one. A dry
  check stores none, and a failed check keeps the old one. PRs after a merge or a used budget get
  `not checked at <time>: <cause>`.
- **`cue show job:auto-merge`.** `internal/cli` prints an `open PRs` section from the cursor, newest
  first, with the colours of UX decision 9, and `--json` entries. It prints nothing for a cursor
  without `prs`. The paused state comes from the job.
- **Commit status.** After each verdict the gate posts `POST /statuses/<head>` with the context
  `cue/auto-merge` and `<reason> (checked HH:MM UTC)`, cut to 140 characters. It writes only when
  the reason or the head changed. It has its own budget, `STATUS_CALLS = 30`. A dry check writes
  none, and a refused write is logged once. The App needs "Commit statuses: write"
  (open question 1 of the engineering document: suggestion yes). `cue pause` writes no status
  (open question 2: accept an old status while paused).
- **Decision page link.** The status of a PR with open decisions links to `#decisions-for-you`. CUE-35
  keeps the heading `## Decisions for you`.
- **Tests.** Status only on a change; none on a dry check; a 403 logged once; its own budget; the
  `not checked` lines after a merge and after the budget; `internal/cli` prints the section from a
  fake cursor. Update `docs/design.md` and the `auto-merge.yaml` header for the permission.
