---
id: CUE-23
title: "Start a run without the user's skills and agents in its context"
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

Claude Code attaches about 65,000 characters to a run before its first turn. In the one
transcript that was itemised, 35,000 characters are the listing of the user's personal
skills and 7,500 are the listing of the user's agents. Neither relates to the job. The
job's own prompt is 4,800 to 9,200 characters, so the unrelated context is several times
the size of the job.

The database (`run_usage`) records 7.1 million startup tokens and $31.60 of startup cost
across 327 runs, about 9% of the total cost of $345.

A run should get only what its job names: the job's skill, the agents in `policy.agents`,
and the MCP servers in the job. The harness already passes `--setting-sources ""` and
`--strict-mcp-config` for some calls (`internal/harness/claude.go`).

- Find which Claude Code options or folders give a run the user's skills and agents
  (user plugins, `~/.claude/skills`, `~/.claude/agents`).
- Start the run without them, and keep the skills and agents that the job's policy
  allows.
- Show the startup tokens of a job in `cue show`, so a regression is visible.

## Open questions

- Does a job that needs one of the user's skills name it in `policy.skills`, and does
  that still work after this change?
- Does the same apply on Linux?

## Source

Analysis of 228 run transcripts and the `run_usage` table, 2026-11-04 to 2026-11-09. The
itemised sizes come from one transcript; the startup cost is from all runs.
