---
id: CUE-38
title: 'Choose which kinds of PR merge automatically'
status: Ready
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

Merging is the most frequent manual step. About 26 of the user's 235 messages in five days
are merge orders: "just merge", "merge it, dont need ci", "merged all open prs", "keep
merging :)". CUE-14 and CUE-17 added `auto-merge` for build PRs that a review approved.
Plan, stage, and spec PRs never merge automatically, and a task has up to five of them
before its build.

After `auto-merge` shipped, the user still asked "Why is … #134 and CUE-15 not being
merged?" (2026-11-08) and "why isnt auto merge merging the open PRs" (2026-11-09). On
2026-11-08 the user raised categories, and left it with "That's fine for now".

Let the user choose, for each kind of PR, whether it merges without a person:

- The kinds follow the lifecycle: triage plan, PRD, UX, engineering, spec, build.
- A setting for each kind: never, when its checks pass, or when a review approved it. The
  Settings screen (CUE-20) shows it.
- For a kind that waits for a person, the PR says what the person decides (the decision
  page of CUE-35).
- `auto-merge` says for each open PR why it does not merge, in `cue show` and in the PR.

## Open questions

- A merged spec is the approval to build. If specs merge automatically, where does the
  person approve: only the decisions that the spec marks as open?
- Should the size from triage set the default (a simple task merges its plan and spec
  automatically, a large task does not)?
- Which checks does a document PR have, since CI does not run on `backlog/` and
  `docs/specs/`?

## Source

The user's sessions, 2026-11-05 to 2026-11-09.
