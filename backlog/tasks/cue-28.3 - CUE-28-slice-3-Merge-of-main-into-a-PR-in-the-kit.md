---
id: CUE-28.3
title: 'CUE-28 slice 3: Merge of main into a PR in the kit'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-28.2, CUE-29]
---

## Description

Slice 3 of CUE-28: A GitHub and git module in the gate kit. The approved documents are `docs/specs/cue-28/` and `docs/specs/cue-28.md`. Build on the code of the slices before this one, as it landed on main.

Slice 3 of 3 of CUE-28. It moves the merge code of `contrib/dev-cue/lib.ts`
(about 300 lines, section "merges of main", `lib.ts:1027-1320`) to the kit, after slice 2.
The design is in `docs/specs/cue-28.md` (the spec of slice 1) and
`docs/specs/cue-28/plan.md`. The merge design itself is `docs/specs/cue-18.md`.

Scope:

- `gitMerge`, `mergeSupported`, `parseStages`, `mergeTree`, `mergeConflicts`,
  `planConflicts`, `stateConflicts`, `workflowChanges`, `mainChanges`, `mergeState`,
  `mergeMain`, and their types (`MergeVerdict`, `Conflict`, `ConflictPlan`).
- The merge environment and options (`MERGE_ENV`, `MERGE_OPTS`) stay exactly as they are.
  They switch off hooks, rerere, and global config, and are a security rule.
- Some of this code is dev-cue specific: `cueMade` (`lib.ts:1178`) needs the App ID and the
  writer cache, and `planConflicts` knows the task file. Split each function into the
  generic part (kit) and the dev-cue part (stays), as slice 1 did for `commitAndOpenPr`.
  The slice's spec lists which functions split and how.
- Move `merge-fake.ts` to `internal/gate/kit/testdata` (the task says so), merge it with
  the `origin-fake.ts` of slice 1, and update the imports of `lib.test.ts`, `build.test.ts`,
  and `review.test.ts`.
- Move the merge tests of `lib.test.ts` (from line 1705, "merges of main") with the code.
- If a merge test sets a new attack input (a hook in the clone, a global config, a
  workflow file in the merge), add it to the kit test and to `internal/guard/attacks_test.go`
  only when the guard sees it.

Result: `lib.ts` holds only what is dev-cue's: task files, review and revision logic,
progress, screens, and the build and spec gates' helpers.
