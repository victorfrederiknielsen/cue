---
id: CUE-22
title: 'Remove the most common tool errors in dev-cue runs'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

709 of 9,900 tool calls in the dev-cue runs return an error (7.2%), and the journal shows
a guard denial in 132 of 225 runs. A few causes give most of the errors. Each failed call
costs a turn, and the run then finds another way by trial.

| Count | Error | Cause |
|---|---|---|
| 232 | `No such tool available: Grep` (155) and `Glob` (77) | Five skills say "Find files with the Glob and Grep tools, not `find`". The runs do not have these tools. Every call fails, and the run falls back to Bash `grep` (1,783 calls). |
| 189 | guard: `sed -n N,Np` is not in `policy.commands` | The run wants a line range of a file. Every `sed -n` call fails. |
| 17 | guard: special parameter `$?` | |
| 17 | guard: heredoc | |
| 15 | guard: variable assignment before a command | `GOOS=linux go vet`, which AGENTS.md tells a developer to run. |
| 14 | guard: `find` | |
| 8 | guard: `git -C` | |
| 7 | `ls out/council`: no such folder | Council runs poll for a folder before a subagent makes it. |

Remove these causes:

- Find why Grep and Glob are absent in a run (`internal/harness/claude.go` writes allow
  rules for both). Then supply the tools, or change the text of the skills in
  `contrib/dev-cue/skills/`.
- For a line range, tell the run to use Read with `offset` and `limit`, or allow the
  read-only form `sed -n <range>p <file>` with an attack input for what the guard still
  refuses.
- Give the build run a way to vet the other platform without a variable assignment.
- Say in the skills which Bash forms the guard refuses, in one shared paragraph.

## Open questions

- Should the daemon count tool errors and denials per job and show the top shapes
  (`cue doctor` or the TUI), so the next cause is visible without a transcript analysis?

## Source

Analysis of 228 run transcripts and the run journals, 2026-11-04 to 2026-11-09.
