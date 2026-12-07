---
id: CUE-35.2
title: 'Word limits for stage documents, and a trial of the two-document build'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-35]
---

## Description

Slice 2 of CUE-35: Specs that a person can approve in two minutes. The approved documents are `docs/specs/cue-35/` and `docs/specs/cue-35.md`. Build on the code of the slices before this one, as it landed on main.

Slice 1 adds the decision page and the build appendix. This slice limits the stage
documents and tests the "refer, do not restate" rule.

**Word limits.** `council.gate.ts` refuses a stage document over its limit: 1,500 words for
`prd`, 2,000 for `ux`, and 2,500 for `engineering`. These are the numbers in the stage
guides (`skills/dev-council/stages/`). The count skips fenced blocks, as the engineering
and UX guides say. A stage with no limit has no check. The check runs in `ended`, before
the prototype is pushed, and in the revision's `validate`. The error holds the counts
only, and says how to fix the document. The limit is fixed for each stage and does not
scale with the size that triage gave the task. The 55 existing stage documents stay as
they are. Update the three stage guides and `skills.test.ts` so that the written limits
and the checks agree.

**Refer, do not restate.** For a task with an engineering stage, the spec holds the scope
of the slice, the differences from the engineering document, and the settled questions,
with references to its sections. It does not copy the document's design. The spec-draft
skill says so. This rule applies only after a person has tried it on one finished task
with an engineering stage: the spec-draft run writes a short spec, the build run builds
from the spec and the engineering document, and the person compares the result with the
existing build. If the build misses detail, the spec keeps the design in its appendix and
the rule becomes a limit on repeated text only. This is an open question for the spec of
this slice, because it needs a person.

Covers the task's changes 3 and 4, and its first open question.
