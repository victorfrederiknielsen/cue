---
id: CUE-10
title: "Show a council's screens in its PR while it runs"
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: [CUE-6.2]
---

## Description

A UX council run takes up to 90 minutes and several rounds. Each round drafts and reviews
screens. With CUE-6.2, the PR shows the run's progress while it works, but only as one
line of text per report, such as "Round 2 of 2: 3 of 4 approve". The screens reach the PR
only at the end, in the "Screenshots" section of the summary
(`contrib/dev-cue/SUMMARY.md`). A person who follows the PR cannot see the draft screens
of a round, and cannot react to them before the run ends.

Show the council's screens in its PR while it runs:

- After each round, the run reports the key screens of the current draft, as text
  captures, such as the mock-ups that the "Screenshots" section shows today.
- The gate posts them on the PR, for example as one comment per round with the screens of
  that round, next to the step comment of CUE-6.2.
- The final PR body keeps the "Screenshots" section as today.

## Open questions

- **The text that reaches GitHub.** CUE-6 sends each run text as one line of at most 200
  characters, in an inline code span, after a secret scan (`docs/specs/cue-6/engineering.md`,
  "The text that reaches GitHub"). A screen is many lines. It needs its own rules: a fenced
  code block that the text cannot close, a size limit per screen and per round, and a
  secret scan of every line. Images and links must stay impossible, so a run with no
  network cannot send data out through the PR.
- **How the run reports screens.** `cue report progress` keeps one line. Options: a new
  report verb or flag that names a file in `<dir>/out/`, which the gate reads, or a file
  convention per round that the progress hook reads. The run must not reach GitHub itself.
- **Which jobs.** `council-ux` first. Decide whether the other councils, and the
  prototype of `council-ux`, also post per round.
- **The limits.** How many screens per round, and how many comments per PR, so a long
  council does not flood the PR.
