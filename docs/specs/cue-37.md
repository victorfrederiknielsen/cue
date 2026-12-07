# CUE-37: One command to update the daemon and the jobs

This spec is slice 1 of 2: record the source commit and show drift. Slice 2 (`cue update`) is a later task. The design is in `docs/specs/cue-37/engineering.md` and is approved. This spec follows it.

## Problem

cue develops itself. A merge to `main` often changes the daemon, the kit, or the dev-cue jobs. The installed copies then differ from `main` until the user installs again. In five days the user ran `bin/cue daemon install` 12 times and asked to reinstall the jobs about 12 times.

Stale installs caused two incidents:

- 2026-11-08: an install from a stale checkout put old gates back.
- 2026-11-09: the installed `auto-merge` gate lacked a merged rule, and the user asked why PRs did not merge.

Today nothing tells the user that an install differs from its source, or from which commit the install came.

## Goal

- `cue install lifecycle:<name>` records the source commit and one hash for each installed file.
- `cue doctor`, `cue show lifecycle:x`, and the TUI use one function, `lifecycleinstall.Drift`. They print the same commit and the same drift lines for the same fixture.
- An install made before this change shows "source commit unknown". It never shows drift from that alone.
- An older binary still reads every file that this change writes.

## Not in scope

- The `cue update` command, the `RecordFrom` field, and the run-state test. They belong to slice 2.
- A fix for the skill folder swap in `Apply` (`internal/lifecycleinstall/apply.go:96`, `:126`). See Open questions.
- A drift check against git, a git remote, or the network.
- A change to the install record `installs/<name>.yaml`.
- A change to the `stale` condition for rendered job files (`internal/daemon/daemon.go:369`).

## Design

### internal/lifecycleinstall

**The source file.** `PlanFor` (`plan.go:118`) adds one entry after the record entry (`plan.go:225`): kind `source`, destination `installs/source/<name>.yaml`. Its content:

```yaml
commit: 4f2a9c1e0b7d...   # full SHA, or "" when unknown
modified: false           # true when the source folder had uncommitted changes
installed: 2026-11-10T09:12:00Z
files:
  - dst: /Users/x/.config/cue/jobs/build.yaml
    sha256: 9b1c...
```

- Add `KindSource` next to `KindRecord` (`plan.go:27`). `writeInstallPlan` (`internal/cli/install.go:28`) does not count it, as it does not count the record.
- Add `Commit` and `Modified` to `Dest`. `PlanFor` runs no git. The caller gives the commit.
- A skill folder has one line in `files`. Its hash covers the sorted file list and contents. The hash reuses `tree` (`plan.go:351`).
- The uninstall that removes the record (`internal/cli/lifecycle.go`) also removes the source file.
- The install record does not change. An older binary refuses an unknown record field (`record.go:56`), so a new field there would break a rollback.

**`ReadSource(installsDir, name) (Source, error)`** follows `ReadRecord` (`record.go:35`): a plain name, no symlink, a regular file. A missing file returns `ErrNoSource`. It decodes without `KnownFields`, so a later field does not break an older binary.

**`Drift`** serves every surface:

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

- `Drift` calls `ReadRecord`, then `PlanFor(from, name, dest)`. It drops the `record` and `source` entries. Otherwise each new commit marks the record as changed.
- A missing source file sets `Commit` to "". The state comes from the file comparison only. A missing commit never makes drift.
- When the record folder is gone (`record.go:71`), `Drift` sets `source-missing`. It does not report drift.
- The kit is not in the plan: `gateFiles` skips `.cue/` (`plan.go:267`). `Drift` compares each gate folder's `.cue/kit.sum` with the embedded kit of the binary, and names the source as `cue <version.String()>` (`internal/version/version.go:12`).
- The kit hash list lives in `internal/cli` today. Move it to a function that `lifecycleinstall` can call. If the import graph refuses that, `Drift` takes the kit hash list as an argument.

### internal/cli

- **`cue install`** (`install.go:44`) finds the commit before `PlanFor`: `git -C <from> rev-parse HEAD`, and `git -C <from> status --porcelain -- .` for `Modified`. No git, or a folder outside a repository, gives an empty commit. The install still works.
- **`cue doctor`** (`system.go:214`) calls `Drift` for each lifecycle with a record. It works with the daemon down. It runs no fetch.
- **`cue show lifecycle:x`** (`cli.go:751`) prints the `Drift` field of the lifecycle view.

The same three lines appear on each surface:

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

### internal/daemon

- The daemon computes `Drift` for each lifecycle after each reload and on a timer of 60 s. The source folder can change after a `git pull` while no installed file changes. It calls `Drift` outside `d.mu` and stores the result in a cache.
- `LifecycleView` (`api.go:119`) gets a field `Drift *lifecycleinstall.Report`. `lifecycleViews` (`lifecycle.go:201`) reads the cache. It does not compute drift while it holds `d.mu`.
- The reload log line (`logSettings`, `daemon.go:329`) adds the recorded commit.
- The `stale` condition stays. It says "run cue job render". Drift says "run cue update". The two share no word.

### internal/tui

The lifecycle head row (`tui/jobrows.go:159`, `headState`) shows a `drift` marker when `Report.State` is `drift`. The detail shows the three lines above. The TUI runs no git and reads only the view.

### Data and state

| File | Change | An old file |
|---|---|---|
| `installs/<name>.yaml` | none | reads as now |
| `installs/source/<name>.yaml` | new | missing: "source commit unknown", no drift from that alone |
| `LifecycleView` JSON | new field `drift` | an old TUI ignores the field |

An older binary does not read `installs/source/`, so a rollback works. A lifecycle name cannot collide with the folder `source`: `PlainName` (`plan.go:96`) refuses `/`, and the record file adds `.yaml`.

### docs/design.md

Add a short section: the source file, the drift check, and the rule that a missing commit is never drift.

## Security

No change to the guard, the policy, or the secrets. A run gains no power. The daemon already refuses install calls from inside a run (`internal/daemon/api.go:315-336`).

- `ReadSource` refuses a symlink, as `ReadRecord` does.
- `Drift` writes nothing and runs no git.
- `cue install` runs `git` in the user's own source folder, as the user.

Attack inputs for `internal/guard/attacks_test.go`; all must be refused:

- A run writes `installs/source/x.yaml`.
- A run replaces `installs/source/x.yaml` with a symlink.
- A run calls `cue install lifecycle:x` from inside a run.

## Tests

**internal/lifecycleinstall**
- An install writes the source file with the commit and one hash for each file.
- `Drift` on an install with no source file: state `same`, commit "", text "source commit unknown".
- `Drift` after an edit of a source gate: one changed entry, and the recorded commit.
- `Drift` after a file is removed from the source: one entry in `Removed`.
- `Drift` with the source folder gone: `source-missing`, not drift.
- The record entry and the source entry never appear in `Changed`.
- A source file that is a symlink is refused.
- An old binary's record reader accepts the record that this change writes (the record is unchanged).

**internal/cli**
- `cue install` from a folder outside a repository installs with an empty commit.
- Single source: one fixture. `cue doctor`, `cue show lifecycle:x`, and the TUI head render print the same commit.

**internal/daemon**
- The `/lifecycles` view carries the `Drift` that `cue doctor` prints for the same fixture.
- The cache refreshes after a reload and on the timer. `lifecycleViews` computes no drift under `d.mu`.

**internal/tui**
- The head row shows `drift` for state `drift`, and nothing for `same` and `unknown-source` (`drive_test.go` style).

**internal/guard/attacks_test.go**
- The three attack inputs in Security.

**test/upgrade-check.sh** (`:164-175`)
- Install a lifecycle with the old binary. The new binary's `cue doctor` prints "source commit unknown" and no drift line.

## Open questions

1. **The kit check in the daemon.** The kit compares with the binary that runs the check. A `cue doctor` from an older `bin/cue` can report kit drift that the daemon does not. Suggestion: `cue doctor` asks the daemon for its version when the daemon is up, and compares with that kit.
2. **The drift timer.** 60 s reads every gate and skill tree of each lifecycle. Suggestion: keep 60 s, and measure on the dev-cue lifecycle in this slice.
3. **The skill folder swap.** `Apply` leaves a short window with no skill folder (`apply.go:96`, `:126`). It exists today with `cue install`. Suggestion: accept it here and file a follow-up for an atomic swap.
