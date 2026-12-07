---
id: CUE-18.2
title: 'CUE-18.2: Resolve conflicts between a build PR and main'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: [CUE-18]
---

## Description

Slice 2 of CUE-18: Keep build PRs mergeable when main moves. The approved documents are `docs/specs/cue-18/` and `docs/specs/cue-18.md`. Build on the code of the slices before this one, as it landed on main.

This slice adds the run that resolves a merge conflict. It builds on slice 1: `gitMerge`,
`mergeState`, `cueMade`, `pushLease` with `merge: true`, and the `ask` item with `cause: "merge"`.
The design is in `docs/specs/cue-18/engineering.md`, sections "The `merge` item", "The round
limit", and "`auto-merge.gate.ts`" (rule 6c).

Scope:

- A new `merge` kind in the data union of `build.gate.ts`: `{ ...common, number, head, round, conflicts }`.
  The ID is `<task>:merge@<head12>`, and the key is the task ID. The `prepared` schema gets `main`.
- `mergeState` step 7 gives a `merge` item for a content conflict in the files that a run may
  change, while the round is at most `MAX_MERGES = 3`. After that, and for a path in `FORBIDDEN`
  other than the task file, a path under `.github/`, or a conflict that is not a content
  conflict (a rename, delete, symlink, submodule, or binary), it gives the `conflict` ask from slice 1.
- `prepare` checks the head, records `main` in `prepared.main`, makes `out/wt` with the merge
  markers, and writes `conflicts.md` with each path, framed as data with a nonce.
- The run edits only the conflicted files and leaves no marker. `skills/build/SKILL.md` gets a
  section for the `merge` item.
- `ended` merges again in a clone, accepts changes only inside the conflict set, refuses a
  leftover marker line, applies `refuse`, repeats the workflow check, commits as `cue@localhost`
  titled `Resolve conflicts with main for <task>, round <n>`, and pushes with `pushLease`.
- Round counting from commit titles, as fix rounds are counted (`build.gate.ts:188-190`).
- `auto-merge` rule 6c: hold a build PR that has a `Resolve conflicts with main` commit until a
  trusted `cue:review pass` marker names the current head. A `skipped` marker does not count.
- Guard attack inputs in `internal/guard/attacks_test.go`, each refused by the build policy:
  `git merge origin/main`, `git checkout --theirs README.md`, `git commit -am x`,
  `git -c core.hooksPath=. status`, `git fetch origin`, `git push origin HEAD`,
  `git update-ref refs/heads/x HEAD`.
- Tests listed in the engineering document under "Tests" for the `merge` item, the refusals in
  `ended`, the round limit, and rule 6c.
- Docs: the item table in `contrib/dev-cue/README.md`, `docs/design.md:1612-1613`, and the
  `build.gate.ts` header.
