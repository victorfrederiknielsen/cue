---
size: simple
stages: []
---

# Plan for CUE-24: Do not start a fix run without a CI log

## Why this size
No reason for a council applies. The change is inside one gate, `contrib/dev-cue/build.gate.ts`. The code already shows the design: the gate fetches the log in the prepare step (line 436) and decides on a fix item in the check step (line 282). It does not change the guard, the sandbox, secrets, or egress, so it is not **reach**. It adds no store schema or protocol. It adds no platform, no journey across screens, and no open product question: the task states the wanted behavior.

## spec
The spec must cover these points. It should stay one slice.

- Where the gate checks the log. Today the check step adds a fix item without a log, and the prepare step downloads it later. Decide whether the check step fetches the log before it adds the item, or the prepare step fails the item early. Reason: a fix item that is added and then refused still costs a round.
- The order of sources: the job log, then the check run annotations, then a rerun of the failed job and a new download. State the limit on reruns, so one failed PR cannot loop.
- The end case: when no source gives the failure, the gate adds an inbox ask with the reason. It does not count a fix round (`MAX_FIXES`). Round counting uses the job's own "Fix CI for" commits, so a refused item already uses no round. Check that the ask item id does not repeat on every poll.
- Revisions: a revision whose review asks to fix CI gets the same log as a fix run. State how the gate detects that request, or whether it always attaches the log to a revision on a red head.
- The open question in the task, to store the log at first sight of the failure. The spec should choose with a reason. Suggested default: do not store, because the three sources cover the case, and stored logs add state.
- Tests with a fake GitHub for each source: a 404 log, an annotation fallback, a rerun, and no source.
