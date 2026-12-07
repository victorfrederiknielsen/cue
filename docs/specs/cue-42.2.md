# CUE-42.2: CUE-42: cue clean

## Decision page

`cue clean` lists the state folders that cue would delete, with their sizes, and deletes
them after a confirm. It covers three kinds: run folders past `keep_runs` (or past
`--older-than`), item folders that no generation keeps, and run folders with no store row
(orphans). It goes through the control API, and it never touches a remote branch.

Decisions (merging the PR accepts the suggestions):

1. **`POST /clean` already exists.** `cue item clean item:<id>` uses it with the body
   `{"Ref": ...}` (`internal/daemon/api.go:677`). Suggestion: keep the path. A body with
   `entries` runs the new delete. A body with `Ref` keeps today's behavior. A body with both
   returns 400.
2. **An orphan run folder is deletable after the confirm.** Slice 1 keeps it, so a person
   decides. Suggestion: list it, and delete it only when the person confirms.
3. **A pending ended hook blocks the delete.** The entry carries the hint "run cue item clean
   item:<id>" and the daemon skips it. Suggestion: as the task says.
4. **`--json` lists and deletes nothing, unless `--yes` is also set.** Suggestion: this order
   keeps a script from deleting by accident.
5. **No terminal and no `--yes` is an error,** as in `cue remove` (`internal/cli/cli.go:1567`).
   Suggestion: copy that rule.
6. **`sweepItemFolders` gains a log line for each folder that it removes.** Today it removes
   silently. Suggestion: add the line, so the daemon log shows every delete, as slice 1 did for runs.

Not in scope:

- Remote branches (slice 3), and a retention time for item folders.
- A schema change, a `config.yaml` key, or a TUI screen.
- A way to delete a running run's folder, or an item folder with a pending hook.

What the guard still refuses: no change. A run cannot reach `cue clean`: `cue` is refused
(`internal/job/policy.go:91`), and slice 1's `TestCleanupAttacks` already holds
`cue clean --yes`. The endpoint's own attack inputs are daemon tests (see Security).

## Build appendix

### Problem

Slice 1 makes the run prune safe, but a person cannot see what is on disk or free it sooner.
Three things stay with no tool:

- A run folder younger than `keep_runs` that a person wants gone now.
- An orphan run folder. Slice 1 keeps it and logs it once for each process start.
- An item folder that no generation keeps. The first spike found about 16 MB in `items`.
  `sweepItemFolders` (`internal/daemon/hooks.go:287`) removes these folders at start and at
  each housekeeping pass, but a person cannot list them first.

The control API owns the run status, and a run cannot reach the state folder, so the command
cannot delete by itself.

### Goal

- `cue clean` prints each entry (kind, ID, reason, size) and a total, then asks
  `Delete <n> folders (<size>)? [y/N]`. Any answer but `y` deletes nothing.
- `--yes` skips the question. `--json` prints the list. `--older-than <dur>` sets the age.
- The daemon deletes only what it lists again at delete time. A run that started since the
  list, or an item that took its folder back, is skipped and reported.
- A body with `../`, an absolute path, or a bad ID deletes nothing and returns 400.
- An item with a pending ended hook is listed with "run cue item clean item:<id>" and stays.
- No flag deletes a running run.

### Design

**Names.** Slice 1 landed `runDirsToPrune(now, keep) []prunable` (`internal/daemon/daemon.go:691`).
Its entry type `prunable` has `ID`, `Dir`, `Size`, `Reason` (`daemon.go:681`). `dirSize`
(`daemon.go:718`) measures a folder and does not follow links. Reuse all three.

**`internal/daemon/clean.go` (new).**

```go
// CleanEntry is one folder that cue clean lists or deletes.
type CleanEntry struct {
    Kind   string `json:"kind"`             // "run", "item", or "orphan"
    ID     string `json:"id"`               // run ID, orphan run ID, or "<job>/<uid>-<gen>"
    Reason string `json:"reason"`
    Size   int64  `json:"size"`
    Hint   string `json:"hint,omitempty"`   // set when the daemon will not delete the entry
}
```

- `func (d *Daemon) CleanList(older time.Duration) []CleanEntry` builds the list:
  1. **Runs.** Call `runDirsToPrune(time.Now(), older)`. Kind `run`. The call keeps a running
     run and a run with `Ended == 0`.
  2. **Orphans.** A new helper `runOrphans()` walks `paths.RunsDir()` with the same checks as
     `runDirsToPrune` (a real folder, `paths.IsRunID`, no link) and returns each folder with no
     store row. Kind `orphan`, reason "no run row". Do not log from the helper. Factor the walk
     out of `runDirsToPrune` so both share it, and keep the slice 1 log line where it is.
  3. **Items.** A new `itemFoldersToSweep()` returns the folders under `paths.ItemsDir()` that
     no item generation keeps. It uses the loop at `hooks.go:317-337` and `Store.ItemFolders()`
     (`internal/store/hooks.go:202`). Kind `item`, ID `<job>/<uid>-<gen>`, reason "no
     generation keeps it". `sweepItemFolders` calls it, removes each folder, and logs
     `item folder <job>/<name> removed: <reason>`. The give-up part of `sweepItemFolders`
     (`hooks.go:288-316`) stays out of the list.
  4. **Pending hooks.** A folder that `ItemFolders()` keeps is not an item entry. For an item
     with a pending ended hook (`hooks != 0` and `ended_gen < gen`), add an entry with kind
     `item`, a reason "ended hook pending", and `Hint` = `run cue item clean item:<id>`. The CLI
     prints the hint. The daemon never deletes an entry with a `Hint`. The list sorts by kind,
     then ID.
- `func (d *Daemon) CleanDelete(req CleanRequest) (CleanResult, error)`:
  - `CleanRequest` is `{Older string; Entries []struct{Kind, ID string}}`.
  - **Validate first.** Check every entry before the first delete. The kind is `run`, `item`,
    or `orphan`. A run ID and an orphan ID pass `paths.IsRunID`. An item ID is `<job>/<uid>-<gen>`:
    the job matches the job-name rule that `internal/job` uses (look it up there; if it is
    not a function, add `job.ValidName` next to the parser), the uid has no `-` and no `/`, and
    the gen is a non-negative integer. Reject `..`, a `/` or `\` in any part but the one
    separator, an absolute path, and a NUL. One bad entry returns an error and deletes nothing.
    The handler maps the error to 400.
  - **Build the path** with `paths.RunDir(id)` or `paths.ItemDir(job, uid, gen)`. Never join a
    string from the body. Then check that the path is a direct child of `paths.RunsDir()` or
    of `paths.ItemsDir()/<job>`, and that `os.Lstat` shows a real folder and not a link.
  - **Recheck at delete time,** one entry at a time, and skip with a reason when it fails:
    - `run`: the run row exists, its status is not `running`, `Ended != 0`, and it is still
      past `older` (parse `Older` with the `keep_runs` parser; default `keep_runs`; reject a
      value that is not positive).
    - `orphan`: the run row still does not exist. A run that inserted its row since the list
      has one now, and stays.
    - `item`: `Store.ItemFolders()` does not keep that job, ID, and gen.
  - **Delete** with `os.RemoveAll`, then log `clean: <kind> <id> removed (<size>)`. A failed
    delete goes to the skipped list with its error.
  - `CleanResult` is `{Deleted []CleanEntry; Skipped []CleanSkip; Freed int64}`, where
    `CleanSkip` is `{Kind, ID, Reason string}`.

**`internal/daemon/api.go`.** Add `GET /clean` before the existing `POST /clean`
(`api.go:677`). `GET /clean?older=<dur>` parses `older` (default `keep_runs`, 400 on a bad
value) and returns `{"older": "<dur>", "entries": [...], "total": <bytes>}`. Change `POST /clean`
to decode `{Ref, Older, Entries}` into one struct:

- `Entries` set and `Ref` empty: call `CleanDelete`.
- `Ref` set and `Entries` empty: call `CleanItem`, as today.
- Both, or neither: 400.

`cue item clean` sends `{"Ref": ...}` (`cli.go:1007`) and does not change. After a delete,
call `d.events.publish("items", "")` so the TUI refreshes.

**`internal/cli/cli.go`.** Add the case `"clean"` next to `"item"` (`cli.go:205`) and a
`cmdClean(c, o, args)`:

1. Parse `--yes` (and `-y`), and `--older-than <dur>`. Reject an unknown flag. `--json` is
   already stripped into `o` (`cli.go:117`).
2. `GET /clean`, with `older` set when `--older-than` is given.
3. With `--json` and no `--yes`: print the response and return. Delete nothing.
4. Print one line per entry: `<kind>  <id>  <size>  <reason>`, then the hint on the next line
   when there is one, then `<n> folders, <size>`. Count only entries without a hint.
5. With nothing to delete, print "Nothing to clean." and return.
6. Unless `--yes`: if stdin is not a terminal, return the error "not deleted: run it in a
   terminal to confirm, or pass --yes" (the check at `cli.go:1567`). Else print `Delete <n>
   folders (<size>)? [y/N] `, read one line, and delete only on `y` or `yes`.
7. `POST /clean` with the `older` value and the entries without a hint, as kinds and IDs.
8. Print `Deleted <n> folders (<size>).` and each skipped entry with its reason. With
   `--json`, print the `CleanResult`. Exit 0 when something was skipped.

A human size uses the formatter that the CLI already has for bytes. If none exists, add one
function in `internal/cli`, and use it in the list and the prompt.

**Docs.** Add `cue clean [--older-than <dur>] [--yes]` to the usage text (`cli.go:77`, after
`cue item clean`), to `README.md` (the CLI section with `cue item clean`), and to
`contrib/dev-cue/README.md` only where it names the command. In `docs/design.md`, add to the
housekeeping text that slice 1 wrote (about line 168-180): `cue clean` lists and deletes
run, item, and orphan folders through the control API, and it does not touch remote branches.

### Security

The endpoint deletes folders, so a hostile or buggy request is the risk.

- **Who can call it.** Only a holder of the client token on the control socket. A run cannot
  call it: `cue` is refused by the guard (`internal/job/policy.go:91`), and a run has no
  control socket.
- **Paths.** The body holds kinds and IDs. The daemon builds each path from `paths.RunDir` or
  `paths.ItemDir` after it checks the ID. It never joins a string from the body.
- **Races.** The recheck at delete time protects a run that started, a row that appeared, and
  an item that took its folder back.
- **Guard and policy.** No change. No secret changes.

Attack inputs for the endpoint (daemon tests, `TestCleanRefusesPaths`): `{"kind":"run","id":"../../x"}`,
`{"kind":"run","id":"/etc"}`, `{"kind":"run","id":"r7f3a/../.."}`, `{"kind":"item","id":"../x/y-1"}`,
`{"kind":"item","id":"j/../../x-1"}`, `{"kind":"item","id":"j/u-1/extra"}`,
`{"kind":"item","id":"j/u-abc"}`, `{"kind":"other","id":"r7f3a"}`, an ID with a NUL byte, a
symlink named like a run ID, and the ID of a running run.

For `internal/guard/attacks_test.go`: slice 1's `TestCleanupAttacks` already refuses
`cue clean --yes` under each real dev-cue policy. The build adds `cue clean --older-than 0s --yes`
and `cue clean --json` to that list. Each must stay refused.

### Tests

**`internal/daemon/clean_test.go`** (reuse `pruneFixture`, `addRun`, and `addDir` in
`prune_test.go`):

- `TestCleanList`: an old ended run, a recent ended run, a running run, an orphan, an item
  folder that no generation keeps, and an item with a pending ended hook. The list has each
  kind with its size. The recent run, the running run, and the kept item folder are absent
  except the pending-hook entry, which has its `Hint`. `older` of one day adds the recent run.
- `TestCleanDelete`: the deleted entries go, the log has one line for each, and `Freed` is the
  sum. A run that started after the list is skipped with a reason. An orphan that got a row
  after the list is skipped. An item that took its folder back is skipped. An entry with a
  `Hint` is skipped.
- `TestCleanRefusesPaths`: each attack input above returns an error, and every folder is still
  there. A request with one bad entry among good ones deletes none. A running run's ID deletes
  nothing.
- `TestCleanListChangesNothing`: `CleanList` leaves every folder in place.
- `TestSweepItemFoldersLogs`: `sweepItemFolders` still removes the same folders and now logs
  each one. Check `hooks_test.go:263` and `:277`, which already cover the removal.
- `TestPostCleanDispatch` (in the API test file): `{"Ref": ...}` still cleans an item, `Entries`
  deletes, and both fields return 400.

**`internal/cli/clean_test.go`**, with a fake daemon as in `lifecycle_remove_test.go:57`:

- Answer "n": the fake receives no `POST /clean`.
- `--yes`: the fake receives the entries without a hint, and the output has the total.
- `--json`: the output is the list, and no `POST` happens. `--json --yes` posts and prints the result.
- No terminal and no `--yes`: the error text, and no `POST`.
- An entry with a hint is printed with "run cue item clean item:<id>" and is not posted.
- `--older-than` reaches the fake as `older`.

**`internal/guard/attacks_test.go`:** the two added `cue clean` inputs, as in Security.

**`test/e2e.sh`:** make a run folder that is older than the age and has an ended run row
(use `--older-than 0s` or a short age, so the case needs no 30-day wait). `cue clean --json`
lists it. `cue clean --yes` removes it, and `cue show run:<id>` still works after.

## Open questions

1. **Delete an orphan after one confirm?** An orphan may hold the only copy of a run's
   `events.jsonl` after a lost store. Suggestion: yes, after the confirm, with the reason "no
   run row" in the list.
2. **A short `--older-than` and the run's `cue logs`.** `cue clean --older-than 1d` removes
   `events.jsonl` for runs that a person may still want to read. Suggestion: allow it. The
   list shows the effect before the confirm.
