---
id: CUE-17.2
title: 'The review App and the review job''s approvals'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: [CUE-17]
---

## Description

Slice 2 of CUE-17: Merge only PRs that a review approved. The approved documents are `docs/specs/cue-17/` and `docs/specs/cue-17.md`. Build on the code of the slices before this one, as it landed on main.

This slice follows slice 1 (the `auto-merge` rule "approved"). It covers the sections
"lib.ts", "review.gate.ts", "build.gate.ts", "Data and state", "Security", "Rollout", and
"Spikes" of `docs/specs/cue-17/engineering.md`.

Add a second GitHub App, `vic-cue-review`, for the `review` job's reviews. Its token,
`CUE_REVIEW_TOKEN`, is a separate secret that only the review gate's hooks get.

Code changes:

- `github()` (`lib.ts:354`) gets an optional `token` in `init`. Only the review POST passes
  `CUE_REVIEW_TOKEN`.
- `RevCtx` gets `reviewBotId`, read by `revCtx` from `vars.review_bot_id`. `requestFrom`
  (`lib.ts:1001`) accepts a `CHANGES_REQUESTED` review from that bot ID with a trusted
  "changes" marker. It logs one line when it ignores a bot review.
- The `review` job posts `APPROVE` for a pass and `REQUEST_CHANGES` for "changes", with
  `commit_id` set to the head. A pass on a steering path posts `COMMENT`. The rerun check
  finds the earlier review by `user.id`. The `cue:review` marker stays on `CUE_DEV_TOKEN`.
  Without `review_bot_id`, the job reports no item.
- `review_bot_id` gets its real value in `auto-merge.yaml`, `review.yaml`, and `build.yaml`.
  `review.yaml` adds `CUE_REVIEW_TOKEN` to `gate.env`. `build.gate.ts` declares the var.
- `app-token.sh` narrows its `review` permission set to pull requests write and metadata read.
- The README section "Install" gets the setup steps in the engineering design.

Tests: `review.test.ts`, `lib.test.ts`, a shipped-file test next to
`internal/gate/contrib_test.go` (the token is in `gate.env` of `review.yaml` only, in no
`policy.env`, and the three files carry one `review_bot_id`), and `TestReviewPolicyAttacks` in
`internal/guard/attacks_test.go` with the four attack inputs of the engineering design.

A person completes setup steps 1 to 5 and spike 1 before this slice builds.
