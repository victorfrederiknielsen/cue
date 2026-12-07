---
id: CUE-30
title: 'A default progress hook in the gate kit'
status: Ready
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-28, CUE-28.2, CUE-29]
---

## Description

CUE-6 and CUE-10 made the PR the place where a person follows a run: a draft PR with a body
that shows the state, a comment for each step, and the screens of a council round. The
code for this is in `contrib/dev-cue/lib.ts`, about 520 lines (`progressHook`, the body
and step comments, the screens, `endDraft`). Every dev-cue gate wires it by hand, and a
job outside dev-cue gets none of it.

Move it into the kit as a default: a gate that names a PR for its item gets progress in
that PR with one line.

- The kit writes the draft PR body, the step comments, and the end state from the progress
  records that the daemon already keeps (the `progress` table).
- A gate can replace the texts, and can add its own parts (the screens of a council).
- The dev-cue gates keep their texts and lose the wiring.

## Open questions

- Is the target always a GitHub PR, or does the kit take a writer, so a job can show
  progress in Slack or an issue?
- Which texts are fixed, and which come from the job?

## Source

Audit of `contrib/dev-cue`, 2026-11-09.
