---
id: CUE-41.3
title: 'CUE-41: "Decisions for you" as questions'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-41.2]
---

## Description

Slice 3 of CUE-41: Answer a run's question on its PR. The approved documents are `docs/specs/cue-41/` and `docs/specs/cue-41.md`. Build on the code of the slices before this one, as it landed on main.

This slice turns the "Decisions for you" list of a spec or stage document into questions
that the reviewer settles on the PR. It builds on slices 1 and 2: the typed question
record, `answerFrom`, `findAnswers`, and the PR comments exist on main. It follows
`docs/specs/cue-41/engineering.md` (the section "\"Decisions for you\" (slice 3)" and open
question 1) and `docs/specs/cue-41/ux.md` (journey 4 and "Decisions for you, in the PR
summary").

Scope:

- **The file.** The council and spec-draft skills write `out/decisions.json`
  (`[{"question", "suggest"}]`). The ended hook reads it with a schema and renders `d1`,
  `d2`, … in the PR summary, with the line "Merging accepts every suggestion that is not
  settled." A summary with no file renders as today.
- **Settling.** `answer d<n>: accept` marks the line "settled: <answer>, @login". One
  comment may settle several lines.
- **Other answers.** An answer that is not `accept` starts one revision with those answers,
  within `max_revisions`. `startRevision` takes only a review today (`lib.ts:1857`), so it
  gets a second source: `REVISE_ID_RE` accepts `revise@c<comment id>`, `answerFrom` is the
  trust check, and the "used" marker is keyed by the comment ID. The rules "revisions on",
  `max_revisions`, and `app_id` stay. The revision's outcome comment says which decisions it
  applied. When revisions are off or `max_revisions` is reached, cue posts **Not an
  answer**: "This PR takes no more revisions. Request changes in a review, or edit the
  document."
- **Open question of the engineering document.** Suggestion followed: build the comment
  source. If the build finds it too large, ship `accept` only and send other answers to a
  review. The build reports which one it shipped.
- **Tests.** `lib.test.ts`: `decisions.json` render, a summary with no file, `accept`,
  another answer, several answers in one comment, a settled line, an edited comment, revisions
  off, `max_revisions` reached, and the `d<n>` revise item. Update the skills tests.
- **Docs.** `contrib/dev-cue/SUMMARY.md` (the "Decisions for you" format), the council and
  spec-draft skills, and `contrib/dev-cue/README.md`.
