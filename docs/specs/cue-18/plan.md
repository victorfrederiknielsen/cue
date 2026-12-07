---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-18: Keep build PRs mergeable when main moves

## Why this size
One reason applies: **reach**. The `build` gate would push merge commits to PR branches. A run would also change files that hold conflict markers. This widens what the gate may write and what a run may change, as `docs/design.md` describes for the `auto-merge` gate.

Other reasons do not apply:
- **state**: the task adds no store schema and no protocol change. It reuses the existing marker and item data. The engineering stage confirms this.
- **platform**: no new platform or install path.
- **journey**: no new screens or commands.
- **product**: the open questions (when to merge, merge or rebase, limits, other PRs) are design choices. The engineering council can settle them.

## engineering
- Personas: security, go-engineer, maintainer, release-engineer
- Focus:
  - When does the gate merge `main`: on every push to `main`, only when GitHub reports a conflict, or only before a merge?
  - How does the gate push the merge commit with `CUE_DEV_TOKEN`, and how does it keep that commit as cue's, so that the review job still starts revisions?
  - How does a conflict run get the task, the spec, and both sides of each conflict, with no network and no git write? Which files may it change?
  - How many conflict rounds does a PR get, and what happens after the last one?
  - How does CI and review run again on the new head, and does the merge result need its own check? Do triage, council, and spec PRs get the same treatment?
- Scores:
  - containment: the gate and the run get no more reach than the task needs. 10: every write is pinned to the head SHA, the token scope does not grow, and a run cannot change a file outside the conflict set.
  - revisions-keep-working: the review job still starts revisions after a merge. 10: the merge commit counts as cue's commit in every case, and a hand-made merge is handled as well.
  - bounded-effort: the feature stops when it cannot succeed. 10: the round limit is code, the last round ends in a clear state, and one stuck PR cannot loop or block other PRs.
  - merge-result-safety: the merged head is as safe as a green PR. 10: CI and review run on the new head, and `auto-merge` never merges an unchecked head.
  - fit-with-gates: the design uses the existing gate, marker, and item model. 10: no new store state and no change to the job protocol.

## spec
The spec must cover the trigger rule, the merge and push steps in the `build` gate, the conflict-run input and output, the round limit and its end state, the marker or item data that records the merge, and the tests (a clean merge, a conflict, a hand-made merge, and the round limit). Update `docs/design.md` and `README.md`. Split into two slices: (1) the clean merge in the gate, (2) the conflict run and its limit.
