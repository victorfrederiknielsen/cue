# CUE-37 engineering design: one command to update the daemon and the jobs

## Summary

1. A new file, `installs/source/<name>.yaml`, records the commit of each lifecycle install and the hash of each installed file. The install record `installs/<name>.yaml` does not change, because an older binary refuses a field that it does not know (`internal/lifecycleinstall/record.go:56`). A rollback then still works.
2. One function, `lifecycleinstall.Drift`, compares the installed files with the recorded source folder, without git and without the network. `cue doctor`, `cue show lifecycle:x`, and the TUI print its result.
3. A new command, `cue update`, fetches `origin`, and refuses unless `HEAD` equals `origin/main` or the user gives `--commit <sha>` on `main`. It builds that commit in a temporary git worktree, runs `daemon install`, and then installs each lifecycle that this repository installed before.
4. The update applies to the next run. It does not wait for runs in flight. Each run state has a defined effect, and a test proves it.
5. Finding about today's code: `Apply` moves an old skill folder aside before it renames the new one in place (`internal/lifecycleinstall/apply.go:96`, `:126`). A run that reads its skill at that moment can see no folder. This design does not fix it; see Open questions.

## Design

### internal/lifecycleinstall

**The source file.** `PlanFor` (`plan.go:118`) adds one more entry after the record entry (`plan.go:220-226`): kind `source`, destination `installs/source/<name>.yaml`, and `Data` with this content:

```yaml
commit: 4f2a9c1e0b7d...   # full SHA, or "" when unknown
modified: false           # true when the source folder had uncommitted changes
installed: 2026-11-10T09:12:00Z
files:
  - dst: /Users/x/.config/cue/jobs/build.yaml
    sha256: 9b1c...
  - dst: /Users/x/src/cue/contrib/dev-cue/build.gate.ts
    sha256: 77ad...
```

- One commit for each install. Every file of one install comes from one tree, so one commit per install answers "from which commit did this file come" for each file in `files`.
- `Dest` gets one field, `Commit` (with `Modified`). `PlanFor` does not run git. The caller gives the commit.
- A skill folder has one line in `files`, with the hash of its sorted file list and contents. The hash reuses `tree` (`plan.go:351`).
- A new kind constant, `KindSource`, sits next to `KindRecord` (`plan.go:27`). `writeInstallPlan` (`cli/install.go:36`) does not count it, as it does not count the record.
- `Dest` gets one more field, `RecordFrom`. When it is set, the record names that folder and not `src`. Only `cue update` sets it (see below).
- The uninstall that removes the record (`cli/lifecycle.go:505`) also removes the source file.

**Reading the source file.** `ReadSource(installsDir, name) (Source, error)` follows `ReadRecord` (`record.go:35`): no symlink, a plain name, and a regular file. A missing file returns `ErrNoSource`. It decodes without `KnownFields`, so a later field does not break an older binary.

**The drift check.** One function serves every surface:

```go
// Drift compares the installed files of a lifecycle with its recorded source folder.
// It runs no git and no job code, and it writes nothing.
func Drift(installsDir, name string, dest Dest) Report

type Report struct {
	Lifecycle string
	Commit    string   // from the source file; "" means unknown
	Modified  bool
	State     string   // "same", "drift", "unknown-source", "source-missing", "no-record"
	Changed   []Entry  // entries of PlanFor whose status is not "same", without record and source
	Removed   []string // files in the source file that the source folder no longer has
	Kit       []string // gate folders whose .cue/kit.sum differs from this binary's kit
	Err       string
}
```

- It calls `ReadRecord`, then `PlanFor(from, name, dest)`, and drops the `record` and `source` entries. Without that step, each new commit would mark the record itself as changed.
- A missing source file sets `Commit` to "" and prints "source commit unknown". The state comes from the file comparison only. A missing commit never makes drift.
- `ReadRecord` fails when the folder is gone (`record.go:71`). Drift then sets `source-missing` and does not report drift.
- The kit is not in the plan: `gateFiles` skips `.cue/` (`plan.go:267`), and `gateKit` writes the kit from the binary (`cli/gatecmd.go:73`). Drift compares each gate folder's `.cue/kit.sum` with the binary's embedded kit. The source of the kit is the binary, so the report names it as `cue <version.String()>` (`internal/version/version.go:12`). The daemon's kit check uses the daemon binary.

The kit compare needs the embedded kit, which `cli` holds today. Move the kit hash list to a function that `lifecycleinstall` can call. If the import graph refuses that, `Drift` takes the kit hash list as an argument.

### internal/cli

**`cue install`** (`install.go:44`) finds the commit of the source folder before `PlanFor`: `git -C <from> rev-parse HEAD`, and `git -C <from> status --porcelain -- .` for `Modified`. No git, or a folder outside a repository, gives an empty commit. The install still works.

**`cue doctor`** (`system.go:214`) calls `Drift` for each lifecycle with a record. It works with the daemon down. It runs no fetch.

**`cue show lifecycle:x`** (`cli.go:751`) prints the `Drift` field of the lifecycle view.

Sample output, the same three lines on each surface:

```
installed from 4f2a9c1e0b7d (2026-11-10 09:12)
drift: 2 files differ from the source folder: gate:build.gate.ts, skill:build
kit: differs from cue dev (8a1c22f03e9b) in 1 gate folder
```

For an old install:

```
installed from: source commit unknown (installed before cue recorded it)
drift: none
```

**`cue update`**, a new file `cli/update.go` next to `install.go`:

```
cue update [--commit <sha>]
```

Steps, in this order. Each step prints one line with its result. The first failure stops the command and exits 1.

1. Ask the daemon for `/lifecycles`, as `cmdInstall` does (`install.go:77`). The daemon refuses a caller inside a run (`internal/daemon/api.go:315-336`). So no job can run `cue update`.
2. Find the repository: `git rev-parse --show-toplevel` in the current folder. Outside a repository, refuse: "cue update needs a checkout of cue. An archive install updates from a release."
3. Run `git fetch origin main`. When the fetch fails, refuse, and print the reason. Never print "up to date" without a fetch.
4. Pick the commit:
   - No `--commit`: refuse unless `HEAD` equals `origin/main`. The message names both commits and says: "Run git pull, or give --commit <sha>."
   - `--commit <sha>`: refuse unless the commit is an ancestor of `origin/main` (`git merge-base --is-ancestor <sha> origin/main`). An older commit of `main` is allowed, because the user named it.
5. Add a temporary worktree: `git worktree add --detach <tmp> <sha>`. Uncommitted changes in the user's checkout cannot reach the build. So a dirty tree is not a refusal. The command prints a note when the tree is dirty.
6. Build: `go build -o <tmp-bin>/cue ./cmd/cue` in the worktree. The build stamps `vcs.revision`, so `cue version` names the commit.
7. Run `<tmp-bin>/cue daemon install`. This copies, signs, restarts the service, and waits up to 20 s for `/status` (`system.go:73-113`). The next step does not start before the daemon answers.
8. For each lifecycle whose record folder is inside this repository: run the installed binary, `install lifecycle:<name> --from <worktree>/<rel>`. `rel` is the record folder relative to the repository top. The new binary installs, so the kit is the new kit. A hidden flag passes `RecordFrom` = the old record folder, so that the record keeps naming the user's checkout. The settings screen writes there (`internal/settings/target.go:112`).
9. Remove the worktree with `git worktree remove --force`, also after a failure.
10. Print one line for each job that the daemon holds after the reload, such as a gate protocol hold (`internal/daemon/daemon.go:301-306`). A hold exits 1, as a load problem does for `cue install` (`install.go:116`).

A second run after a failure finishes the work: `Apply` leaves an entry that is the same alone (`apply.go:30-41`).

On macOS the daemon install signs the binary with the user's local identity, so only the user runs `cue update`. No job file and no gate names it.

### internal/daemon

- The daemon computes `Drift` for each lifecycle after each reload and on a timer of 60 s. The source folder can change after a `git pull`, while no installed file changes. It calls `Drift` outside `d.mu`, and stores the result in a cache.
- `LifecycleView` (`api.go:119`) gets a field `Drift *lifecycleinstall.Report`. `lifecycleViews` (`lifecycle.go:201`) reads the cache, and does not compute drift while it holds `d.mu`. The TUI polls this view.
- The reload log line (`logSettings`, `daemon.go:329`) adds the recorded commit of the lifecycle.
- The existing `stale` condition (`daemon.go:369`) stays as it is. It is for rendered job files (`cue job render`) and says "run cue job render". Drift is for installs and says "run cue update". The two do not share a word.

### internal/tui

The lifecycle head row (`tui/jobrows.go:159`, `headState`) shows one more marker, `drift`, when `Report.State` is `drift`, and the detail shows the three lines above. The TUI runs no git and reads only the view.

## Data and state

| File | Change | An old file |
|---|---|---|
| `installs/<name>.yaml` | none | reads as now |
| `installs/source/<name>.yaml` | new | missing: "source commit unknown", no drift from that alone |
| `LifecycleView` JSON | new field `drift` | an old TUI ignores the field |
| store | none | none |

- Rollback: an older binary does not read `installs/source/`, so it works as before.
- The source folder is a subfolder of `installs/`. A lifecycle name cannot collide with it, because `PlainName` (`plan.go:96`) refuses `/`, and `RecordFile` adds `.yaml`.

## Security

- No run gains any power. `cue update` is refused inside a run by the daemon (`api.go:315-336`). The guard's existing rule on `~/.local/state/cue/**` and the config folder stays.
- `cue update` runs `git fetch` with the user's credentials, and `go build` on code from `origin/main`. It is the same code that the user builds by hand today.
- The hidden `RecordFrom` flag writes a folder into the record. `ReadRecord` already refuses a relative path, `..`, and a symlink (`record.go:47-69`). The flag accepts only a folder that already exists.
- `ReadSource` refuses a symlink, as `ReadRecord` does.
- Attack inputs for `internal/guard/attacks_test.go`: a run that calls `cue update`; a run that calls `cue install lifecycle:x --record-from /tmp/evil`; a run that writes `installs/source/x.yaml`. All three must be refused.

## Tests

**internal/lifecycleinstall**
- An install writes the source file with the commit and one hash for each file.
- `Drift` on an install with no source file: state `same`, commit "", and the text "source commit unknown".
- `Drift` after an edit of a source gate: one changed entry, and the recorded commit.
- `Drift` after a file is removed from the source: one entry in `Removed`.
- `Drift` with the source folder gone: `source-missing`, not drift.
- The record entry and the source entry never appear in `Changed`.
- A source file that is a symlink is refused.

**internal/cli**
- With a bare `origin` in `t.TempDir()`, no network:
  - a checkout one commit behind `origin/main` is refused;
  - `--commit` of an older commit on `main` passes;
  - `--commit` of a commit that is not on `main` is refused;
  - a failed fetch is refused;
  - a dirty tree does not reach the build.
- The steps run in order (build, daemon install, lifecycle install), with fakes for the build and the daemon install.
- `cue update` with a client inside a run is refused.
- Single source: one fixture, `cue doctor`, `cue show lifecycle:x`, and the TUI head render all print the same commit.

**internal/daemon**
- The run-state test (below).
- The `/lifecycles` view carries the `Drift` that `cue doctor` prints for the same fixture.

**Run-state test.** The update applies to the next run. A daemon test installs lifecycle A, starts a fake run, installs lifecycle B over it, and restarts the daemon. It checks each state:

| Run state | Effect |
|---|---|
| queued item, no run | the next run uses the new job, gate, and skill |
| running agent | keeps running; the new daemon adopts its shim (`runs.go:884`) |
| gate check in progress | the restart stops it; the next tick checks again with the new gate |
| pending `ended` or `progress` hook | runs the gate on disk, which is the new gate (`hooks.go:39-91`) |
| gate protocol changed, run in flight | the daemon keeps the old gate until the run ends (`daemon.go:301-306`); `cue update` prints the hold |

**test/upgrade-check.sh** (`:164-175`) also installs a lifecycle with the old binary. The new binary's `cue doctor` prints "source commit unknown" and no drift line.

**test/service-e2e.sh** (`:95-111`, Linux) runs `cue update` against a local bare `origin`, with a run in progress, and checks that the run ends.

## Rollout

- CI runs the Go tests on Linux (`test/ci.sh:25`). No CI job runs macOS (`.github/workflows/ci.yml:4-9`). Before the tag, a person runs `cue update` once on a Mac, and checks the signature and the launchd restart.
- The release archives do not change. A user who installed from an archive has no checkout, so `cue update` refuses with the message of step 2.
- An existing user needs no manual step. Old installs show "source commit unknown" until the next install or update.
- Release notes: the new command, its refusal rule, the "source commit unknown" text, and the next-run rule.

## Alternatives

- **A `commit` field in the install record.** Rejected: an older binary refuses the record (`record.go:56`), and a rollback breaks the settings screen (`settings/target.go:112`).
- **A git remote and branch in the lifecycle file.** Rejected: the daemon, `cue doctor`, and the TUI then need the network and a credential. The local recorded folder answers "differs from its source" without either.
- **A drift check against the file at the recorded commit, read from git.** Rejected for now: it needs git in the daemon. The file comparison with the source folder finds the incidents of 2026-11-08 and 2026-11-09.
- **Wait for runs in flight.** Rejected: a long run blocks the update, and a person must watch. The daemon already re-adopts running agents, and holds a protocol change.
- **Build from the user's checkout.** Rejected: uncommitted files reach the build. The temporary worktree builds exactly the named commit.
- **Reuse the `stale` condition.** Rejected: it is per job and for rendered job files. Drift is per lifecycle and includes gates, skills, and the kit.

## Slices

1. **Record the commit and show drift.** The source file, `ReadSource`, `Drift`, the `cue install` commit, the daemon cache, the view field, `cue doctor`, `cue show`, the TUI marker, and their tests. Buildable and useful alone.
2. **`cue update`.** The command, the hidden `RecordFrom` flag, the run-state test, and the e2e step. It needs slice 1 only to write the commit. It can merge after slice 1.

## Open questions

1. **Hooks of a run in flight use the new gate.** An `ended` hook of a run that the old gate started runs the new gate (`hooks.go:39-91`). Suggestion: accept this. Gates must already read items from an older gate version, and a protocol change is held. Pinning the gate for each run is a larger change.
2. **The skill folder swap.** `Apply` leaves a short window with no skill folder (`apply.go:96`, `:126`). Suggestion: accept it for this task and file a follow-up for an atomic swap. It exists today with `cue install`.
3. **A failed fetch.** Suggestion: refuse, also with `--commit`. The other choice is to check `--commit` against the last fetched `origin/main` and print a warning.
4. **Which lifecycles the update installs.** Suggestion: each lifecycle whose record folder is inside this repository. The other choice is a `lifecycle:<name>` argument.
5. **The kit check in the daemon.** The kit compares with the binary that runs the check. A doctor run from an older `bin/cue` then reports kit drift that the daemon does not. Suggestion: `cue doctor` asks the daemon for its version when the daemon is up, and compares with that kit.
6. **The drift timer.** 60 s reads every gate and skill tree of each lifecycle. Suggestion: keep 60 s, and measure on the dev-cue lifecycle in slice 1.
