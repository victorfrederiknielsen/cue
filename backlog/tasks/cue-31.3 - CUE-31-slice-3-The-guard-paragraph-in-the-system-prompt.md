---
id: CUE-31.3
title: 'CUE-31 slice 3: The guard paragraph in the system prompt'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-31.2]
---

## Description

Slice 3 of CUE-31: Share policy, triggers, and skill text across the jobs of a lifecycle. The approved documents are `docs/specs/cue-31/` and `docs/specs/cue-31.md`. Build on the code of the slices before this one, as it landed on main.

Move the Bash syntax rules of the guard into `SystemPrompt` (`internal/harness/claude.go:59-76`), and cut the repeated text from the dev-cue skills. The design is in `docs/specs/CUE-31/engineering.md`, section "`internal/harness`: the shared skill text".

The slice covers:

- One new paragraph in `SystemPrompt`: give each Bash call as one plain command with literal arguments, and the list of refused forms. Build the list of allowed variables from `sortedVars()` in `internal/guard/shell.go`, so that the text cannot drift from the guard. The text is a Go constant. It never comes from a lifecycle file, a skill, or a var.
- In each dev-cue skill under `contrib/dev-cue/skills/`: drop the guard paragraph and the `$CUE_INPUT` introduction, and keep one line that says cue's system prompt gives the guard rules and the item input. Each skill still reads well alone.
- The "Progress" and "A revision" sections stay in the skills. They describe the dev-cue gates, not cue.
- Tests: `internal/harness/fields_test.go` checks that the prompt has the paragraph and that its variable list equals `sortedVars()`. `contrib/dev-cue/skills.test.ts` checks that no skill repeats the guard paragraph.

Slice 3 does not depend on slice 2. It builds after slice 2 only to keep the order of the PRs.
