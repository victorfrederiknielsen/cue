---
size: simple
stages: []
---

# Plan for CUE-28: A GitHub and git module in the gate kit

## Why this size
No reason for a council applies. The task moves existing code from `contrib/dev-cue/lib.ts` into the kit. It does not change what a run can reach: the token keeps reaching git through a credential helper. It adds no platform, no journey, and no open product question. The kit version change (KIT 8) follows rules that the kit already has, so the spec can answer it. The work is large, but size alone is not a reason.

## spec
The spec must cover:

- Where the module lives: one file in the kit, or a second embedded file that a gate imports only when it needs GitHub. Give a recommendation and the reason.
- The API of the module: `fetchBranch`, `github`, `commitAndOpenPr`, `openPr`, then `openDraft`, `pushOver`, `markReady`, `closePr`, `mergePr`, `upsertComment`.
- The lessons to keep, each with a test: the retry on "cannot lock ref" in `fetchBranch`, the page guard and call budget (`BudgetError`) in the GitHub client, and the token that reaches git only through a credential helper in the command.
- A fake GitHub for gate tests: how `draft-fake.ts` and `merge-fake.ts` move into `internal/gate/kit/testdata`.
- The upgrade path: what happens to gates that import the old kit after the kit version changes, and how the KIT number changes.
- The move of `lib.ts` and `init-lib.ts` (`github()`, `cleanText()`) to import the module, and the move of their tests.

Split the work into slices:

1. Git and GitHub base (`fetchBranch`, `github`, `commitAndOpenPr`, `openPr`) with `init-lib.ts` as the second user.
2. Draft PR and push (`openDraft`, `pushOver`, `markReady`, `closePr`, `mergePr`, `upsertComment`).
3. Merge of main into a PR (`mergeState`, `mergeMain`, conflicts), a later slice as the task says.
