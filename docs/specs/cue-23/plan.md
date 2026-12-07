---
size: simple
stages: []
---

# Plan for CUE-23: Start a run without the user's skills and agents in its context

## Why this size
- reach: no. The change removes context from a run. It does not widen the guard, sandbox, secrets, egress, or the files a run may change.
- state: no. The new `cue show` line reads the existing `run_usage` table. It adds no schema, protocol, or job file change.
- platform: no. The change uses Claude Code options that are the same on macOS and Linux.
- journey: no. One `cue show` line is not a journey across screens.
- product: no. The task states who it serves, the scope, and the success measure (fewer startup tokens).

The design is already visible in the code: `internal/harness/claude.go` passes `--setting-sources ""` and `--strict-mcp-config` for some calls. The work extends that to all runs.

## spec
The spec must cover:
- Which Claude Code option or folder loads the user's skills and agents (user plugins, `~/.claude/skills`, `~/.claude/agents`). It must name the option that stops this and show it with a measured startup size.
- How a run keeps the job's skill, the agents in `policy.agents`, and the MCP servers of the job.
- The open question on `policy.skills`: whether a job that names a user skill still gets it. The spec must give a test for it.
- The open question on Linux: whether the same option works there. Verify it, or state that it was not checked.
- A `cue show` line with the startup tokens of a job, and a test for it.

Do not split the work into slices. One slice covers the harness change and the `cue show` line.
