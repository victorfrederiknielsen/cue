---
id: CUE-16.3
title: 'Pause, resume, install, and remove a whole lifecycle'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: [CUE-16.2]
---

## Description

Slice 3 of CUE-16: Group jobs into a lifecycle. The approved documents are `docs/specs/cue-16/` and `docs/specs/cue-16.md`. Build on the code of the slices before this one, as it landed on main.

Slice 3 of CUE-16. It builds on slices 1 and 2.

Scope:

- `cue pause lifecycle:<name>` and `cue resume lifecycle:<name>`: one line for each job,
  then totals and the undo command. A new daemon endpoint returns one result for each job.
  It is not all or nothing, because the store pauses job by job
  (`internal/daemon/api.go:335-351`). The CLI `ref` function learns the kind `lifecycle`.
  (UX document: "`cue pause` and `cue resume`", Journey 3.)
- The pause marker: the store keeps the reason `lifecycle:<name>` with each job that the
  command pauses (a new column on the `jobs` table, `internal/store/store.go:24`). `resume
  lifecycle:` resumes only those jobs. A job paused by hand stays paused, and its line says
  how to resume it. The lifecycle resume also resets the next check time, as the
  single-job resume does (`internal/daemon/api.go:328`). Budget and failure holds stay,
  and the line gives the command that clears them. A run in progress keeps going.
  `--over-budget` works as for one job.
- `cue install lifecycle:<name>` and `cue remove lifecycle:<name>`. `install` writes the
  lifecycle file, its jobs, and their skills, all or none, and an upgrade is the same
  command. The spec of this slice settles how `install` relates to
  `contrib/dev-cue/install.sh`, which copies files with `cp` today. `remove` deletes the
  lifecycle file only, and prints the shared values that each job then loses.
  (UX document: "`cue install` and `cue remove`", open question 6.)
- Errors: `cue: no lifecycle "dev". Known: dev-cue`, and a per-job failure that prints on
  its own line while the other jobs keep their result.
- The daemon-down case prints today's error and changes nothing.
- Open decisions from the UX document that this slice settles with its own spec: whether
  `resume lifecycle:` offers a flag for jobs paused by hand (suggest no), and that a
  lifecycle pause stops cue jobs only and not a merge on GitHub.
