---
id: CUE-42.3
title: 'CUE-42: The remote branch sweep'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-42.2]
---

## Description

Slice 3 of CUE-42: Delete the branch and worktree when an item ends. The approved documents are `docs/specs/cue-42/` and `docs/specs/cue-42.md`. Build on the code of the slices before this one, as it landed on main.

Delete the remote `cue/*` branches that built up: 153 merged branches in five days. The
slice is independent of slices 1 and 2. The design is in
`docs/specs/cue-42/engineering.md`, section "`contrib/dev-cue`: the remote branch". It does
not wait for CUE-28.

Add `sweepBranches` to `contrib/dev-cue/lib.ts`. The `check` hook of the council, spec,
triage, and build gates calls it at most once a day. A new optional cursor field, `swept`,
holds the time of the last sweep. Each gate sweeps only the branches that match its own
`branchPattern(suffix)` (`lib.ts:1822`). Names come from `git ls-remote origin
'refs/heads/cue/*'`. For each branch:

1. Find the PR with that head by the API. Skip a PR from a fork.
2. Read the PR state again from the API. Merged: delete. Closed, not merged, closed more
   than `branch_keep` ago (a new gate variable, 30 days by default), and cue made the head
   commit (author and committer both have cue's `user.email`, `lib.ts:185`): delete.
   Anything else: keep and log it.
3. Delete with `git push --force-with-lease=refs/heads/<b>:<pr.head.sha> origin
   :refs/heads/<b>`, with the credential helper. Git refuses when a person pushed later.
4. Stop after 20 deletes or 20 seconds. A sweep error is logged and never fails the check.
   The hook writes `swept` after a partial pass too.

The first pass lists only: with no `swept`, it deletes nothing and logs the branches that
it would delete and the `cue/*` branches that match no gate's pattern. It never deletes a
`-proto` or `-screens` branch. After a delete it logs a hint to turn on "Automatically
delete head branches".

After the sweep, run `git -C <clone> fetch --prune origin
'+refs/heads/cue/*:refs/remotes/origin/cue/*'`. Reuse the retry of `fetchBranch`
(`lib.ts:347-349`) for "cannot lock ref", and skip after the retries. Never run `git gc
--prune=now` in the shared clone.

Tests, with `node --test` and a fake GitHub: the delete and keep cases, the list-only first
pass, the 20-delete and 20-second limits, and the prune refspec and retry. The release notes
say how to keep branches: set `branch_keep` higher.
