---
id: CUE-1
title: Add a build job for Ready tasks
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

A task with the status Ready has an approved spec in `docs/specs/`. A cue job should
build it: write the code and the tests in a checkout, and open a PR that also moves the
task to Done. Merging the PR approves the code.

Follow the spec-draft job in `contrib/dev-cue`: the run writes only to its item's `out/`
folder, and the gate's ended hook makes the commit, pushes, and opens the PR. The open
question is how a run that writes code works within that rule, because code needs a
writable checkout and a way to run the tests.
