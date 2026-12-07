---
id: CUE-44
title: 'Show a lifecycle as a graph'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

On 2026-11-08 the user asked for a lifecycle "rendered as a graph … with the gates and
handovers". CUE-16.2 and CUE-16.4 show a lifecycle as a list of its jobs in `cue jobs`,
`cue show`, and the TUI Jobs tab. A list does not show the order, the branches, or the
loops:

- triage sends a task to up to three council stages or directly to spec-draft;
- a review sends a build back for a revision;
- CI sends a build to a fix run;
- a person's merge is the hand-over between most stages.

An earlier idea is close to this one. On 2026-11-05, for `cue init`, the user said
"showing the SLDC in a timeline is kinda fun": the findings from code to production as a
timeline.

Show the graph of a lifecycle in the TUI and in `cue show lifecycle:x`:

- A node for each job, with its gate. An edge for each hand-over, with what passes (a
  merged PR, a status, a label) and who acts (a job, CI, a person).
- The count of items at each node now, so the graph also shows where work waits.
- The lifecycle file states the hand-overs, or the gates declare what they consume and
  produce, so the graph cannot drift from the jobs.

## Open questions

- The TUI rules apply: no line wider than the screen, one meaning per glyph and colour. Is
  the graph a vertical flow with indents, in place of boxes and arrows?
- Does the board of CUE-39 use the same stages as its columns?
- Is a rendered image (CUE-21) useful for the README of a lifecycle?

## Source

The user's sessions, 2026-11-05 and 2026-11-08.
