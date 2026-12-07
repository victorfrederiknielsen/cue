---
id: CUE-28.2
title: 'CUE-28 slice 2: Draft PR and push in the kit GitHub module'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-28]
---

## Description

Slice 2 of CUE-28: A GitHub and git module in the gate kit. The approved documents are `docs/specs/cue-28/` and `docs/specs/cue-28.md`. Build on the code of the slices before this one, as it landed on main.

Slice 2 of 3 of CUE-28. It moves the draft PR and push code of `contrib/dev-cue/lib.ts`
into `internal/gate/kit/github.ts`, which slice 1 added. The design is in
`docs/specs/cue-28.md` (the spec of slice 1) and `docs/specs/cue-28/plan.md`.

Move these, with their tests, as slice 1 did:

- `commitFiles`, `remoteHead`, `openDraft` (`lib.ts:3280-3349`). `commitFiles` is dev-cue
  specific today (task status, screenshot paths); give it the `edit` hook of slice 1's
  `commitAndOpenPr`, and keep the dev-cue wrapper in `lib.ts`.
- `foreignCommits`, `pushOver`, `pushFinal` (`lib.ts:3352-3398`). The author `cue@localhost`
  becomes an option that defaults to `CUE_EMAIL`.
- `setPrBody`, `markReady`, `closePr`, `mergePr` (`lib.ts:3401-3443`). Keep the rule that an
  error names the status and never the response.
- A kit `graphql()` that `markReady` uses, and that `init-lib.ts` uses for its `graphql`
  path (the branch that slice 1 left in `init-lib.ts`).
- The comment primitives that `upsertComment` (`lib.ts:3200`) and `postOnce` use: read a
  page of comments, post one, edit one. `upsertComment` itself and its screen rules
  (`SCREEN_MARK`, the `SCREEN` limits) stay in `lib.ts`. Spec open question 1 of slice 1 asks
  the reviewer to confirm this.
- The GraphQL route and the comment `PATCH` route of `fakeGithub`.

Tests: move `pushOver ...` (lib.test.ts:1217-1248), `markReady ...` (1169), `mergePr ...`
(1591-1611), `upsertComment ...` (1450-1544, the screen part stays in dev-cue), and the
draft tests of `openPr`. Add a test that no pushed command holds the token. Raise
`kit.Version` only if slice 1 did not already cover the new exports; if it must rise, say why.
