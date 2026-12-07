# CUE-10.2: The dev-council skill writes the screens of each round

## Problem

Slice 1 of CUE-10 (on main) adds the gate side of the screen comments. The `progress` hook
of `council.gate.ts` reads `out/screens/round-<n>.txt` for the stage `ux` and posts one
comment for each round (`lib.ts:2316`, `postScreens`; `council.gate.ts:222`). No run writes
that file yet. The `dev-council` skill (`contrib/dev-cue/skills/dev-council/SKILL.md`)
does not know the file. So a `council-ux` PR still shows its screens only at the end.

Two facts shape the skill change:

- A retry keeps `out/` (`docs/specs/cue-10/engineering.md`, Section 1). A stale file from
  the earlier attempt would post a draft that the retry has not made.
- The job `council-ux` allows no `rm` and no `mv` (`contrib/dev-cue/council-ux.yaml`,
  `policy.commands`). The skill can write a file with the Write tool, and it can run `ls`.
  It cannot delete or rename a file. See "Decisions" below and Open question 1.

## Goal

When this slice is done, these are true. A reviewer can check each one in the `SKILL.md`
diff. The first real `council-ux` run checks the last one.

1. When `data.stage` is `ux` and `data.review` is not set, the skill empties each stale
   `out/screens/round-<n>.txt` at its start, after `started`.
2. In the same case, the skill writes the key screens of the current draft to
   `out/screens/round-<r>.txt` after the draft exists (step 6, round 1) and after each
   review round (step 7, round `r`), and then reports the round's step.
3. A file holds at most 3 screens, the key screen first. Each line has at most 78
   characters. Each screen has at most 22 lines. The screens come from the draft's
   mock-ups, never from the repository.
4. Any other stage, and a revision, write no screen file and empty none.
5. The rule "A progress report that fails does not stop the work" stays. A failed write of
   a screen file does not stop the work either.
6. `contrib/dev-cue/README.md` says what the skill writes and when.
7. Each round of the first real `council-ux` run has one comment with its screens.

## Not in scope

- The gate: `safeScreen`, the limits, the marker, `upsertComment`, and `progressHook`. Slice
  1 owns them. A gate change that this slice finds necessary goes to a new task.
- Any change to `council-ux.yaml`, the guard, the policy, or the secrets.
- Other stages (`prd`, `engineering`), the prototype, the `build` job, and revisions.
- A test of the skill. The skill has no test (`docs/specs/cue-10/engineering.md`, Section
  5). The reviewer reads the `SKILL.md` change.
- The "Screenshots" section of the final summary. It stays as step 9 says today.

## Design

All changes are text in two files. They follow the CUE-6.2 text of the same files: the
"Progress" section of `SKILL.md` and the "Progress" section of `README.md`.

### `SKILL.md`

**Step 2** gets a second paragraph, after the `started` and first `progress` commands, for
`data.stage` `ux` without `data.review`:

> Run `ls <dir>/out/screens`. For each file named `round-<n>.txt` that it lists, write the
> file again with the Write tool and the content of one blank line. The gate posts no
> screen for a file with no text. If the folder is missing, do nothing.

This is the "delete" of the task, done with the tools that the job allows. A retry then
posts nothing from the earlier attempt. The gate still keeps the comments that the earlier
attempt made, as CUE-10 describes.

**Steps 6 and 7** get one paragraph each, or one shared paragraph that both refer to. For
`data.stage` `ux` without `data.review`:

> After the draft exists, write its key screens to `<dir>/out/screens/round-<r>.txt` with
> the Write tool, where `r` is the round that just ended (1 after step 6, then 2, 3, and so
> on after each review round). Write no file when `r` is more than 6. Then run the round's
> progress report.

The order is fixed: write the file, then report. The report makes cue call the hook, and
the hook reads the file. With `data.rounds` of 1, no step 7 runs. The `Writing the summary`
report of step 9 then makes the hook post round 1.

**The screen file** (a new subsection "The screens", before "A revision"):

- A line `--- <title>` begins each screen. The title is plain text of at most 60 characters.
  A line inside a screen never starts with `--- `, because the gate would read it as a new
  screen.
- Write at most 3 screens. The key screen comes first: the one that a person needs to see
  to judge the design. The gate drops screens 4 and later.
- Keep each line at 78 characters and each screen at 22 lines. The gate cuts longer text
  and adds `[cut]`, so the author cuts first.
- Take each screen from the draft's mock-ups (the "Screens" section of the UX document),
  at 80x24. Copy the text as it is. Do not read the repository for a screen, and do not
  paste a path, a token, or a secret. The gate withholds the whole round for one match.
- The run writes the whole file in one Write call. It never edits the file in place.
  When a later round changes a screen, it writes the whole file again. Each change to
  the text edits the comment of the round, and the gate allows 3 edits for each round.
- A screen has no backtick, no link, no image, and no HTML. The gate replaces backticks and
  renders the text in a fenced block, so these show as plain text. The author leaves them
  out to keep the mock-up readable.

**Progress section.** Add one bullet: "A screen file is not a progress text. It goes in
`out/screens/`, not in the report. The report text carries no screen." Keep "A progress
report that fails does not stop the work" and extend it with: "A screen file that fails to
write does not stop it either."

**A revision.** Add one sentence: "A revision writes no screen file and empties none."

**Rules.** Add the screen files to the rule "Only you write `doc.md` and `summary.md`":
only the chair writes `out/screens/`. A persona writes only its own files in `out/council/`.

### Decisions made

1. **Empty the stale files, do not delete them.** The task says "delete `out/screens/`".
   `council-ux.yaml` has no `rm` in `policy.commands`. Adding `rm` would widen the policy
   for every `council-ux` call. The guard treats the arguments of a listed command as
   paths to read, so `rm` would delete any path that the policy lets the run read (see
   `internal/guard/bash.go:173`, `checkArgs`). An empty file has the same effect for the
   gate: `safeScreen` returns no screen for it, and `postScreens` posts nothing
   (`lib.ts:2335`).
2. **Write the file in place, not by a temporary name and a rename.** The task and the
   design say "by a temporary name and a rename". `mv` is not in the policy either, and
   the Write tool has no rename. One Write call writes at most 6 KB, so a read that sees a
   half file is unlikely. When it happens, the next hook call sees the full text and edits
   the comment once. The 3 edits for each round allow for that. A partial post is wrong for
   one minute at most.
3. **The round number is the step number.** Round 1 is the draft from the positions. Round
   `r` is the draft after review round `r`. This is the numbering of the step texts
   ("Round <r> of <n> done") and of `data.rounds`.
4. **The condition is `data.stage` is `ux`.** The gate uses the same condition
   (`council.gate.ts:222`). The prototype branch of `council-ux` has stage `ux` as well, and
   the gate decides what it posts. The skill does not look at `prepared.prototype`.

### `README.md`

In the Progress section, the bullet "The screens" says now: "The run writes
`out/screens/round-<n>.txt` (n from 1 to 6) after each round." Change it to name the
writer and the rules that the skill keeps:

- The `dev-council` skill writes the file for the stage `ux`, after the draft and after
  each review round, and then reports the step.
- It writes at most 3 screens, the key screen first, with at most 78 characters in a line
  and 22 lines in a screen, from the draft's mock-ups.
- At its start, it empties each stale file, so that a retry posts no draft of the earlier
  attempt.
- A revision writes none.

Keep the bullet at its current place and its current length rules (short sentences).
`docs/design.md` (line 1333) says "by a temporary name and a rename". Change it to "in one
write", to match decision 2.

## Security

No change to the guard, the policy, or the secrets. The skill writes with the Write tool,
which the guard confines to `<dir>/out/`, and runs `ls`, which `council-ux.yaml` allows.
The gate filters every screen with `safeScreen` (slice 1), so the skill's text is data.

What the spec refuses to allow: `rm` and `mv` in `policy.commands`. Open question 1 asks
the reviewer to confirm. If the reviewer chooses them, the build adds a Security section
and these cases to `internal/guard/attacks_test.go`: `rm -r ../..`, `rm /etc/hosts`,
`rm <dir>/out/../task.md`, `mv <dir>/out/screens/x /tmp/x`, and `mv` into a symlinked
`out/screens`.

## Tests

No new test. The skill has no test, as the engineering design says.

- `contrib/dev-cue/review.test.ts` mentions `SKILL.md`. The build runs the existing
  `contrib/dev-cue` tests, to check that the change leaves them green.
- A hand check on the first real `council-ux` run: each round has one comment with its
  screens, a retry shows no draft of the earlier attempt, and the gate log has no
  `refused:` line for a screen file. Say in the build PR summary that the hand check is
  still open.

## Open questions

1. **Empty the stale files, or allow `rm` and `mv`?** Suggestion: empty them, and write in
   place. It needs no policy change. It costs one race that the 3 edits of each round
   absorb. If you want a true delete and rename, change `council-ux.yaml` in a separate
   task with the guard tests above.
2. **Should the gate also ignore a file that the earlier attempt wrote?** Suggestion: no.
   The empty file covers it. A modification-time check needs the attempt's start time in
   the hook request, a Go change (`docs/specs/cue-10/engineering.md`, Open question 2).
3. **A run that ends right after its last round may post no screens for that round.** The
   hook runs at most once a minute. Suggestion: accept it. The "Screenshots" section of the
   summary carries the final screens.
