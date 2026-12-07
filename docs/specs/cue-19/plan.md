---
size: large
stages: prd, engineering
rounds: 2
---

# Plan for CUE-19: Handle review feedback on your own PRs

## Why this size
- **product**: the task leaves open whether a run only notifies or also fixes code, and whether a run decides on nits for an approved PR. The answers set who the feature is for and what success means.
- **reach**: a fix run needs git push to your branch and comment replies. That changes what a run can do and which files it may change. The notify option does not.
- Two reasons give size large. The stages are `prd` and `engineering`. No `ux` stage: the output is one inbox item, not a journey across screens.

## prd
- Personas: product, user, maintainer
- Focus:
  - Notify only, or fix? Which one first, and is the other a later task?
  - What does a run do with an approved PR or a nit?
  - What feedback counts: which authors, which bots, which comment kinds?
  - What does success mean: time from comment to your first action?
- Scores:
  - scope-clarity: the notify-or-fix choice is made. 10: the PRD states what is in and out, with a reason.
  - trust: you let a run touch your own PRs. 10: no push or reply happens that you did not approve or define.
  - noise: you see only feedback that needs you. 10: bots, your own comments, and replies you already handled never open an item.
  - dev-listen-parity: the gap in "Not included" is closed or consciously kept. 10: the README states what remains.

## engineering
- Personas: security, go-engineer, operator, release-engineer
- Focus:
  - One job or two: a third item kind in `listen.gate.ts`, or a separate gate with its own limits and policy.
  - The notification source: `GET /notifications` with `If-Modified-Since`, the 60 second poll interval, and the cursor per PR.
  - The policy change for a fix run: git push, comment replies, `max_egress`, and guard tests for each.
  - The upgrade path: an existing `listen-team-review` install and its cursor keep working.
- Scores:
  - containment: a run reaches no more than the design says. 10: a guard test covers each new command and host, and none is broader than needed.
  - cursor-safety: no feedback is lost or handled twice. 10: tests cover a comment during a run, a 304, and a failed call.
  - upgrade: an existing install loses nothing. 10: no manual step except the install script.
  - testability: the gate and policy are tested like the existing ones. 10: `node --test` covers each new item rule with fake `gh`.

## spec
The spec covers the item key and data, the cursor, the filters (bots, own comments, repos), the policy and guard changes, the skill for the item, and the install and README updates. Split the work into two slices if the PRD picks fix: first the notify item, then the fix run with its policy.
