---
id: CUE-37.2
title: 'CUE-37: The cue update command'
status: Done
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-37]
---

## Description

Slice 2 of CUE-37: One command to update the daemon and the jobs. The approved documents are `docs/specs/cue-37/` and `docs/specs/cue-37.md`. Build on the code of the slices before this one, as it landed on main.

This slice adds `cue update`. It follows slice 1 (record the source commit and show drift). The design is in `docs/specs/cue-37/engineering.md`, sections "internal/cli" (`cue update`), "Security", "Tests", and "Rollout". It depends on slice 1 only to write the commit, so it can merge after slice 1.

Scope:

- `cue update [--commit <sha>]` in a new file `internal/cli/update.go`. Steps in order: ask the daemon for `/lifecycles`; find the repository; `git fetch origin main`; pick the commit; add a temporary worktree; build; run `daemon install`; install each lifecycle whose record folder is inside the repository; remove the worktree; print holds. The first failure stops the command and exits 1.
- The refusal rule: without `--commit`, refuse unless `HEAD` equals `origin/main`. With `--commit`, refuse unless the commit is an ancestor of `origin/main`. A failed fetch refuses.
- The hidden `RecordFrom` field on `Dest` and a hidden install flag, so that the record keeps naming the user's checkout.
- The update applies to the next run. It does not wait for runs in flight.
- Tests: a stale checkout is refused, `--commit` rules, a failed fetch, a dirty tree does not reach the build, step order, no job runs the command, the run-state test table, and the e2e step in `test/service-e2e.sh`.
- Security: attack input for `internal/guard/attacks_test.go`: a run calls `cue install lifecycle:x --record-from /tmp/evil`.
- Open questions of the design that this slice settles with the suggestions: hooks of a run in flight use the new gate; a failed fetch refuses, also with `--commit`; the update installs each lifecycle whose record folder is inside the repository.
