---
id: CUE-14
title: 'Merge PRs while you are away'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: []
---

## Description

Every stage of the dev-cue pipeline ends in a PR that a person merges: the plan, the
council documents, the spec, and the build. When the person is away, the pipeline stops at
the first PR. On 2026-11-08 the maintainer asked an agent to merge for them while they were
away, and the backlog moved through many PRs in one day.

Add an `auto-merge` job that does this. It is paused by default. The person resumes it when
they want things to move while they are away, and pauses it when they are back.

- When a PR opens or changes, the job's gate asks Jev (the TypeSafe API, as in CUE-12) a
  typed question about the PR: is it safe to merge? The answer is a score.
- The threshold is very low: the job merges every PR that is not clearly broken or
  dangerous. Jev is the only gate; there is no model run for a PR that passes.
- The job comments on the PR with the Jev result: the question, the score, the threshold,
  and the decision. It merges when the score passes, and leaves the PR open with the
  comment when it does not.
- It merges only PRs of the dev-cue jobs (`cue/` branches) and of the repository's writers,
  never a PR from a fork.

## Open questions

- **What Jev sees.** The PR title, body, diff stat, and the changed paths, or also the diff.
  The diff may be large, and its text comes from a model.
- **CI.** Whether the job waits for green CI when CI runs, and what it does while GitHub
  Actions cannot run.
- **Paths that need a person.** Whether a PR that changes `.github/`, the guard, or the
  sandbox settings always waits, whatever the score.
- **Merge method.** A merge commit, as the person merges today.
- **Turning it on and off.** `cue resume job:auto-merge` and `cue pause job:auto-merge`, or
  a time limit after which the job pauses itself.
