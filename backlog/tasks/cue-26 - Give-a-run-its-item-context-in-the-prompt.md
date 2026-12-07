---
id: CUE-26
title: 'Give a run its item context in the prompt'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

The first tool calls of nearly every run are the same. The run rebuilds by hand a context
that the daemon and the gate already know:

| Call | Runs (of 228) |
|---|---|
| `cue report probe` | 227 |
| Read `input.json` | 225 |
| `cue report started` | 223 |
| Read `task.md` | 130 |
| Read `spec.md` | 85 |
| Read `contrib/dev-cue/SUMMARY.md` | 102 |
| Read `docs/specs/README.md` | 39 (every spec-draft) |
| Read `AGENTS.md` | 63 |
| Read `ci.log` | 31 (every fix) |
| Read `plan.md` | 25 (every council) |

Each call is a turn that reads the whole context again. The review run reads `diff.md` in
chunks: 146 reads in 37 runs.

Let the prepare hook of a gate name the files that every run of the item needs, and let
the daemon put them in the first prompt:

- The item's input, and the files that the gate marks as context, are in the prompt, with
  a size limit for each file.
- The daemon records "started" when the run starts, so the run does not report it.
- The probe stays only where it tests something that the daemon cannot test.

## Open questions

- What is the size limit, and what does the run get for a file over the limit (a path and
  a line count)?
- A file in the prompt is read once and cached; a file read by a tool is in the context as
  well. Measure the token effect on a few runs before the change is general.
- Does the guard need a rule, since the daemon reads the files and not the run?

## Source

Analysis of 228 run transcripts, 2026-11-04 to 2026-11-09. That the prompt is cheaper than
the tool calls is an inference; the counts are measured.
