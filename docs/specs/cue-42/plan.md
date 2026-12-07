---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-42: Delete the branch and worktree when an item ends

## Why this size
- **state**: the daemon deletes item and run folders after a retention time. The design must say what stays for `cue show run:x` and for run analytics (CUE-43), and how `cue clean` treats folders that earlier runs left.
- **reach** does not apply: the gate and the ended hook already own the worktree, the branch, and the PR. The task adds no new access for a run.
- **product**, **journey**, and **platform** do not apply: the task names the user, the scope, and the four commands. `cue clean` is one command with a confirm.

## engineering
- Personas: go-engineer, operator, security
- Focus:
  - What stays after retention: journal, outcome, and what `cue show run:x` and CUE-43 read?
  - How long does each folder stay, and is the time a setting?
  - Remote branch: the PR module (CUE-28) or the repository setting plus a `cue doctor` check?
  - A closed PR that was not merged: delete its branch at once, or only after the retention time?
  - How does `cue clean` find old folders, list them, and delete them safely while a run is active?
- Scores:
  - data-safety: no work that a person may want is lost. 10: an unmerged branch and a live run folder survive every cleanup path.
  - analytics-intact: `cue show` and CUE-43 work after cleanup. 10: the design lists each field that stays and a test reads it after deletion.
  - old-state: earlier runs clean up without manual steps. 10: one `cue clean` removes every old folder and branch, with a list first.
  - guard-fit: each delete is an allowed action. 10: the guard policy permits the gate and hook deletes, and nothing else.

## spec
The spec covers the four parts: the ended hook, the gate cleanup, the daemon retention, and `cue clean`. It sets the retention times and the unmerged-branch rule. Split into slices: (1) the gate removes worktree and local branch, and the hook or setting removes the remote branch, with the `cue doctor` check; (2) the daemon retention; (3) `cue clean`. Slice 1 depends on CUE-28 if the PR module owns the remote delete.
