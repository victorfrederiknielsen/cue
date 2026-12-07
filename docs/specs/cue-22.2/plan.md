---
size: simple
stages: []
---

# Plan for CUE-22.2: Skill text: stop naming Grep and Glob, and point to the system prompt

## Why this size
A slice of CUE-22, whose design is approved in `docs/specs/cue-22/` and `docs/specs/cue-22.md`. It needs no council.

## spec
Slice 2 of CUE-22. It depends on slice 1, because the new sentence points to the Bash rules
that slice 1 puts into the system prompt of every run. Ship the binary of slice 1 first,
then these skills. Design: `docs/specs/cue-22/engineering.md`, sections "Skill text" and "The
`ls out/council` poll".

## Scope

Six skills name the Grep and Glob tools. The Claude Code build that the runs use ships
neither, so every call fails. Change each skill:

| Skill | Line | Change |
|---|---|---|
| `contrib/dev-cue/skills/triage/SKILL.md` | 21-22 | Replace the guard sentence with the pointer sentence. |
| `contrib/dev-cue/skills/spec-draft/SKILL.md` | 22-23 | Same. |
| `contrib/dev-cue/skills/dev-council/SKILL.md` | 26 | Same. |
| `contrib/dev-cue/skills/review/SKILL.md` | 24 | Same. Keep the `cd <dir>/out/base &&` sentence. |
| `contrib/dev-cue/skills/build/SKILL.md` | 42, 155 | Same at `:42`; keep the `cd <worktree> &&` sentence. At `:155`, "Find its path with Glob" becomes "Find its path with `ls` or `grep -rln`". Add: "CI vets both platforms. Do not set `GOOS`." |
| `contrib/dev-listen/skills/listen-review/SKILL.md` | 23, 49 | Same at both lines. |

The pointer sentence is the same in every skill: "The guard rules for Bash are in your
system prompt. Follow them, and pass them on to every subagent that you start." Keep each
sentence that already tells the run to pass rules to subagents.

Also change `contrib/dev-cue/skills/dev-council/SKILL.md:62`. "After each persona's file
exists, run …" invites a poll for `out/council`. It becomes "When a subagent reports that it
is done, run …". `council.gate.ts` does not change.

## Test

Add a test to `contrib/dev-cue/skills.test.ts`. It fails when a `SKILL.md` under
`contrib/*/skills/` names the Glob or Grep tool: the words "Glob tool", "Grep tool", "Glob
and Grep", and "with Glob". It does not match `grep -rn`. It also checks that each skill that
had a guard sentence now holds the pointer sentence.

## Not in scope

The guard, the harness, and CI. They are slice 1. No skill gains a `sed` or `GOOS` form.
