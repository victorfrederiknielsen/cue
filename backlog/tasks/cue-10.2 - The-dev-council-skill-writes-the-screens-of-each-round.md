---
id: CUE-10.2
title: 'The dev-council skill writes the screens of each round'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: [CUE-10]
---

## Description

Slice 2 of CUE-10: Show a council's screens in its PR while it runs. The approved documents are `docs/specs/cue-10/` and `docs/specs/cue-10.md`. Build on the code of the slices before this one, as it landed on main.

This slice follows slice 1 (CUE-10), which adds the gate side: `safeScreen`, the limits,
the `screens` marker, `upsertComment`, and the hook that reads
`out/screens/round-<n>.txt`. It covers the "Skills" section of
`docs/specs/CUE-10/engineering.md`.

Change `contrib/dev-cue/skills/dev-council/SKILL.md`, for the `council-ux` job only:

- At the start (step 2, after `started`), delete `out/screens/`. A retry keeps `out/`, so
  a stale file would post a draft of the earlier attempt.
- After the draft exists (step 6) and after each review round (step 7), write the key
  screens of the current draft to `out/screens/round-<r>.txt`, by a temporary name and a
  rename. Use the screen file format: a line `--- <title>` begins each screen. Write at
  most 3 screens, with the key screen first.
- Then report the step as CUE-6.2 says. The step text carries no screen.
- Keep each line at 78 characters and each screen at 22 lines. Take the screens from the
  draft's mock-ups, not from the repository.
- A revision writes no screens. The rule "A progress report that fails does not stop the
  work" stays.

Add the skill's file convention to the Progress section of `contrib/dev-cue/README.md`.
The skill has no test. The reviewer reads the `SKILL.md` change. Check by hand on the
first real `council-ux` run that each round gets one comment.
