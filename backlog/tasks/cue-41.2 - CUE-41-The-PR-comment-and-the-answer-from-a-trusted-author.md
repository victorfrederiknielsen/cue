---
id: CUE-41.2
title: 'CUE-41: The PR comment and the answer from a trusted author'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-41]
---

## Description

Slice 2 of CUE-41: Answer a run's question on its PR. The approved documents are `docs/specs/cue-41/` and `docs/specs/cue-41.md`. Build on the code of the slices before this one, as it landed on main.

This slice shows a run's question on its PR and reads the answer from a comment. It builds
on slice 1: the question record, `CheckAnswer`, `TakeAnswer`, and the typed forms exist on
main. It follows `docs/specs/cue-41/engineering.md` (the sections "`internal/gate` and the
kit", "`contrib/dev-cue`", "Data and state", "Security", and "Rollout") and
`docs/specs/cue-41/ux.md` (decisions 4 to 13, journey 1, and "PR comments").

Scope:

- **Gate protocol.** A check `Request` (`internal/gate/v2.go:61-88`) gets
  `features: ["answers"]`. `OpenItem` gets `pr_link`, `question_n`, and `expired`. `Reply`
  gets optional `answers: [{item, text, by, comment}]`. `ProgressInfo` gets `kind`,
  `choices`, `suggest`, `n`, `expires`, and the unsent `answers` rows. `CheckReply` accepts
  `answers` only for waiting items of the gate's own job in the request's `open` list and
  calls the daemon's `reply` with `wait=true` and the source `github:<login>`. The kit
  version goes up by one. A gate reads answers only with the feature, so a new gate on an
  old daemon marks no answer read.
- **Receipts.** A new table `answer_results(item, comment, result, text, sent)` records each
  GitHub answer as accepted, queued, or refused. A queued reply that fails later also writes
  a row. The daemon schedules the item's progress hook, which posts the row. The gate cursor
  gets `answers: {<pr>: {updated, read}}`, stored by the daemon.
- **The comments.** `statusComment` and `waitHelp` (`contrib/dev-cue/lib.ts`) write the
  question comment by type, with a marker, the expiry, and the line "Do not paste a secret
  in an answer." The progress hook of a fix, ask, or revise item posts the question, receipt,
  and refusal comments on the PR in `item.data.number`, and opens no draft. A question of a
  build item with no PR fires the hook that opens the draft PR. A job with no progress hook
  stays inbox-only.
- **Reading answers.** `findAnswers` reads only PRs that hold a waiting question and whose
  `updated_at` changed (spike 1 of the engineering document: a new or edited comment moves
  `updated_at`). It shares the comment page of `findRequests` and the `REVISION_CALLS`
  budget, and runs with revisions off, with `CUE_DEV_TOKEN`. `answerFrom`, factored out of
  the writer branch of `requestFrom`, is the one trust rule, and the revision input uses it
  too and logs each edited comment that it leaves out. A comment is an answer only when its
  first line matches `^answer\s+[qd]\d+\s*:` in any case, has no cue marker, comes from a
  person with write access, is not edited, is newer than the question comment, and is not in
  the cursor's read list. A comment that fails the author or edit check gets at most one
  **Not an answer** per author per PR per check; a bot gets none.
- **Events and doctor.** `issue_comment` goes into `ForwardEvents`
  (`internal/daemon/forward.go:27`), the events of `build.yaml`, `council-prd.yaml`,
  `council-ux.yaml`, `council-engineering.yaml`, the testdata job sources, and
  `contrib/dev-cue/README.md`. `cue doctor` names each job event that a forward entry
  lacks.
- **Job load refusal.** The daemon refuses a job whose runs hold a GitHub write token for a
  repository where answers are read, because such a run could post `answer q1: done` as the
  person.
- **Security.** Name these attack inputs for `internal/guard/attacks_test.go`:
  `gh pr comment --body "answer q1: done"` and `gh api repos/o/r/issues/1/comments` from a
  run without the repo in `policy.repos`. Add trust tests for the gate: an edited comment, a
  bot, a reader, a comment older than the question, a replayed ID, a cue marker, a forged
  fence, `done` for a choice, another PR's ID, 500 non-writer comments (one refusal), no
  call without an `updated_at` change, no read without the feature, and no endless read after
  a receipt.
- **Docs.** `README.md`, `docs/design.md`, `contrib/dev-cue/README.md`, `SUMMARY.md`, and the
  release notes line: the flags, the upgrade order, the webhook line, and that a revision
  leaves out an edited comment.
