---
id: CUE-32
title: 'Revisions as a feature of cue'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-28]
---

## Description

A revision is "a review or a comment on the PR starts another run on the same item, with
the comments as input". CUE-4, CUE-4.2, and CUE-8.2 built it for the dev-cue jobs. It is
the largest part of
`contrib/dev-cue/lib.ts`: about 1,020 lines (`findRequests`, `startRevision`,
`pollRevisions`, `reviseDocument`, the ledger), and 40 to 60 lines in each of five gates.

The gates do this work because the daemon has no model for it:

- The count of revisions and the record of used requests are HTML markers in PR comments
  (`lib.ts:719`, `lib.ts:908-976`). The gate reads them back on each check.
- A gate keeps a revised item alive by adding it again from its `open` and `stale` lists
  (`build.gate.ts:312-327`, `council.gate.ts:116-128`).
- A call budget protects the GitHub API (`BudgetError`, `lib.ts:764`).

The user met the gap from the other side on 2026-11-06: "had review feedback, so would
build pick it up or how is it suppsoed to trigger?"

Make the revision a state of an item in cue:

- The transition table gets "done item, new request → another run of the same item, next
  generation". The store keeps the count and the requests that a run has used.
- The gate only answers "which requests are new, and from whom" for its source. The kit
  gives the GitHub version of that answer.
- `max_revisions` is a job setting that the daemon enforces.
- The TUI and `cue show` show the revision number and what asked for it.

## Open questions

- Trust: who may ask for a revision? The rules in `requestFrom` (`lib.ts:1336`) are
  subtle, and they stay in force. A request text is input from a third party and never
  reaches an argument or an environment variable.
- How do the existing markers in open PRs move to the store?
- `docs/design.md` changes: the item transition table and recovery.

## Risk

High. This changes the item state machine, and it needs the engineering stage.

## Source

Audit of `contrib/dev-cue` and the user's sessions, 2026-11-09.
