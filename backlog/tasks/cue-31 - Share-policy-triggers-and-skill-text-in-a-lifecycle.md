---
id: CUE-31
title: 'Share policy, triggers, and skill text across the jobs of a lifecycle'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

The job files of dev-cue repeat each other. 345 of their 635 non-blank lines are also in
another job file (54%). A reader cannot see what is special about one job, and a change to
a shared rule needs an edit in seven files.

Examples:

- The read-only command list of 13 lines (`cd`, `ls`, … `git rev-parse`) is in 7 files.
- The trigger block and its comment are in every job: "The sweep every 30m finds a change
  that no delivery announced. The secret is read only by the per-job route POST
  /hooks/<job>; the forwarder route POST /hooks ignores it."
- "Two tasks at once. The gate gives each item its task ID as its key, so the runs of one
  task never overlap." is in six files.
- In the skills, four of five repeat the guard paragraph ("A guard checks every tool call.
  Give each Bash call as one plain command with literal arguments…"), three repeat "You
  run inside cue. The items are in the JSON file `$CUE_INPUT`…", and the "Progress" and
  "A revision" sections repeat.

The lifecycle file (`dev-cue.lifecycle.yaml`, CUE-16) shares only `vars`, `cwd`, and
`secrets` today.

- The lifecycle file holds defaults for policy (commands, read and write paths), the
  trigger, and the limits. A job states only its differences.
- `cue show job:x` shows the full policy, and marks which lines come from the lifecycle.
- The text that every run needs (the guard rules for Bash, the item input, how to report)
  comes from cue, not from each skill. Much of it describes cue itself, so it belongs in
  the system prompt that the harness adds.

About 250 of the 635 YAML lines and about 60 lines of each skill go away.

## Open questions

- A default that allows more is a risk: a job gets a command that its author did not
  write. Does a job list its policy in full, with the lifecycle only allowed to narrow?
- CUE-20.2 added sources and a lifecycle level for settings. Does this task reuse that
  model?
- For job sources in TypeScript (CUE-15), is a shared constant enough?

## Source

Audit of `contrib/dev-cue`, 2026-11-09.
