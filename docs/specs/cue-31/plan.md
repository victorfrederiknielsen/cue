---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-31: Share policy, triggers, and skill text across the jobs of a lifecycle

## Why this size
One reason applies: **reach**. A lifecycle default for commands and read and write paths can give a job a permission that its author did not write. That changes what a run can do. The other reasons do not apply: the task adds no platform, no stored state, and no new user journey. The product goal is clear: less repetition. Merged job files stay valid when a job states its own policy in full.

## engineering
- Personas: security, go-engineer, maintainer, operator
- Focus:
  - Merge rule: may a lifecycle default only narrow a job's policy, or may it also add? What does a job write to opt out?
  - Reuse: does this task reuse the sources and lifecycle level that CUE-20.2 added for settings, or does it need a second model?
  - Display: how does `cue show job:x` print the full policy and mark the lines that come from the lifecycle?
  - Skill text: which shared text (guard rules, item input, reporting) moves into the system prompt that cue adds, and how does a job skill still read well alone?
  - TypeScript job sources (CUE-15): is a shared constant enough, or must both formats use one merge path?
- Scores:
  - least-privilege: no job gains a command or path that its author did not write. 10: a lifecycle change can never widen a job unseen.
  - reviewability: a reviewer sees the full effective policy of a job. 10: `cue show` and the PR diff show every line and its source.
  - single-source: a shared rule is edited once. 10: one edit changes all jobs, with no copy left.
  - compatibility: existing job files and lifecycles keep working. 10: no edit is needed at upgrade.
  - one-model: policy, trigger, and limits use the same merge rule as settings. 10: one rule to learn.

## spec
The spec covers the merge rule, the schema change in the lifecycle file, the `cue show` output with line sources, and the move of shared skill text to the system prompt. Split the work into slices: (1) lifecycle defaults for the trigger and limits, (2) policy defaults with the merge rule and `cue show` marks, (3) shared skill text moved to the system prompt, with the skill edits in `contrib/dev-cue`.
