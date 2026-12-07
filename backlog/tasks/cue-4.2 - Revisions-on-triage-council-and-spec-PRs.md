---
id: CUE-4.2
title: 'Revisions on triage, council, and spec PRs'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: [CUE-4]
---

## Description

Slice 2 of CUE-4: Comment on a PR to start another round. The approved documents are `docs/specs/cue-4/` and `docs/specs/cue-4.md`. Build on the code of the slices before this one, as it landed on main.

Slice 1 gave build PRs revisions: a writer's "request changes" review starts one more run. This slice gives the same answer to the PRs of the document jobs: triage, the councils, and spec-draft.

From open question 11 of `docs/specs/cue-4.md` and section 8 of `docs/specs/cue-4/engineering.md`: the optional `number` and `review` fields in each gate's data, the poll before each gate's early return in `triage.gate.ts`, `council.gate.ts`, and `spec.gate.ts`, `commitRevision` in `lib.ts`, `checkOutput` on the first runs of the document jobs too, the "revision" section in the `dev-council`, `triage`, and `spec-draft` skills, and the tests in `plan.test.ts` and `spec.test.ts`. A council revision is one chair pass on the current document, then one review by every persona.
