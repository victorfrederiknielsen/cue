---
id: CUE-33
title: 'Item counters and steps without a run'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

The dev-cue gates work around two things that the daemon does not have.

**A counter for an item.** The build gate limits the fix rounds and the merges of main
(`MAX_FIXES`, `MAX_MERGES`). It has no place to keep the count, so it counts commit
titles: "Fix CI for <task>, round " (`build.gate.ts:250-251`, `:275-276`). A commit with
another title, or a squash, breaks the count.

**A step that needs no run.** Some work is a decision and an API call, with no model: to
merge an approved PR, to merge main into a branch without conflicts, to close an item. A
protocol 2 item cannot reach done without a run, so the gate does this work inside its
`check` hook: "A protocol 2 item cannot reach done without a run, so the merge happens
here" (`build.gate.ts:288-289`, `auto-merge.gate.ts:5`). The effects:

- `check` is meant to list items, and it now changes the repository. The `check` hook of
  `build.gate.ts` is 215 lines.
- `auto-merge` is a job with no runs. Its work is visible only as gate checks: 602
  "quiet", 15 "failed". The user asked twice "why isnt auto merge merging the open PRs"
  and had no item to look at.
- A dry check needs a special flag so that it merges nothing (commit 87936df).

Add both to cue:

- An item has named counters in the store. A gate reads and raises them through the kit,
  and a job sets their limits.
- A gate can give an item an action hook: a step that the daemon runs as the gate, without
  a Claude Code run, and that has a result, a log, and retries like a run. The item shows
  it in the TUI and the inbox.

## Open questions

- Is the action a new hook, or a run of kind "gate" in the `runs` table?
- What may an action do? It runs with the gate's secrets and outside the guard, like every
  hook.
- `docs/design.md` changes: the item transition table.

## Risk

High. This changes the item state machine, and it needs the engineering stage.

## Source

Audit of `contrib/dev-cue`, the `gate_checks` table, and the user's sessions, 2026-11-09.
