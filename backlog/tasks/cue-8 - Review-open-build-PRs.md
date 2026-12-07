---
id: CUE-8
title: Review open build PRs
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

A build PR waits for a person to read the code. Today the person also writes every
request for changes by hand, and a small PR with no real problem still waits for them.

Add a `review` job to dev-cue that reviews each open build PR:

- It takes an open PR of a `cue/<task>-build` branch when the PR head is new: after the
  first build, a revision, or a CI fix.
- The run reads the spec, the task, and the diff, and reviews the code. It sorts each
  finding as substantial (a bug, a gap against the spec, a missing test, a security
  problem) or a nit (style, naming, wording).
- With substantial findings, it posts a GitHub review that requests changes, with line
  comments, and the build job runs a revision with that feedback.
- Nits are left out of the review and do not start a revision.
- With no substantial findings, it approves the PR.

The run keeps no network and no token. The gate's `ended` hook posts the review, as the
build gate posts its PR today.

## Open questions

- **Who may start a revision.** Today only a writer's request for changes starts a
  revision, and a request from a bot starts nothing (see "Revisions" in
  `contrib/dev-cue/README.md`). The review job must be allowed to start one, and nobody
  else must gain that power. One option: trust a request that carries a marker that the
  App posted, as the revision markers do today.
- **Who approves.** The App opens the build PR, and GitHub does not let the author of a
  PR approve it. The approval needs a second identity, such as a second App, or a
  comment and a label in place of a GitHub approval.
- **What approval means.** Merging stays the person's decision, unless the user chooses
  auto-merge.
- **The loop.** The review, the revision, and the next review form a loop. It must stop:
  `max_revisions` already limits revisions per PR, and `cue-stop` stops them. Decide
  whether the review job needs its own limit, and what happens when it still finds
  substantial problems at the limit (a `stuck` item in the inbox, as a CI fix does).
- **The line between a nit and a finding.** It must be stable, so the same code does not
  pass on one run and fail on the next. Write the rule in the skill, with examples.

This relates to CUE-4 (revisions) and CUE-6 (a run's progress in its PR).
