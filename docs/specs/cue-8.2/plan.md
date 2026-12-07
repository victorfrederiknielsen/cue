---
size: simple
stages: []
---

# Plan for CUE-8.2: A review starts a revision

## Why this size
A slice of CUE-8, whose design is approved in `docs/specs/cue-8/` and `docs/specs/cue-8.md`. It needs no council.

## spec
The trigger: a `changes` verdict of the review job starts a build revision. It adds `requestFrom` in both gates, `COMMENTED` reviews in `findRequests`, `by=review` on the `started` marker, the `stale` comment, the hand-push rule, `review-changes` in place of `review-changes-only`, and the README and design changes for "Revisions". Its rules are in the section "The trigger" of `docs/specs/cue-8/engineering.md`. The input is Open question 1 of `docs/specs/cue-8.md`.
