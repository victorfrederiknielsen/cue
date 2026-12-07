---
size: simple
stages: []
---

# Plan for CUE-32.2: CUE-32.2: The kit and the gates send requests

## Why this size
A slice of CUE-32, whose design is approved in `docs/specs/cue-32/` and `docs/specs/cue-32.md`. It needs no council.

## spec
This slice follows CUE-32 (slice 1: store and transition). Its design is in
`docs/specs/cue-32/engineering.md`, sections "The kit", "The import", "The gates", and
"Rollout" steps 2 and 3.

Move the trust rules from `contrib/dev-cue/lib.ts` into `internal/gate/kit/github.ts`, with
their tests: `requestFrom`, `canWrite`, `cueMade`, `cueMadeHead`, `isPerson`, `prCounts`,
`stopLifted`, the ledger, `readComments`, and `readReviews`. Write the three new functions:
`requests` (the rewrite of `findRequests`), `revisionInput` (for `prepare`), and
`postNotice`. `requests` keeps every rule of today, each with a test.

Add the one-release import. The kit reports each trusted `started` marker as
`imported: "used"`, each trusted `refused` marker as `imported: "refused"`, and the review ID
of each open `:revise@` item as `imported: "used"`. The import is safe to run twice.

Change the five gates to call `requests`, add each request to the base item, post each
notice, and branch on `item.revision` in `prepare` and `ended`. The gates keep the old
`revise` code for items that exist, and report no new ones. Add the `test/upgrade-check.sh`
case and let `cue upgrade-check` list open `:revise@` items.
