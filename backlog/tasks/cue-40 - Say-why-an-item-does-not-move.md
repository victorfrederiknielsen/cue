---
id: CUE-40
title: 'Say why an item does not move'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

When work stops, the user asks the assistant to find the cause, and the assistant reads
the database, the journals, and the daemon log. Cases from five days:

- 2026-11-07: "How come we are getting stuck with depenencies as well?" Builds waited on
  spikes and on other tasks.
- 2026-11-08: "Why does the gate fail when multiple are triggered?" Gates raced on one
  clone.
- 2026-11-08: a review was dropped twice, because the webhook cap was reached (12 per
  hour, later 60).
- 2026-11-09: "queue full is causing problems, whats happening?"
- 2026-11-09: "it's not pickcing up on re-reviews anymorte". `gh` could not read its
  config in the sandbox.
- A stale token, a missing secret in the keychain, and the 5-hour usage limit of the
  model ("You've hit your 5-hour limit", 2 runs).

CUE-3 shows why a gate hook failed. It does not cover an item that waits, or work that
never became an item.

Add `cue why <item or job>` and the same text in the detail block of the TUI. It names
one cause from a fixed list, with the evidence and the action:

- waits for a person (question, PR to merge);
- waits for another item or a dependency;
- held, paused, or at a limit (parallel runs, queue, rounds, cost, webhook cap);
- a hook fails (with the CUE-3 reason), or a secret cannot be read;
- the gate does not list it (the last check, its result, and its age);
- the model limit is reached, with the reset time.

For a job with no items, it says when the gate last ran, what started it, and what it
returned.

## Open questions

- Can a gate give a reason for work that it sees and does not list ("PR #134: not
  approved yet")? That needs a new field in the gate's answer.
- Which causes can the daemon know without the gate?

## Source

The user's sessions and the `runs` and `gate_checks` tables, 2026-11-05 to 2026-11-09.
