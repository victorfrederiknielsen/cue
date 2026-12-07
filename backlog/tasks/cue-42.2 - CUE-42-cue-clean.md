---
id: CUE-42.2
title: 'CUE-42: cue clean'
status: Done
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-42]
---

## Description

Slice 2 of CUE-42: Delete the branch and worktree when an item ends. The approved documents are `docs/specs/cue-42/` and `docs/specs/cue-42.md`. Build on the code of the slices before this one, as it landed on main.

Add the command `cue clean`. It lists the folders that cue would delete, with sizes, and
deletes them after a confirm. It follows slice 1 and reuses its `runDirsToPrune` function.
The design is in `docs/specs/cue-42/engineering.md`, section "`internal/daemon` and
`internal/cli`: `cue clean`".

The command goes through the control API, because the daemon owns the run status and a run
cannot reach the state folder:

- `GET /clean?older=<dur>` returns entries with a kind (`run`, `item`, `orphan`), an ID, a
  reason, and a size. It lists the run folders that the prune would remove at that age
  (default `keep_runs`), the item folders that no generation keeps, and the orphan run
  folders that slice 1 keeps.
- `POST /clean` takes the confirmed entries as kinds and IDs, never paths. An item ID is
  `<job>/<uid>-<gen>`. The daemon checks each ID against its pattern and builds the path
  under `paths.RunsDir()` or `paths.ItemsDir()`. At delete time it checks again: a run that
  started since the list, or an item that took its folder back, is skipped and reported. A
  body with `../`, an absolute path, or a bad ID deletes nothing and returns 400.

The CLI prints the list and the total, then asks "Delete <n> folders (<size>)? [y/N]".
`--yes` skips the question. `--json` prints the list. `--older-than <dur>` sets the age. No
flag deletes a running run. An item with a pending ended hook is listed with "run cue item
clean item:<id>" and is not deleted, because its hook may still push a PR. `cue clean` does
not touch remote branches: core cue has no GitHub token.

The list and the delete reuse `pruneRunDirs` and `sweepItemFolders` with a dry-run return
value. Tests: `TestCleanList`, `TestCleanDelete`, `TestCleanRefusesPaths` in
`internal/daemon`; the "n", `--yes`, and `--json` cases in `internal/cli`; and an end-to-end
case in `test/e2e.sh`. Add `cue clean` to the CLI docs.
