# CUE-37.2: CUE-37: The cue update command

## Decision page

`cue update` replaces the manual steps after a merge to `main`. It fetches `origin`, builds one commit in a temporary worktree, runs `daemon install`, and installs again each lifecycle that this checkout installed before. Today the user runs these steps by hand. A stale checkout caused the incident of 2026-11-08.

The design is approved in `docs/specs/cue-37/engineering.md`. This spec is slice 2 of 2. It follows slice 1 (`docs/specs/cue-37.md`), which records the source commit and shows drift.

Decisions, each with a suggestion. Merging the PR accepts them.

1. **Hooks of a run in flight use the new gate.** An `ended` hook of a run that the old gate started runs the new gate. Suggestion: accept. A gate protocol change is held until the run ends, and `cue update` prints the hold.
2. **A failed fetch refuses, also with `--commit`.** Suggestion: refuse. The other choice is to check `--commit` against the last fetched `origin/main` with a warning.
3. **The update installs each lifecycle whose record folder is inside the repository.** Suggestion: accept. The other choice is a `lifecycle:<name>` argument.
4. **A lifecycle with no record, or with a record folder outside the repository, is skipped with one printed line.** It is not a failure. Suggestion: accept.
5. **The new install runs the installed binary, not the build output.** `daemon install` copies the build to `~/.local/share/cue/bin/cue`. Suggestion: use that copy, so the daemon and the install share one binary.
6. **The hold check reads the `invalid` condition of each job of the installed lifecycles.** Suggestion: accept. The build confirms the field in the job view.

Not in scope:

- A `lifecycle:<name>` argument or a `--dry-run` flag.
- Waiting for runs in flight.
- An update from a release archive. The command refuses outside a checkout.
- The atomic swap of a skill folder (`internal/lifecycleinstall/apply.go:96`, `:126`).
- A macOS CI job. A person runs `cue update` once on a Mac before the tag.

The guard still refuses every `cue` command in a run except `cue report`. The daemon also refuses a caller inside a run (`internal/daemon/api.go:315-336`). The new flag `--record-from` is refused in a run, with `cue install`.

## Build appendix

### Problem

cue develops itself. A merge to `main` often changes the daemon, the kit, or the dev-cue jobs. To update, the user runs `bin/cue daemon install`, then `cue install lifecycle:dev-cue`, in the right order and from a fresh checkout. In five days the user did this about 12 times. On 2026-11-08 an install from a stale checkout put old gates back. Slice 1 shows the drift. It does not fix it.

### Goal

- `cue update` from a checkout at `origin/main` builds that commit, installs the daemon, and installs each lifecycle of this checkout. It exits 0.
- A checkout behind `origin/main` is refused, unless the user gives `--commit <sha>` for a commit on `main`.
- Uncommitted changes in the checkout never reach the build.
- After the update, the install record of each lifecycle still names the user's checkout, and the source file names the commit that was built.
- A run in flight ends normally. Each run state has a defined effect, and a test shows it.
- No job can run `cue update`.

### Design

**Command.** Add `case "update"` to the client switch in `internal/cli/cli.go` (next to `case "install"`, line 225). The call is `cmdUpdate(c, o, rest)` in a new file `internal/cli/update.go`. It does not go before the client is created, as `daemon` does (`cli.go:142`), because step 1 needs the daemon client. Add a line to `usage`.

```
cue update [--commit <sha>]
```

Each step prints one line with its result. The first failure stops the command and exits 1 (`errReported` after printing, as `cmdInstall` does, `install.go:119`).

1. **Daemon.** `c.Get("/lifecycles", &lcs)`, as `cmdInstall` does (`install.go:77`). With the daemon down, or for a caller inside a run, the command stops here.
2. **Repository.** `git rev-parse --show-toplevel` in the current folder. Outside a repository, refuse: "cue update needs a checkout of cue. An archive install updates from a release."
3. **Fetch.** `git fetch origin main`. On failure, refuse and print the reason. Never print "up to date" without a fetch. This applies with `--commit` too.
4. **Pick the commit.**
   - No `--commit`: `HEAD` must equal `origin/main` (`git rev-parse HEAD`, `git rev-parse origin/main`). Otherwise refuse, name both commits, and say "Run git pull, or give --commit <sha>."
   - `--commit <sha>`: resolve it with `git rev-parse --verify <sha>^{commit}`. Then run `git merge-base --is-ancestor <sha> origin/main`. Refuse when it is not an ancestor. An older commit of `main` passes. Pass the full SHA, not the user's text, to later steps. Refuse a value that starts with `-`.
5. **Worktree.** `git worktree add --detach <tmp> <sha>`, with `<tmp>` from `os.MkdirTemp`. A dirty tree is not a refusal. Print a note: "uncommitted changes in your checkout are not installed." Step 9 removes the worktree on every path after this step.
6. **Build.** `go build -o <tmp-bin>/cue ./cmd/cue` in the worktree. `<tmp-bin>` is a second temporary folder, outside the worktree.
7. **Daemon install.** Run `<tmp-bin>/cue daemon install`. It copies, signs, restarts the service, and waits up to 20 s for `/status` (`internal/cli/system.go:74-115`). A non-zero exit stops the command. Exit 1 from a missing linger stops it too, with the output of that command.
8. **Lifecycle install.** Build a new client, because the daemon restarted. For each lifecycle in `lcs`:
   - `lifecycleinstall.ReadRecord(paths.InstallsDir(), name)` gives the record folder. `ErrNoRecord` or `ErrSourceGone`: print "skipped lifecycle:<name>: <reason>" and go on.
   - Compare with the repository top after `filepath.EvalSymlinks` on both. A folder outside the repository: print "skipped lifecycle:<name>: installed from <folder>, outside this checkout" and go on.
   - `rel` is the record folder relative to the top. Run `installedBin() install lifecycle:<name> --from <worktree>/<rel> --record-from <record folder>`. The new binary installs, so the kit is the new kit. The output of the child prints under the step line. A non-zero exit stops the command.
9. **Cleanup.** `git worktree remove --force <tmp>`, then remove `<tmp-bin>`. This runs in a `defer`, after a failure too. A failed cleanup prints a note and does not change the exit code.
10. **Holds.** For each job of each installed lifecycle, read `/jobs/<name>`. Print one line for each job that holds after the reload, such as the gate protocol hold (`internal/daemon/daemon.go:309-312`). A hold exits 1, as a load problem does for `cue install` (`install.go:116`). The text names the run that blocks the change.

A second run after a failure finishes the work. `Apply` leaves an entry that is the same alone (`internal/lifecycleinstall/apply.go:30-41`).

The git calls go through one small function, so that the tests use a fake for the build and the daemon install. Follow the pattern of the replaceable variables in `internal/cli/exectest.go:19-23`.

**`RecordFrom`.** Add to `Dest` in `internal/lifecycleinstall/plan.go:41` a field `RecordFrom string`. When it is set, `PlanFor` writes the record with `recordBytes(dest.RecordFrom)` and not `recordBytes(src)` (`plan.go:229`). `PlanFor` refuses a value that is not an absolute, clean path, that holds `..`, or that is not an existing folder. These are the rules of `ReadRecord` (`record.go:63-77`). The source file still names `Dest.Commit` of the build, and its hashes come from the installed files.

**Hidden flag.** `cmdInstall` (`install.go:45`) accepts `--record-from <dir>` and `--record-from=<dir>`, and passes it as `Dest.RecordFrom`. It is hidden: not in `usage`, and the help of `cue install` does not name it. Only `cue update` uses it. The record keeps naming the user's checkout, so the settings screen still writes there (`internal/settings/target.go:112`), and slice 1's `Drift` compares the install with the checkout and not with a deleted temporary folder.

**Effect on runs.** The update applies to the next run. It does not wait. The daemon restart in step 7 is the same as `cue daemon install` today, which re-adopts running agents (`test/service-e2e.sh:106-111`).

| Run state | Effect |
|---|---|
| queued item, no run | the next run uses the new job, gate, and skill |
| running agent | keeps running; the new daemon adopts its shim |
| gate check in progress | the restart stops it; the next tick checks again with the new gate |
| pending `ended` or `progress` hook | runs the gate on disk, which is the new gate |
| gate protocol changed, run in flight | the daemon keeps the old gate until the run ends (`daemon.go:309-312`); step 10 prints the hold |

**macOS.** The daemon install signs the binary with the user's local identity, so only the user runs `cue update`. No job file and no gate names it.

**docs/design.md.** Add to the section that slice 1 adds: the command, the refusal rule, the temporary worktree, and the next-run rule. Add `cue update` to the command list in `README.md` if it lists `cue install`.

### Security

The command gives no run any power. The daemon refuses a caller inside a run (`internal/daemon/api.go:315-336`), and the guard refuses every `cue` command in a run except `cue report`. The guard, the policy, and the secrets do not change.

- `cue update` runs `git fetch` with the user's credentials. It runs `go build` on code from `origin/main`. The user builds the same code by hand today.
- The commit is resolved to a full SHA before use. A value that starts with `-` is refused, so it cannot become a git option.
- `--record-from` writes a folder into the record. `PlanFor` applies the rules of `ReadRecord`, so a relative path, `..`, and a missing folder are refused.
- The worktree and the build folder come from `os.MkdirTemp`, with mode 0700.

Attack inputs for `internal/guard/attacks_test.go`. Each must be refused:

- A run calls `cue update`.
- A run calls `cue update --commit abc123`, and `/usr/local/bin/cue update`.
- A run calls `cue install lifecycle:x --record-from /tmp/evil`.
- A run calls `cue install lifecycle:x --from /tmp/evil --record-from /tmp/evil`.
- A run chains it: `cue report probe; cue update`.

Add them to `TestLifecycleCommandAttacks` (`attacks_test.go:384`) or to a new test next to `TestSourceFileAttacks` (`attacks_test.go:407`).

### Tests

**internal/cli/update_test.go** (new). Use a bare `origin` in `t.TempDir()`. No network.
- A checkout one commit behind `origin/main` is refused. The message names both commits.
- `--commit` of an older commit on `main` passes.
- `--commit` of a commit that is not on `main` is refused.
- `--commit` with a value that starts with `-` is refused.
- A failed fetch (the `origin` folder is removed) is refused, with and without `--commit`.
- A dirty tree passes the refusal rule, prints the note, and the build runs in the worktree: a marker file in the dirty tree is not in the worktree.
- Step order, with fakes for the build and the daemon install: worktree, build, daemon install, lifecycle install, worktree removed. The test records the calls.
- The worktree is removed after a failed build, a failed daemon install, and a failed lifecycle install.
- A lifecycle with no record, and one with a record folder outside the repository, are skipped with a line. The others install.
- The install of a lifecycle gets `--from <worktree>/<rel>` and `--record-from <record folder>`.
- Outside a repository, the command refuses with the archive message.
- `cue update` with a client inside a run is refused by the daemon. No job runs the command: no job file or gate in `contrib/` and `test/` names `cue update`. Use the style of the existing check for `cue install`.

**internal/cli/install_test.go or lifecycle_record_test.go**
- `cue install lifecycle:x --from <dir> --record-from <other>` writes a record that names `<other>`, and a source file with the commit of `<dir>`.
- `--record-from` with a relative path, a `..` path, or a missing folder is refused, and nothing is written.
- `cue install --help` and `usage` do not name `--record-from`.

**internal/lifecycleinstall/plan_test.go**
- `PlanFor` with `RecordFrom` writes it into the record entry. Without it, the record names `src` as before.
- After an install with `RecordFrom`, `Drift` reads the record folder and not the build folder.

**internal/daemon** (run-state test)
- Install lifecycle A, start a fake run, install lifecycle B over it, restart the daemon. Check each row of the run-state table. The gate protocol row checks the `invalid` condition and the text with the run ID.

**internal/guard/attacks_test.go**
- The attack inputs in Security.

**test/service-e2e.sh** (Linux, after step 6, `:95-111`)
- Create a local bare `origin` and a checkout at `origin/main` that holds a minimal lifecycle. Run `cue update` with the `slow` run in progress. Check that the command exits 0, that the run process survived, and that the run ends done. Check that `cue update` from a checkout one commit behind exits 1.

**Not checked in CI.** No CI job runs macOS (`.github/workflows/ci.yml:4-9`). A person runs `cue update` once on a Mac before the tag, and checks the signature and the launchd restart. Release notes name the command, its refusal rule, and the next-run rule.
