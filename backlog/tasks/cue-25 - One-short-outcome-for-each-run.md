---
id: CUE-25
title: 'One short outcome for each run'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

A run states its outcome in three places, and none has a fixed short shape:

- `out/summary.md`: 22 lines median for build (p90 64, max 113), 28 to 53 lines median for
  spec-draft and the councils.
- The last message of the session: 860 to 2,450 characters median, free prose with
  bullets.
- The text of `cue report done`.

The `summary` column of the `runs` table is empty for every dev-cue run (327 runs), so the
TUI and `cue show` have no outcome line to show. The user asked for status about ten times
in five days ("what the board looking like", "check inbox", "so the pr is open?").

In the last messages that were read, the first sentence is a usable outcome, such as
"I reviewed PR #165 (CUE-18.2) against its spec and found nothing substantial." The rest
repeats `out/summary.md`.

Give each run one outcome with fixed fields, and show it everywhere:

- A first line of at most about 100 characters: what the run did.
- The result link (PR), what the run could not do, and the decisions that wait for a
  person.
- `cue report done` takes it, the daemon stores it in `runs.summary`, and the TUI, `cue
  show`, the inbox, and the PR body read it from there.
- The skills stop asking for a second free-form summary.

## Open questions

- Is the outcome typed in the gate kit (a `t` type for the report), so a gate can refuse a
  run that gives none?
- How does `out/summary.md` for the PR body relate to it: the same text, or the outcome
  plus detail?

## Source

Analysis of 228 run transcripts and the `runs` table, 2026-11-04 to 2026-11-09.
