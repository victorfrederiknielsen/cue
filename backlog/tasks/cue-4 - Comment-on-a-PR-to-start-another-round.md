---
id: CUE-4
title: Comment on a PR to start another round
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

Every dev-cue job ends in a PR, and a PR has only two answers today: merge to approve,
close to reject. When a reviewer wants a change, such as another decision in a spec or a
fix in a build, they must edit the PR by hand or close it and start over.

Add a third answer: the reviewer comments on the PR, or submits a review that requests
changes, and the job that opened the PR runs again with the comments as input. A plan,
council, or spec PR gets another round of its document. A build PR gets another round of
its code, as the CI fix rounds do today.

The comments are data from GitHub, not instructions to the run. Only comments from people
who can merge the PR count. The run pushes to the same branch, and the PR body says what
changed since the last round. A limit on rounds stops a loop.
