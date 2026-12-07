---
id: CUE-40.2
title: 'CUE-40.2: A gate says why it does not list work'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-40]
---

## Description

Slice 2 of CUE-40: Say why an item does not move. The approved documents are `docs/specs/cue-40/` and `docs/specs/cue-40.md`. Build on the code of the slices before this one, as it landed on main.

Slice 2 of CUE-40. It builds on `cue why` from slice 1 (`internal/daemon/why.go`). Read the
spec `docs/specs/cue-40.md` as it is on main.

Slice 1 names the causes that the daemon knows. Two causes need the gate: work that the gate
sees and does not list ("PR #134: not approved yet"), and work that waits for another item or a
dependency ("CUE-5 is not Done"). Today the daemon sees only the items that a gate lists. This
slice lets a gate say why it left work out.

Scope:

- An optional field in the reply of a protocol 2 check (`gate.Reply`, `internal/gate/v2.go:150`),
  for example `waiting: [{"id": "...", "reason": "..."}]`. A reply without the field stays valid,
  so old gates and job files keep working. The kit (`internal/gate/kit/gate.ts`) gets a helper to
  fill it, `kit.Version` goes up, and the copy in `contrib/dev-cue/.cue/gate.ts` changes with it.
  The types check (`gate.CheckReply`, `internal/gate/schema.go`) limits the number of entries and
  the length of a reason, and cue runs `store.Clean` on each reason.
- Storage: the daemon keeps the reasons of the last real check of each job. Slice 2 decides in its
  spec whether they go in a new `gate_checks` column (a migration in the list at
  `internal/store/store.go:186`) or in memory only. The choice must say what happens after a
  daemon restart.
- `cue why`: the new cause `dependency` for an entry whose reason names another item, and the
  cause `unlisted` with the gate's reason in the evidence, when the gate gave one. For a job with
  no items, the evidence lists the reasons that the last check gave. The order of the checks in
  the spec changes in one place: the gate's reasons come before the plain `unlisted` rule.
- The dev-cue gates (`contrib/dev-cue/spec.gate.ts`, `build.gate.ts`, `council.gate.ts`,
  `review.gate.ts`) fill the field for the cases that the task lists: a task that waits for a
  dependency (`spec.gate.ts:202`, `council.gate.ts:162`), and a PR that is not approved. The
  build job needs no other change.
- Covers the documents' section: the task's open question 1, "Can a gate give a reason for work
  that it sees and does not list?".
- Tests: kit tests in `internal/gate/kit/testdata`, `internal/gate/v2_test.go` for the reply with
  and without the field, a `why_test.go` case for `dependency` and for a gate reason, and a TUI
  capture at 80x24.
- Security: the reason is text from a gate, shown in the TUI and the CLI. Strip control
  characters with `store.Clean`, cap its length, and never put it in a prompt, an argument, or an
  environment variable. A gate still reads a payload as a hint and cue shows its text as data.
