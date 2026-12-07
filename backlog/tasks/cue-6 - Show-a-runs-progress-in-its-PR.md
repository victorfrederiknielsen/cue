---
id: CUE-6
title: Show a run's progress in its PR
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

A dev-cue job opens its PR only when the run ends, in the gate's `ended` hook. A council
run takes up to 90 minutes and several rounds, and a build run takes up to an hour. While
it runs, a person sees nothing on GitHub, and must look in cue to know how far it is.

Show the progress in the PR while the run works:

- The gate opens the PR as a draft when the work starts, so the PR exists from the first
  minute.
- After each step, such as a council round, the run reports its progress. The PR body
  shows the overall state, such as "Round 2 of 3: 4 of 5 personas approve; open: Ubuntu
  first?". A comment per round keeps the history.
- At the end, the gate writes the final document and summary, and marks the PR ready for
  review.

The preferred design: the run reports progress to cue (such as
`cue report progress <ref> "<text>"`), and cue calls a new gate hook that updates the PR
with the token. The run keeps no network and no token, the hook stays the only place that
writes to GitHub, and cue can limit how often a run updates the PR.

An acceptable alternative: the job grants the run `gh pr comment` and `gh pr edit` through
`policy.egress`, with the token per call, as `listen-team-review` posts reviews today. It
needs no change to cue, but the run then writes to GitHub itself, and the guard cannot
easily keep it to its own PR.

This relates to CUE-4: review comments on a PR start another round. The run's updates and
the reviewer's comments then form one conversation on the PR.
