---
size: simple
stages: []
---

# Plan for CUE-32.3: CUE-32.3: Delete the old revision code

## Why this size
A slice of CUE-32, whose design is approved in `docs/specs/cue-32/` and `docs/specs/cue-32.md`. It needs no council.

## spec
This slice follows CUE-32.2 and ships one release after it. Its design is in
`docs/specs/cue-32/engineering.md`, "Rollout" step 4 and "Data and state: The markers".

Delete `pollRevisions`, `startRevision`, `findRequests`, the keep-alive of `open` and
`stale` revise items in the five gates, and the `revise` item kind. Delete the marker
import. Stop the `started`, `refused`, and outcome markers; the comments stay, without the
marker. Keep the `revisions on`, `cue:review`, and `cue:automerge` markers. Remove the
`vars.max_revisions` fallback in `internal/job`. Keep `reviseDocument` and `commitRevision`.
Update `docs/design.md` and the READMEs to say that the store is the only record of the
count.
