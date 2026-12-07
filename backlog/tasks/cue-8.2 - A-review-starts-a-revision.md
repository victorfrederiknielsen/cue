---
id: CUE-8.2
title: 'A review starts a revision'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: [CUE-8]
---

## Description

Slice 2 of CUE-8: Review open build PRs. The approved documents are `docs/specs/cue-8/` and `docs/specs/cue-8.md`. Build on the code of the slices before this one, as it landed on main.

The trigger: a `changes` verdict of the review job starts a build revision. It adds `requestFrom` in both gates, `COMMENTED` reviews in `findRequests`, `by=review` on the `started` marker, the `stale` comment, the hand-push rule, `review-changes` in place of `review-changes-only`, and the README and design changes for "Revisions". Its rules are in the section "The trigger" of `docs/specs/cue-8/engineering.md`. The input is Open question 1 of `docs/specs/cue-8.md`.
