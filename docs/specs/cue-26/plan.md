---
size: medium
stages: engineering
rounds: 1
---

# Plan for CUE-26: Give a run its item context in the prompt

## Why this size
One reason applies: **state**. The gate's prepare result gets a new field that marks context files, and the daemon records "started" for the run. Both change a protocol between processes (gate, daemon, run) and what old gates and old job files must still do. No other reason applies. The guard question is part of the engineering design, not a separate reach change: the daemon reads the files, and the run gets no new access. The task answers the product question (fewer turns, same behavior), and no new user journey appears.

## engineering
- Personas: go-engineer, security, maintainer, operator
- Focus:
  - How does a gate mark context files (new `prepared` field or new gate type), and how do protocol 1 and existing protocol 2 gates keep working?
  - What is the size limit per file, and what does the run get for a file over the limit (path and line count)?
  - Which side records "started": how does the daemon do it, and what happens to a run that still calls `cue report started`?
  - Does the guard need a rule, and can a prepared file path lead the daemon outside the item folder or the worktree (symlinks, secrets)?
  - Which probes stay, and how do we measure the token effect on a few runs before the change is general?
- Scores:
  - compatibility: old gates, old skills, and runs in flight keep working. 10: no gate or skill changes on upgrade.
  - containment: the daemon never reads a file that the run may not read. 10: a canary with a symlink or outside path is refused.
  - token-saving: the change cuts the opening turns and does not grow the context. 10: measured fewer tokens on review, fix, and council runs.
  - failure-clarity: a missing, large, or unreadable file gives the run a clear message. 10: the run never starts blind and never fails silently.

## spec
The spec covers the gate field and its schema, the prompt layout, the size limit and the over-limit stub, the daemon-side "started" record and the duplicate report from older skills, the guard rule, and the probe. Split into two slices: (1) context files in the prompt, with a token measurement; (2) daemon-recorded "started" and the probe change, which depend on (1) only for the rollout order.
