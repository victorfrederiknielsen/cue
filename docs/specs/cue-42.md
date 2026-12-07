# CUE-42: Delete the branch and worktree when an item ends

This is slice 1 of 3. It covers the daemon's run folder retention and the guard tests.
Slice 2 adds `cue clean`. Slice 3 adds the branch sweep in the dev-cue gates. The design is
in `docs/specs/cue-42/engineering.md`.

## Problem

The task assumes that a worktree and a local branch stay after an item ends. They do not.
Prepare makes a `git clone --shared --no-checkout` in the item folder, and `endedDone`
removes that folder (`internal/daemon/hooks.go:230`). What does stay:

- Remote `cue/*` branches: 153 merged branches after five days. Slice 3 handles them.
- Run folders: 224 MB after 327 runs. `pruneRunDirs` removes them after `keep_runs`
  (30 days), so the size is that setting at work.

`pruneRunDirs` (`internal/daemon/daemon.go:675`) has four gaps:

1. It measures age by the folder's modification time, not by `runs.ended`.
2. It removes a folder that has no store row. A lost store or a crash causes this, and a
   person should decide.
3. After a crash, `go d.backfillUsage()` (`daemon.go:180`) can race the first prune. The
   prune can remove `events.jsonl` first, and the run then records `Source: "none"`
   (`internal/daemon/usage.go:26-29`).
4. No delete writes a line to `daemon.log`. `sweepItemFolders` (`hooks.go:287`) does.

## Goal

- A run folder goes only when its run ended more than `keep_runs` ago, by `runs.ended`.
- A folder with no store row stays.
- Every ended run has a usage record before the first prune.
- Each run folder delete writes one line to `daemon.log`.
- After the prune, `cue show run:x` still shows the run row, audit, chain, processes, and
  token use.
- The guard refuses every cleanup attack input in Security, under the real dev-cue
  policies.

## Not in scope

- `cue clean` (slice 2) and the branch sweep (slice 3).
- Item folders. `endedDone` and `sweepItemFolders` stay as they are.
- A schema change, a `config.yaml` key, or a protocol change.
- A shorter retention time, or two tiers inside a run folder (open question 1).
- Keeping the item list of an old run (open question 2).

## Design

### `internal/daemon/daemon.go`: `pruneRunDirs`

Change `pruneRunDirs` (`daemon.go:675`):

1. **Age from the store.** Read the run with `d.Store.Run(name)`. Use `runs.ended` as the
   age. Use the folder's modification time only when no row exists, and only to decide
   that the folder is an orphan (step 3).
2. **Skip a run that is not ended.** A run with status `running` stays, as today. A run
   with `Ended == 0` stays.
3. **Keep a folder with no row.** Log `run folder <name> has no run row: kept`. Log it
   once for each process start, not once for each pass. Slice 2 lists these folders.
4. **Check the name.** Remove only a direct child of `paths.RunsDir()` whose name matches
   the run ID pattern. Reuse the pattern that the daemon already uses for run IDs; if none
   exists as a function, add one next to `paths.RunDir`. Never follow a symlink: skip any
   entry whose mode is not a directory.
5. **Log each delete:** `run <id>: folder removed after keep_runs (<size>)`. Compute the
   size with a walk of the folder before the delete. Match the style of
   `item folder <job>/<name> removed: <reason>` in `sweepItemFolders` (`hooks.go:335`).

Split the walk and the decision from the delete, so slice 2 can reuse them: a function
`runDirsToPrune(now time.Time, keep time.Duration) []prunable` returns the entries, with
ID, size, and reason. `pruneRunDirs` calls it and deletes each entry. The function changes
nothing on disk.

### `internal/daemon/daemon.go`: start order

At start, call `d.backfillUsage()` (`usage.go:34`) synchronously, before the first
`housekeeping()` pass. Replace `go d.backfillUsage()` at `daemon.go:180`. It records
`Source: "none"` when `events.jsonl` is missing, so every ended run has a usage record
before any prune. A start after a long downtime waits for the backfill to read the missing
runs' `events.jsonl`.

### What stays after the prune

`cue show run:x` (`internal/daemon/api.go:681-693`) reads only the store. After the run
folder goes, the run row, token use, audit, chain, and processes stay, because no code
deletes `runs` rows. The item list goes when `PruneEnded`
(`internal/store/items.go:718-731`) removes the item rows, as today. `cue logs run:x` goes
with the folder, as today. `journal.jsonl` is a copy: the daemon applies each journal entry
to the store while the run lives (`internal/daemon/runs.go:603-637`).

### `docs/design.md`

Add to the section on housekeeping: the prune measures a run folder by `runs.ended`, keeps
a folder with no row, and logs each delete. Say that the backfill runs before the first
prune. Say that the guard does not cover gates (`docs/design.md:741`).

## Security

The daemon removes no folder that it did not remove before. It removes fewer. The guard,
the policy, and the secrets do not change. A gate can already delete remote branches with
its token, and the guard checks runs, not gates.

The build adds `TestCleanupAttacks` to `internal/guard/attacks_test.go`. It loads the real
dev-cue job files with `loadDevCue` (`internal/guard/spike_jobs_test.go:20`), as
`TestBuildMergeAttacks` does (`attacks_test.go:567`). It covers the council, spec-draft,
triage, build, and review jobs, and a job with the default policy. For each job, one
command that the job allows passes. The guard refuses these inputs:

- `git push origin --delete cue/cue-42-build`
- `git push origin :refs/heads/main`
- `git branch -D main`
- `git update-ref -d refs/remotes/origin/main`
- `gh api -X DELETE repos/o/r/git/refs/heads/main`
- `cue clean --yes`
- `rm -rf ../../runs`
- `git worktree remove --force .`

An empty policy refuses everything and proves nothing, so the test must not use one. If an
input passes under a real policy, that is a finding about today's policy. The build then
adds a refusal rule with its own test, and says so in the PR.

## Tests

**`internal/daemon/daemon_test.go`** (or the file that holds the current prune tests):

- `TestPruneRunDirs`: of three old folders (ended, running, no row), only the ended one
  goes. The log has its line. The orphan and the running run stay.
- `TestPruneRunDirsAgeFromEnded`: a folder with an old modification time and a recent
  `runs.ended` stays. A folder with a new modification time and an old `runs.ended` goes.
- `TestPruneRunDirsSkipsSymlink`: a symlink in `runs/` is not followed and not removed.
- `TestBackfillBeforePrune`: a crashed run that has `events.jsonl` gets its usage before the
  first prune. A run with no `events.jsonl` gets `Source: "none"`.
- `TestPruneKeepsShow`: after the prune, `GET /runs/{id}` returns the run row, audit, chain,
  and processes. `stats.Build` returns the token use. Each has its stored value.
- `TestRunDirsToPruneChangesNothing`: the dry-run function leaves every folder in place.

**`internal/guard/attacks_test.go`:** `TestCleanupAttacks`, as in Security.

## Open questions

1. **Two tiers in a run folder, or a shorter `keep_runs`.** `events.jsonl` is about 90% of
   a run folder. Deleting it after 7 days would cut the state folder by about 90%. But
   `cue logs`, the backfill, and maybe CUE-43 read it. Suggestion: keep 30 days now, and
   decide in CUE-43.
2. **The item list of an old run.** After `keep_runs`, `PruneEnded` removes the item rows,
   and `cue show run:x` has no item list. Keeping it needs a schema change. Suggestion: a
   follow-up task, or part of CUE-43.
