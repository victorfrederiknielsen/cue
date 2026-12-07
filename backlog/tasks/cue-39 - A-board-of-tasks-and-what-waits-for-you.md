---
id: CUE-39
title: 'A board of tasks and what waits for you'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

cue shows jobs, items, and runs. The user thinks in tasks: one task goes through triage,
up to three council stages, a spec, a build, and a review, and each is an item of another
job. No screen shows a task across its jobs, so the user asks the assistant:

- "what the board looking like" (three times), "check inbox" (three times), "check what is
  stuck", "What is on board not compelted?", "do we have any incomplete work?", "so the pr
  is open?".
- On 2026-11-09 the user installed gh-dash "so I don't have to check the gibhub UI".

Show one board for a lifecycle, in the TUI and as `cue board` (or in `cue show
lifecycle:x`):

- One row for each piece of work that moves through the lifecycle, grouped by the key that
  its items share (for dev-cue, the task ID).
- The row shows the stage it is in, the item's status, the run if one is active, the PR
  link, and the age.
- The top section is "waits for you": PRs to merge, questions to answer, and stuck items,
  each with the one action that moves it on.
- Rows that are done leave the board after a short time.

This needs the lifecycle to know that items of different jobs belong together. CUE-16
groups jobs; it does not link their items.

## Open questions

- How does a lifecycle state the shared key: the item key, a field of the item data, or
  the PR?
- Is the board a new tab, or the Jobs tab grouped another way? The council's TUI rules
  apply (one meaning per key, glyph, and colour).
- Does the board read PR state from the gate checks, or does it call GitHub itself?

## Source

The user's sessions, 2026-11-05 to 2026-11-09.
