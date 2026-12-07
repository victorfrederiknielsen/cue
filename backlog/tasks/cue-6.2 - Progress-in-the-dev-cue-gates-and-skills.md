---
id: CUE-6.2
title: 'Progress in the dev-cue gates and skills'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: [CUE-6]
---

## Description

Slice 2 of CUE-6: Show a run's progress in its PR. The approved documents are `docs/specs/cue-6/` and `docs/specs/cue-6.md`. Build on the code of the slices before this one, as it landed on main.

The dev-cue gates and skills use the `progress` hook that slice 1 added to cue: `safeText`, `SECRETS` in `lib.ts` and the scan of `summary.md` and `doc.md`, `progressBody`, the draft PR in the first `progress` hook, `ended` per reason, the GraphQL `markPullRequestReadyForReview` call, `check` that skips drafts, the refresh of `contrib/dev-cue/.cue/gate.ts`, the `dev-council` and `build` skill changes, and the dev-cue docs. The input is Open question 1 of `docs/specs/cue-6.md`, and the sections "`contrib/dev-cue`: the gates", "The text that reaches GitHub", and "Skills" of `docs/specs/cue-6/engineering.md`.
