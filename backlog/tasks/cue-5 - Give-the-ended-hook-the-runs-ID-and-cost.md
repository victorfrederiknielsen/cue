---
id: CUE-5
title: Give the ended hook the run's ID and cost
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

A gate's `ended` hook gets the item, the vars, and the item folder, but not the run that
did the work. So a PR that a dev-cue job opens cannot name its run or say what it cost,
and a reviewer cannot find the run's log or judge the cost from the PR.

Give the `ended` hook the ID of the item's last run and its cost in USD, and the total
cost of all the item's runs. A council run's cost already includes its subagents. The dev-cue
gates then put them in the PR footer, such as `run:rat36 · $1.87`.

Later, cue may break a run's cost down per subagent from the harness's output, for
analytics. That is out of scope here, but the data that the hook gets should not block it.
