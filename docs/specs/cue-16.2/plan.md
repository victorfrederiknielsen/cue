---
size: simple
stages: []
---

# Plan for CUE-16.2: Show a lifecycle in cue jobs and cue show

## Why this size
A slice of CUE-16, whose design is approved in `docs/specs/cue-16/` and `docs/specs/cue-16.md`. It needs no council.

## spec
Slice 2 of CUE-16. It builds on slice 1: the loader gives each job its `Lifecycle`, its
stage number, and its `Origin` map.

Scope:

- `cue jobs`: one table for each lifecycle, with the heading line, the stage number in the
  JOB cell, and the `NEXT` column. The jobs outside any lifecycle print as a second table.
  With no lifecycle file, the output is the same bytes as today. `--wide` keeps
  `DESCRIPTION` last. `--json` adds `lifecycle` and `stage` to each job, and a job outside
  a lifecycle has neither. (UX document: "`cue jobs`", Journey 2 and 5, open question 5.)
- `cue show job:<name>`: the lifecycle line, and each shared or overridden `vars`,
  `secrets`, and `cwd` value with its source. An override says what it hides. Secrets show
  names only. (UX document: "`cue show`", Journey 4.)
- `cue show lifecycle:<name>`: the stages, the handovers, and the shared values.
- The `JobView` fields and a `GET /lifecycles` endpoint that carry the data
  (`internal/daemon/api.go:60`, `:300`). A lifecycle with a handover failure prints
  `▲ lifecycle` with the reason and no `NEXT`.
- Golden tests for `cue jobs`, `--wide`, and `--json` with and without a lifecycle file.
