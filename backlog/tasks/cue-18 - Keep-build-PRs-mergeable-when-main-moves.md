---
id: CUE-18
title: 'Keep build PRs mergeable when main moves'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: []
---

## Description

A build PR conflicts with `main` when another PR merges first, and nothing in cue fixes it:

- The `build` job reacts to failing CI and to review requests. It never brings `main`
  into its branch.
- A revision cannot fix it either. The run has no network and no git write, and the gate
  commits the run's files on top of the old PR head.
- `auto-merge` gets "refused" from GitHub for a conflicting PR.

On 2026-11-08, PR #134 (CUE-16) conflicted in `README.md`, `docs/design.md`, and
`internal/daemon/daemon.go` after PR #135 (CUE-15) merged. A person merged `main` into the
branch by hand. That commit is not cue's, so the review job stopped starting revisions on
the PR. Two tests also broke where the two features met, although each PR was green alone.

Let the `build` job keep its PRs mergeable:

- When an open build PR is behind `main`, the gate merges `main` into the branch. A merge
  without conflicts needs no run.
- When the merge conflicts, a run resolves it, with the task, the spec, and both sides of
  each conflict, as a fix round does today.
- The merge commit is cue's, so revisions keep working on the PR.
- CI runs again on the new head, and the review job reviews the new head. A green PR alone
  is not enough: the merge result must pass too.

## Open questions

- **When to merge `main`.** On every push to `main`, only when GitHub says the PR conflicts,
  or only before a merge.
- **Merge or rebase.** A merge commit keeps the review history; a rebase rewrites the head
  that reviews name.
- **Limits.** How many conflict rounds a PR gets, and what happens after the last one.
- **Other PRs.** Whether triage, council, and spec PRs get the same treatment. They change
  only `backlog/` and `docs/specs/`, so they conflict less often.
