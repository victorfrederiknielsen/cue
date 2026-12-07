---
id: CUE-43
title: 'Run analytics: where runs spend turns, tokens, and errors'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

On 2026-11-06 the user asked for a way to "retrieve the CC logs … analyze and improve
effeiciency of the jobs", and for cost "per harness, and into our own AST for analytics".

On 2026-11-09 an assistant did this analysis by hand: scripts over 228 transcripts in
`~/.claude/projects` and over the journals in the state folder. It found the tasks CUE-22
to CUE-27. Examples of what only the transcripts show:

- 232 calls to tools that the run does not have, and 189 guard denials of one command
  form.
- The same seven first calls in nearly every run.
- 7.1 million startup tokens, and the cost of subagents against the main thread.
- A build run of kind "build" costs ten times a run of kind "fix".

cue has the data: each run's journal, the session ID, `run_usage`, and the guard
decisions. It shows cost per job and day, and no more.

Add `cue stats` (and a view in the TUI) for a job or a lifecycle over a time range:

- Runs, cost, turns, tool calls, and wall time: median and p90, per job and per item kind.
- The top tool errors and guard denials by shape, with the count and the number of runs.
- The files and commands that most runs of a job use.
- Startup tokens and the share of subagents.
- The outcome mix: done, needs input, failed, and the rounds per item.

The harness adapter reads the transcript into records that do not depend on Claude Code,
so another harness can give the same numbers.

## Open questions

- Does the daemon keep these records in the store when a run ends, or does `cue stats`
  read the journals and transcripts when asked? Transcripts are large (315 MB for 213
  runs).
- A transcript holds file contents and can hold secrets. What is kept, and for how long?
- Can a job read the stats of the lifecycle and propose changes to the skills (a job that
  improves the jobs)?

## Source

The user's sessions, and the analysis of 2026-11-09.
