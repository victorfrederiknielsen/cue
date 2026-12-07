---
id: CUE-34
title: 'A one-screen card for each job'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

A person cannot answer "what does this job do, and when does an item pass?" from one
place. For the `build` job the answer is in 8 files, about 3,700 lines: `build.yaml`
(102), `build.gate.ts` (741), the part of `lib.ts` that it reaches (about 2,000),
`skills/build/SKILL.md` (148), `REVISION.md`, `SUMMARY.md`, the lifecycle file, and the
README (561). The pass rule is spread over three of them: the run reports done, the ended
hook must not refuse, and a person merges.

On 2026-11-05 the user needed four requests to understand one job: "show me the job spec
in code", "and what is the gate?", "show me the gate file itself, and explain how it
works", "explain it to me". CUE-2 gave jobs a description, which is one line.

The best summary today is a comment of 48 lines at the top of `build.gate.ts`. Nothing
checks it against the code.

Let cue make the card from the job and its gate (`cue show job:x`, `cue job render`, and
the TUI Jobs tab):

- **Items.** The kinds of item, and what starts each one (for build: build, fix, revise,
  merge).
- **The run.** The skill, the model, the limits, and the policy in short: what it may
  read, write, and call.
- **Pass.** What the ended hook refuses, and who or what approves the result.
- **Limits.** Parallel runs, rounds, cost.
- **Hand-over.** Which job takes the result next (from the lifecycle).

The gate declares the parts that cue cannot read from the job file (item kinds, the
refusals) as data in the kit, so the card cannot drift from the code.

## Open questions

- Which parts come from the job file, which from typed declarations in the gate, and which
  from the author's text?
- Is the card one screen (24 lines) for every job, with detail behind a key?

## Source

Audit of `contrib/dev-cue` and the user's sessions, 2026-11-09.
