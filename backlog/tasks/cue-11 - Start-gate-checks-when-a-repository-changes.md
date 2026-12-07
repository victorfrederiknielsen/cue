---
id: CUE-11
title: 'Start gate checks when a repository changes'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

The dev-cue jobs poll. Each job runs its gate's `check` on a fixed `every`: 2 minutes for
triage and spec-draft, and 5 minutes for the councils and build. On 2026-11-06, about 90%
of all checks in 24 hours found nothing to do (`result = quiet` in `gate_checks`).

The quiet checks cost no model tokens, but the polling has two costs:

- **A slow start.** A merge on `main` starts the next stage only at that job's next
  check, up to 2 or 5 minutes later.
- **Repeated work.** Each of the six jobs fetches the same repository on its own, and the
  build gate also lists the open PRs and their CI on every check.

Start a job's check when the repository that it reads changes, and keep a slow `every` as
a backstop:

- One cheap watch per repository, shared by every job that reads it. For example,
  `git ls-remote` for the head of a branch, and GitHub API calls with an ETag, so that an
  unchanged answer is a free `304`.
- When the watch sees a change, cue makes the checks of the jobs that depend on it due at
  once. The gate gets a trigger kind that says what changed.
- Each job keeps `every` as a sweep for missed changes, such as every 30 minutes.

The goal is that a merge starts the next stage in about 20 seconds, with one cheap call
per watch interval in place of six fetches.

This is a new trigger. It is related to, but not the same as, the version 2 idea
`trigger.watch` in `docs/design.md`, which watches local file paths.

## Open questions

- **What a job declares.** A repository and a branch, or a list of things to watch
  (branch head, open PRs, check runs, reviews). Where the watch's token comes from, and
  whether it is a new secret or the job's own.
- **What the gate gets.** A new trigger kind, such as `watch`, with what changed, or the
  same `interval` trigger made due early.
- **GitHub webhooks.** cue's webhook listener already checks GitHub signatures. With a
  tunnel (such as `gh webhook forward`) and an App webhook, a change could start a check
  in under a second. Decide whether this task also covers that, or leaves it for later.
  A laptop that sleeps misses deliveries, so the sweep stays in both cases.
- **Measurement.** `gate_checks` stores no duration and no trigger kind, and nothing
  records the time from a change to the start of a run. Add enough to compare polling
  with the watch.
- **Limits.** The GitHub rate limit for the watch, and the check rate when many changes
  arrive close together.
