---
id: CUE-42
title: 'Delete the branch and worktree when an item ends'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

Each stage of a task has its own branch and PR, so one task leaves up to seven branches.
After five days the repository had 153 merged branches. The assistant offered to delete
branches and worktrees after almost every PR in the user's sessions. The item folders in
the state folder also stay: `runs` has 224 MB and `items` 16 MB after 327 runs.

Clean up when an item ends:

- The ended hook deletes the remote branch when its PR is merged or closed. The kit gives
  this as part of the PR module (CUE-28), or the repository's "delete head branches"
  setting does it and `cue doctor` checks that the setting is on.
- The gate removes the item's worktree and local branch in the shared clone.
- The daemon removes the item folder and the run folders after a retention time, and
  keeps the journal and the outcome.
- A command removes what earlier runs left: `cue clean` lists what it will delete, and
  deletes after a confirm.

## Open questions

- How long does a run folder stay, and what must stay for `cue show run:x` and for run
  analytics (CUE-43)?
- A branch of a closed PR that was not merged may hold work that a person wants. Delete it
  only after the retention time?

## Source

The user's sessions and the state folder, 2026-11-09.
