# CUE-16.3: Pause, resume, install, and remove a whole lifecycle

This spec is slice 3 of CUE-16. Slice 1 (`docs/specs/cue-16.md`) and slice 2
(`docs/specs/cue-16.2.md`) landed. The daemon knows each lifecycle: `Daemon.lifecycles`,
`lifecycleListed`, `lifecycleErrs`, and `GET /lifecycles` (`internal/daemon/lifecycle.go:198`).
The `ref` function already knows the kind `lifecycle` (`internal/cli/cli.go:244`). This slice
adds the commands that act on a whole lifecycle. It follows the approved UX document
(`docs/specs/cue-16/ux.md`: "`cue pause` and `cue resume`", "`cue install` and `cue remove`",
"Errors", Journey 3).

## Problem

An operator who runs the six dev-cue jobs stops and starts them one at a time.

- `cue pause job:x` and `cue resume job:x` act on one job
  (`internal/daemon/api.go:393-416`). `cue pause --all` acts on every job, including jobs
  outside the flow (`api.go:417-433`).
- The store keeps `paused` as one flag (`internal/store/store.go:24`). It does not say who
  paused the job. A command that resumes "the jobs that I paused" cannot tell them from a job
  that a person paused on purpose.
- `contrib/dev-cue/install.sh` installs the lifecycle file and the jobs with `cp`. It
  needs a shell, a checkout of the repository, and a name list. It cannot tell the operator
  what changed. It cannot undo a half-finished copy.
- Nothing removes a lifecycle. `cue rm` takes a job (`internal/cli/cli.go:1479`).

## Goal

When this slice is done:

1. `cue pause lifecycle:<name>` pauses each job of the lifecycle and prints one line for each
   job, the totals, and the undo command. A run in progress keeps going.
2. `cue resume lifecycle:<name>` resumes only the jobs that the lifecycle pause paused. A job
   that a person paused stays paused, and its line says how to resume it. A budget hold or a
   failure hold stays, and its line gives the command that clears it.
3. One daemon call returns one result for each job. A failure on one job does not change the
   result of another.
4. `cue install lifecycle:<name> --from <dir>` writes the lifecycle file, its jobs, their gates,
   and their skills, all or none. The same command upgrades.
5. `cue remove lifecycle:<name>` deletes the lifecycle file only, and prints the shared values
   that each job then loses.
6. An unknown name prints `cue: no lifecycle "dev". Known: dev-cue`. With the daemon down,
   each command prints today's error and changes nothing.
7. `cue pause job:x`, `cue resume job:x`, `cue pause --all`, and `cue resume --all` print what
   they print today.

A test checks each point (see "Tests").

## Not in scope

- The TUI keys `p` and `u` on a heading row: slice 4. The TUI still builds and passes its
  tests. It does not read the new field.
- A flag that resumes jobs that a person paused (decided: no, see "Resume").
- Stopping a merge on GitHub. A lifecycle pause stops cue jobs only. A PR that a person merges
  still lands, and the next job waits, paused (decided).
- Cancelling a run. A run in progress keeps going.
- The first-time setup of dev-cue: the clone, `app-token.sh`, and the secret in `config.yaml`.
  `install.sh` keeps them (see "Install").
- Any change to the loader, the merge rule, the handover checks, or the `lifecycle` condition.
- Any change to the guard or the policy.

## Design

### The pause marker

Add a column to `jobs`: `paused_by TEXT NOT NULL DEFAULT ''`. Add it to the `columns` list
(`internal/store/store.go:168`), which `addColumns` applies to a new and an old database
(`store.go:250`). Do not edit the `CREATE TABLE` text.

The value is the reason of the pause: `lifecycle:<name>`, or `''` for a pause by hand.

`JobState` (`store.go:311`) gains `PausedBy string `json:"paused_by,omitempty"``. `Store.Job`
reads the column.

Two store methods keep the marker true:

```go
// SetPaused sets or clears a pause by hand. It clears the marker.
func (s *Store) SetPaused(name string, paused bool) error
// PauseFor pauses a job for a reason such as "lifecycle:dev-cue", in one statement.
func (s *Store) PauseFor(name, reason string) error
```

`SetPaused` keeps its signature. It now also sets `paused_by=''`. So a person who pauses or
resumes a job takes over the pause: a later `cue resume lifecycle:` leaves that job alone. `cue
resume job:x` clears the marker as it clears the pause. The callers of `SetPaused`
(`api.go:395,405,419,427`, `internal/daemon/actions.go:388`) need no change.

A database from before this slice has `paused_by = ''` on each paused job. A lifecycle resume
then leaves them paused. This is the safe side: cue never resumes a job that it did not pause.

### The result type

New in `internal/daemon/api.go`:

```go
// JobResult is what a lifecycle pause or resume did to one job.
type JobResult struct {
    Job      string   `json:"job"`
    Result   string   `json:"result"`             // see the table
    PausedBy string   `json:"paused_by,omitempty"` // for stays_paused: "hand" or "lifecycle:<x>"
    Holds    []string `json:"holds,omitempty"`     // for held: the holds that stay
    Running  []string `json:"running,omitempty"`   // run IDs that keep going
    Error    string   `json:"error,omitempty"`     // for failed
}
// LifecycleResult is the answer of POST /lifecycles/{name}/pause and /resume.
type LifecycleResult struct {
    Lifecycle string      `json:"lifecycle"`
    Verb      string      `json:"verb"` // pause or resume
    Jobs      []JobResult `json:"jobs"` // in stage order
}
```

`Result` is one of these words:

| Result | Verb | Meaning |
|---|---|---|
| `paused` | pause | The job was not paused. It is paused now, with the marker. |
| `already_paused` | pause | The job was paused. Nothing changed, and the marker stays as it was. |
| `resumed` | resume | The lifecycle pause is undone, and no hold stops the job. |
| `not_paused` | resume | The job was not paused, and no hold stops it. Nothing changed. |
| `stays_paused` | resume | Someone else paused it. Nothing changed. |
| `held` | resume | A hold stops the job. Cue clears the lifecycle pause if it set it. |
| `failed` | both | The store or the job lookup failed. `Error` says why. |

### The endpoints

Two routes in `routes` (`api.go:289`), after `GET /lifecycles`:

- `POST /lifecycles/{name}/pause`
- `POST /lifecycles/{name}/resume`, with the query `over_budget=1`

Both sit behind `d.auth`, so a caller inside a run gets 403 as for every route (`api.go:271`).

The handler finds the lifecycle in `lifecycleViews()`. It takes the job list from `Jobs`:
the stage order for a good lifecycle, and the last good list for a broken one. A broken
lifecycle pauses and resumes like a good one: this is when an operator needs it most. An
unknown name returns 404 with the text `no lifecycle "dev". Known: dev-cue` (or `Known:
none`), which is the text of `findLifecycle` (`internal/cli/lifecycle.go:250`). Both places
build the text with one function. Put it in `internal/daemon/lifecycle.go` and let the CLI
call it.

The handler works job by job. It takes no lock across jobs and starts no transaction: the store
pauses job by job today, and a failure must not undo the jobs that worked. Each store call is
one statement, so each job changes atomically. Then the handler publishes `jobs` (as
`api.go:396` does), and on resume it calls `d.poke()` (`api.go:414`). It always answers 200
with the list, even when a job failed. The `failed` result carries the failure.

**Pause, for each job `n`:**

1. `d.Store.EnsureJob(n)`, as the single pause does (`api.go:394`).
2. Read `js, err := d.Store.Job(n)`. On error: `failed`.
3. If `js.Paused`: `already_paused`. The marker stays.
4. Else `d.Store.PauseFor(n, "lifecycle:"+name)`: `paused`. On error: `failed`.
5. In both cases, set `Running` to the IDs of the active runs of `n`. These are the runs that
   `jobView` lists (`api.go:207`). A run is never touched.

**Resume, for each job `n`:**

1. `d.Job(n)` must be loaded. If not: `failed` with `job n is not loaded`, as the single resume
   does (`api.go:401`).
2. Read `js`. On error: `failed`.
3. If `js.Paused` and `js.PausedBy != "lifecycle:"+name`: `stays_paused`, with `PausedBy` set to
   `hand` when the marker is empty, and to the marker otherwise. Skip steps 4 to 6.
4. If `over_budget=1` and the job has a `budget` hold: clear it with `d.Store.SetHold(n,
   "budget", "")`, as the single resume does (`api.go:406`). Read `js` again.
5. If `js.Paused` (it is ours): `d.Store.SetPaused(n, false)`. Then reset the next check as the
   single resume does: when `NextCheck` is 0 or past, `SetNextCheck(n, now, js.LastCheck)`
   (`api.go:409-412`). Move these lines into one helper that the single and the lifecycle resume
   both call, so the two cannot differ.
6. If the job has holds: `held`, with the hold names sorted. Else if step 5 ran: `resumed`. Else:
   `not_paused`.

A job with a `lifecycle` condition and no hold resumes, but `Runnable()` still refuses to start
it (`store.go:325`). The line says `resumed`. This is correct: the broken file is the cause, and
`cue validate` names it.

### `cue pause` and `cue resume`

`cmdPause` (`internal/cli/cli.go:534`) reads the ref with `ref(a, "job")`. For the kind
`lifecycle` it posts to `/lifecycles/<name>/<verb>` with `?over_budget=1` when the flag is set.
A ref of any other kind takes today's path. `--all` together with a ref is an error: `give
lifecycle:<name>, job:<name>, or --all, not both`.

The CLI prints this, for `pause`:

```
pause lifecycle:dev-cue · 6 jobs
  job:triage               paused
  job:council-prd          paused · run:rjqk5 keeps going
  job:council-ux           paused
  job:council-engineering  paused
  job:spec-draft           already paused
  job:build                paused
5 paused · 1 already paused · 1 run keeps going
undo with: cue resume lifecycle:dev-cue
```

For `resume`:

```
resume lifecycle:dev-cue · 6 jobs
  job:triage               resumed
  job:council-prd          resumed
  job:council-ux           resumed
  job:council-engineering  resumed
  job:spec-draft           stays paused (paused by hand) · resume it with: cue resume job:spec-draft
  job:build                stays ▲budget · clear it with: cue hold clear job:build budget
4 resumed · 1 stays paused · 1 held
```

Rules:

- The first line is `<verb> lifecycle:<name> · <n> jobs`. Each job line is `job:<name>`,
  padded to the longest name, then the text.
- Text for each result: `paused`, `already paused`, `resumed`, `not paused`, `stays paused
  (paused by <who>) · resume it with: cue resume job:<name>`, and `failed: <error>`. `<who>` is
  `hand` or the marker, such as `lifecycle:old`.
- `held`: `stays ▲<hold>` for each hold, joined by `, `, then ` · clear it with: ` and one
  `cue hold clear job:<name> <hold>` for each hold, joined by `; `. `cue hold clear` takes
  `harness`, `budget`, and `failures` (`cli.go:564`), which are the hold names.
- A job with `Running` adds ` · run:<id> keeps going` for each run. This applies to `pause`
  only.
- The totals line counts each result, in the order of the table, and leaves out a count of 0:
  `<n> paused · <n> already paused · <n> resumed · <n> not paused · <n> stays paused · <n> held
  · <n> failed`. On pause, it ends with `· <n> run keeps going` or `· <n> runs keep going` for
  the total of `Running`, when it is above 0.
- `undo with: cue resume lifecycle:<name>` prints after a pause that paused at least one job.
  `resume` prints no undo line.
- When a job failed, the last line is `retry with: cue <verb> lifecycle:<name>`.
- The exit code is 1 when at least one job failed, and 0 otherwise. `cmdPause` returns the error
  value `errReported`, and `Main` exits 1 for it without a second message (`cli.go:218`).
  The output of the other jobs stays.
- `--json` prints the `LifecycleResult`, and the same exit code applies.
- A pause that finds every job already paused prints the lines, `<n> already paused`, and no undo
  line.
- When the daemon is down, `c.Post` returns today's error, which `Main` prints as `cue: <error>`
  (`cli.go:218`). No file or store changes.

### Resume: why no flag for a pause by hand

The UX document asks whether `cue resume lifecycle:` offers a flag that also resumes jobs that
a person paused (question 3). It does not (decided: no). A person who paused a job on purpose
expects it to stay paused, and `cue resume job:x` is one short command. The line of such a job
names it.

### Install

`install.sh` copies files with `cp`. It knows the job names, the gate of each job, and the skill
of each job in a `case` list (`contrib/dev-cue/install.sh:30-38`). A lifecycle can know all of
this itself: each job file names its `gate.file` and its `skill` (see `spec-draft.yaml:13,40`),
and the lifecycle names the jobs. So `cue install` reads the files and needs no list.

**The relation to `install.sh` (decided).** `cue install` is the way to install and upgrade the
files that the lifecycle names. `install.sh` stays for what a lifecycle does not name, and for
partial installs:

| | `install.sh` | `cue install lifecycle:<name>` |
|---|---|---|
| Lifecycle file, jobs, gates, skills | yes (a job at a time) | yes (all of them, all or none) |
| Report of what changed | no | yes |
| Rollback | no | yes |
| The clone of the repository | yes | no |
| `app-token.sh` | yes | no |
| `review` and `auto-merge` (outside the lifecycle) | yes | no |
| A partial install (`install.sh triage`) | yes | no |

The README of `contrib/dev-cue` says this in one paragraph, and names `cue install` first. The
comment at the top of `dev-cue.lifecycle.yaml` (lines 5-6) changes to name both. `install.sh`
changes in no other way. A test keeps the two in step (see "Tests").

**Command:** `cue install lifecycle:<name> [--from <dir>]`. The source directory is `--from`, or
the current directory. It must hold `<name>.lifecycle.yaml`. If it does not, the error is `no
lifecycle "dev" in <dir>. Known: dev-cue`, and `Known:` lists the `*.lifecycle.yaml` names of the
directory (`none` when it has none). From the repository root, the operator runs `cue install
lifecycle:dev-cue --from contrib/dev-cue`.

A name must be a plain file name: no `/`, no `..`, no leading `.`. The CLI refuses any other name
before it reads a file.

**The daemon check comes first.** The command calls `GET /lifecycles` before it reads the source.
With the daemon down, the call fails with today's error, and the command stops with no change.
A caller inside a run gets 403 here, so a run cannot install (see "Security").

**The plan.** New package `internal/lifecycleinstall` (a file install does not belong to the CLI
file, which is large). `Plan(src string, name string, dest Dest) (*Plan, error)` reads the source
and returns the list of changes. It writes nothing. `Dest` holds the jobs folder
(`paths.JobsDir()`) and a home for `~`.

1. Read the lifecycle with `job.LoadLifecycleFile` and `CheckJobFiles(src)`
   (`internal/job/lifecycle.go:71,131`). A problem stops the install, and the message is the
   message of `cue validate`.
2. Load each listed job with `job.LoadNamed(src, name)` (`lifecycle.go:329`), so that each job has
   its merged `cwd`, gate, and skill. A job that does not load stops the install.
3. Run `l.CheckHandovers(jobs)` (`lifecycle.go:147`). A handover problem stops the install: cue
   does not install a flow that it would refuse to draw.
4. Build the file list:
   - The lifecycle: `<src>/<name>.lifecycle.yaml` to `<jobs dir>/<name>.lifecycle.yaml`.
   - Each job: `<src>/<job>.yaml` to `<jobs dir>/<job>.yaml`.
   - Each gate (a job with `gate.file`): from `<src>/<gate.file>` to `gate.GateFile(j)`
     (`internal/gate/v2.go:233`), which is `<cwd>/<gate.file>`. The `gate.file` must be a relative
     path with no `..` after `filepath.Clean`. An absolute path or a `~/` path stops the install:
     cue will not write to a path that the source names outright.
   - The files that a gate imports with a relative path (`from "./lib.ts"`). The plan finds them
     with the pattern `from\s+["'](\.{1,2}/[^"']+)["']`, in the gate and in each file that it
     reaches, and ignores `./.cue/` (the kit, see below). Each one must exist in `<src>`, and its
     path must stay inside `<src>` after `Clean`. It goes to the same relative place beside the
     gate. A missing or escaping import stops the install. For dev-cue this finds `lib.ts`.
   - Each skill (a job with `skill`): the folder `<src>/skills/<skill>` to
     `<cwd>/.claude/skills/<skill>`, as `install.sh` does (`install.sh:47-50`). The skill name
     must be a plain name. A skill that two jobs use (the three council jobs use `dev-council`) is
     one entry.
5. For each entry, compare the bytes with the file at the destination: `new`, `same`, or
   `changed`. For a skill folder, compare the set of files and their bytes. A symlink or a file
   that is not regular in the source stops the install.

**The kit.** A gate needs `<gate dir>/.cue/` (`gateInit`, `internal/cli/gatecmd.go:57`). The
install calls `gateInit(gate, false)` for each gate directory, as `install.sh` does with `cue
gate init`. It runs **before** any write of step "The write". If it fails (for example, `was
changed by hand`), the install stops with nothing else changed. The kit files are cue's own and
`cue gate init` rewrites them, so the install does not roll them back.

**The write, all or none.** `Apply(plan)` skips each `same` entry: it leaves the file and its
modification time alone. This matters: the daemon reloads a job when its file time changes
(`internal/daemon/daemon.go:265`), so a rewrite of a `same` file would reload it for nothing.

For the entries that change:

1. Write each new file to a temporary name in its destination folder (`.cue-install-<random>`),
   and each new skill folder to a temporary name beside the skill. Create missing folders. If
   any write fails, delete the temporary files and stop. Nothing changed.
2. Read the old bytes of each `changed` file into memory (they are small), and move each old
   skill folder to `.<skill>.old-<random>`.
3. Rename each temporary name to its final name. A rename in one folder is atomic.
4. If a rename fails, undo in reverse order: restore the old bytes, move the old skill folders
   back, and delete the new files that did not exist before. Report the first failure.
5. After the last rename, delete the old skill folders.

The rename and the delete go through package variables (`renameFn`, `removeAllFn`) so a test can
make step 3 fail at a chosen entry.

**The output**, after the daemon check and the write:

```
install lifecycle:dev-cue · 1 lifecycle, 6 jobs, 5 gates, 4 skills
  lifecycle:dev-cue        new
  job:triage               same
  job:council-prd          changed
  ...
  gate:triage.gate.ts      same
  gate:lib.ts              changed
  skill:dev-council        changed
  ...
reloaded: 6 jobs, 1 lifecycle
```

The order is the lifecycle, the jobs in stage order, the gates in first-use order (imports after
their gate), then the skills. A gate line uses the path relative to the cwd. The UX sample
(`ux.md`, "`cue install` and `cue remove`") shows no gate lines. Gates are files that the
install writes, so the output lists them.

**The reload.** A new route `POST /reload` (behind `d.auth`) calls `d.reloadJobs()`
(`daemon.go:249`) now, and calls `d.poke()`. It returns `{"jobs": <loaded jobs>, "lifecycles":
<good lifecycles>}`. Without it, the daemon would reload at its next tick. The CLI then reads
`GET /lifecycles`. If the lifecycle is not good, or a listed job does not load, the CLI prints
`▲ lifecycle:<name> does not load: <reason>` and exits 1. The files stay: a person fixes the
cause. `reloaded: <n> jobs, 1 lifecycle` prints on success, where `n` is the number of jobs of
the lifecycle.

**New jobs start paused, and the install marks them.** A new job starts paused
(`EnsureJob`, `store.go:329`), with no marker. If the install left it so, `cue resume
lifecycle:dev-cue` would say `stays paused (paused by hand)` for each new job, and the operator
would resume six jobs one at a time. So `POST /reload` takes an optional body `{"lifecycle":
"<name>", "mark": ["triage", ...]}`. The CLI sends the jobs whose job file was `new`. After the
reload, for each such job whose row is paused with an empty marker, the daemon calls
`PauseFor(job, "lifecycle:<name>")`. The jobs stay paused. The operator starts them with one
command, and no job runs before that.

**The install does not run `cue validate`.** The CLI prints `Next: cue validate` as the last
line of a first install (when the lifecycle file was `new`), because the secret in `config.yaml`
may be missing (`cue validate` checks it with `config.CheckSource`, `cli.go:1239`).

### Remove

`cue remove lifecycle:<name>` and `cue rm lifecycle:<name>` call `cmdRemove` (`cli.go:1479`). It
reads `kind, name := ref(a, "job")` and, for `lifecycle`, calls a new `cmdRemoveLifecycle`. Any
other kind runs today's code.

1. `GET /lifecycles` and `findLifecycle` (`internal/cli/lifecycle.go:250`). An unknown name is the
   error `no lifecycle "dev". Known: dev-cue`. With the daemon down, the call fails with today's
   error and nothing changes.
2. For each job of `lc.Jobs`, `GET /jobs/<job>`. The `Sources` field (slice 2) lists the values
   whose `From` is `lifecycle`. These are the values that the job loses. A job that overrides a
   value loses nothing for it. A job with no `Sources` loses nothing. Secrets show by name.
3. Print the plan and ask to confirm, as `cmdRemove` does for a job: the user types the lifecycle
   name, or passes `--yes`. Without a terminal and without `--yes`, the error is `not removed: run
   it in a terminal to confirm, or pass --yes`.

```
Remove lifecycle:dev-cue?
  file    ~/.config/cue/jobs/dev-cue.lifecycle.yaml
  The jobs stay. Each job loses the shared values below, and fails to load if it has no
  value of its own.
  job:triage               vars repo, clone, branch · cwd · secrets CUE_DEV_TOKEN
  job:council-prd          vars repo, clone, branch · cwd · secrets CUE_DEV_TOKEN
  ...
Type the lifecycle name to confirm:
```

4. Delete `lc.File` with `os.Remove`. The file path comes from the daemon's own list, so the name
   in the ref is never used as a path. The CLI refuses a file outside `paths.JobsDir()`.
5. `POST /reload`, then print `Removed lifecycle:<name>: file deleted, <n> jobs stay.` Then print
   one line for each job that the daemon now reports as not loaded: `job:<name> does not load:
   <reason>`. Exit code 0: the removal worked.

The daemon needs no new removal code. Slice 1 already handles a lifecycle file that goes away:
`lifecycleStep` forces a reload of its jobs and clears the meta key (`lifecycle.go:98-120`). The
pause markers stay with the jobs. A job that the lifecycle paused stays paused, and a later `cue
resume job:x` resumes it.

### Errors

| Case | Output |
|---|---|
| Unknown name (all four commands) | `cue: no lifecycle "dev". Known: dev-cue` |
| A job fails inside a pause or resume | its line `failed: <error>`, the others keep their result, exit 1 |
| The daemon is down | today's error, nothing changed |
| A name with `/` or `..` | `cue: lifecycle name "<x>" must be a plain name` |
| `--all` with a ref | `cue: give lifecycle:<name>, job:<name>, or --all, not both` |

### Files

- `internal/store/store.go`: the column, `JobState.PausedBy`, `Job`, `SetPaused`, `PauseFor`.
- `internal/daemon/api.go`: `JobResult`, `LifecycleResult`, the three routes, the shared resume
  helper.
- `internal/daemon/lifecycle.go`: the unknown-name error text, `pauseLifecycle`,
  `resumeLifecycle`.
- `internal/lifecycleinstall/` (new): `Plan`, `Apply`, the import scan.
- `internal/cli/cli.go`: `cmdPause`, `cmdRemove`, `errReported`, the usage text.
- `internal/cli/lifecycle.go`: the printers for pause and resume, `cmdRemoveLifecycle`.
- `internal/cli/install.go` (new): `cmdInstall`. Register `install` in `Main` after the client is
  created (`cli.go:157`), so the daemon check runs first.
- `contrib/dev-cue/README.md` and the comment of `dev-cue.lifecycle.yaml`.

### `docs/design.md` and the other docs

- `docs/design.md`: in "### Lifecycles" (line 334), add a "Pause, resume, install, and remove"
  paragraph: the marker, the result words, `cue install` and its relation to `install.sh`, and
  `cue remove`. Add the three routes and `POST /reload` to the table in "Control API" (line 1309).
  Add `paused_by` where the `jobs` table is described.
- `README.md`: the lines for `cue pause`, `cue resume`, `cue install`, and `cue remove`.
- The usage text in `internal/cli/cli.go:36`: `cue pause|resume job:<name> | lifecycle:<name> |
  --all`, `cue install lifecycle:<name> [--from <dir>]`, and `cue remove lifecycle:<name>`.
- `AGENTS.md`: the layout row for `internal/lifecycleinstall`.

### Existing behavior that does not change

`cue pause job:x`, `cue resume job:x`, `--all`, and `--over-budget` for one job print and do what
they do today. The single resume now clears the marker, and its helper is shared, so a test
compares its effect with the old code. `Runnable()` is not changed. A job that no lifecycle lists
is not touched by any new command.

## Security

The guard, the policy, and the secrets do not change. The change adds three things that act on
files and on job state, so each one needs a limit:

- **A run cannot call them.** The new daemon routes sit behind `d.auth` (`api.go:271`): a caller
  inside a run gets 403. `cue install` and `cue remove` call `GET /lifecycles` before they touch
  a file, so a caller inside a run stops there. The guard allows `cue report` only
  (`internal/guard/bash.go:49`); another `cue` command needs a `policy.commands` entry.
- **`install` writes where the job says.** It copies a gate to `<cwd>/<gate.file>` and a skill to
  `<cwd>/.claude/skills/<skill>`. A gate runs with the secrets in its `gate.env`, and a skill
  steers a run. The source folder is the operator's own choice (`--from`), as the `cp` in
  `install.sh` is. The install adds three limits so that a source cannot write elsewhere: a
  relative `gate.file` with no `..`, imports and skills that stay inside the source, and no
  symlink in the source tree.
- **`remove` deletes one file.** The path is the file that the daemon lists, inside the jobs
  folder.
- **The marker never grants anything.** `paused_by` only decides what `cue resume lifecycle:`
  touches.

What is still refused, and the test that shows it. Attack inputs for
`internal/guard/attacks_test.go` (a job with a default policy, `CueBin` set):

1. The command `cue install lifecycle:dev-cue --from /tmp/evil`. Expected: denied, as any `cue`
   command except `cue report`.
2. The command `cue pause lifecycle:dev-cue` and `cue remove lifecycle:dev-cue --yes`. Expected:
   denied.

Attack inputs for `internal/lifecycleinstall/install_test.go` and `internal/daemon/api_test.go`:

3. A source job with `gate.file: ../../.ssh/x.gate.ts`, and one with `gate.file: /etc/x.gate.ts`.
   Expected: the install stops, and no file is written.
4. A gate that imports `../../secret.ts`, and one that imports a file that does not exist.
   Expected: the install stops, and no file is written.
5. A job with `skill: ../evil`, and a skill folder that holds a symlink to `/etc/passwd`.
   Expected: the install stops, and no file is written.
6. A ref `lifecycle:../jobs/triage` for `install`, `remove`, `pause`, and `resume`. Expected:
   the name is refused (CLI), or is unknown (daemon route), and no file is deleted or written.
7. `POST /lifecycles/dev-cue/pause`, `POST /lifecycles/dev-cue/resume`, and `POST /reload` from a
   caller inside a run (the `callerInRun` case, `api_test.go`). Expected: 403.
8. A job paused by hand, and `cue resume lifecycle:dev-cue --over-budget`. Expected: the job stays
   paused, and its budget hold is not cleared (step 3 of the resume runs before step 4).
9. A source lifecycle with a handover problem or a broken job. Expected: the install stops and
   writes nothing.

## Tests

`internal/store/store_test.go`:

- A database that lacks `paused_by` gets the column (the test of `addColumns`), and its paused
  jobs have the marker `''`.
- `PauseFor` sets `paused` and the marker. `SetPaused(false)` and `SetPaused(true)` clear it.
  `Job()` returns `PausedBy`.

`internal/daemon/lifecycle_test.go` (extend `lcFixture`):

- Pause: each job gets `paused` and the marker. A second call gives `already_paused` for each, and
  the marker stays. A job paused by hand keeps an empty marker.
- Pause with a run in progress: `Running` has the run ID, and the run is not canceled.
- Resume: only the jobs with the marker resume. A job paused by hand gives `stays_paused` with
  `paused_by` `hand`. A job with another marker gives `stays_paused` with that marker.
- Resume resets the next check as the single resume does, and an ordinary `cue resume job:x`
  still does it (one helper, one test for both).
- A budget hold: `held`, the pause is cleared, and the job is not runnable. With `over_budget=1`,
  the hold clears and the result is `resumed`. A failure hold stays with `over_budget=1`.
- A job paused by hand with a budget hold and `over_budget=1`: nothing changes (attack input 8).
- A job that is not loaded: `failed` on resume, and the other jobs keep their result. A pause of
  a listed job that has no row creates the row (`EnsureJob`).
- The order of `Jobs` is the stage order. A broken lifecycle pauses and resumes its listed jobs.
- The marker survives a restart: close and reopen the store, and then resume.
- `POST /reload` runs `reloadJobs`, and with `mark` it sets the marker on the paused new jobs and
  on no other job.
- An unknown name: 404 with the text of "Errors". `Known: none` when no lifecycle exists.
- A job outside the lifecycle is never changed.

`internal/daemon/api_test.go`: the `callerInRun` table gains the three routes (attack input 7).

`internal/cli/jobs_test.go` (or a new `lifecycle_cmd_test.go`), with golden files in
`internal/cli/testdata/` and the `golden` helper from `golden_test.go`:

- The `pause` output, the `resume` output (with `held` and `stays paused`), the failure output
  with `retry with:`, the all-already-paused output, and `--json`. Fixed `LifecycleResult` values,
  no clock.
- The exit code is 1 for a failed job, and 0 otherwise.
- The unknown-name error. `--all` with a ref. The output of `pause job:x` is `paused`, as today.
- The daemon-down error for `pause`, `resume`, `install`, and `remove`, and no file written for
  the last two.
- `remove`: the plan text with the lost values and an override that loses nothing; `--yes`; the
  refusal without a terminal; the file is deleted and the jobs stay; the lines for jobs that no
  longer load.

`internal/lifecycleinstall/install_test.go` (table-driven, with a temporary source, jobs folder,
and cwd):

- A first install: every entry is `new`. A second run: every entry is `same`, and no file's
  modification time changes.
- A changed job, a changed gate, an added file in a skill, and a removed file in a skill: each
  is `changed`, and the skill folder equals the source afterward (no stale file).
- All or none: make the third rename fail with `renameFn`. The jobs folder, the gate folder, and
  the skills folder equal their state before the install, including the old skill folder.
- A write fails at step 1: nothing changed, and no temporary file stays.
- A gate that imports a file in a second level (`lib.ts` imports `util.ts`): both copy. A cycle of
  imports ends.
- Attack inputs 3, 4, 5, and 9.
- The `kit` runs before the first write: a kit that was changed by hand stops the install.
- Parity with `install.sh`: run `sh contrib/dev-cue/install.sh` with `HOME` and `CUE_CONFIG` in a
  temporary folder, a stub `CUE` that exits 0, and `$HOME/.local/share/cue-dev/cue/.git` made
  beforehand (so that it does not clone). Run `Apply` on the same source in another folder. The
  jobs folder, the gate files, and the skill folders of the lifecycle are equal in both.

`internal/guard/attacks_test.go`: attack inputs 1 and 2.

`internal/cli/lifecycle_cmd_test.go`: attack input 6 (the name check).

`test/e2e.sh`, with `QUICK=1`: install the sample lifecycle from a folder, see `reloaded`, run
`cue pause lifecycle:x` and check the totals line, run `cue resume lifecycle:x`, then `cue remove
lifecycle:x --yes` and check that the jobs stay.

Every command in `AGENTS.md` "Build and test" must pass: `test/ci.sh`, and `go vet` for both
platforms. The TUI tests (`internal/tui`) pass without a change.

## Open questions

1. **Where does `cue install` read its files?** There is no embedded copy of `contrib/dev-cue` in
   the binary, and this spec adds none. The operator gives the folder with `--from`, or runs
   the command inside it. Suggest: keep `--from`. An embedded copy would tie the contrib files
   to the binary version, and every contrib change would need a new build.
2. **Does the install mark new jobs with the lifecycle pause?** The spec says yes: the jobs
   stay paused, and one `cue resume lifecycle:dev-cue` starts them. The other choice leaves a
   new job as a pause by hand, and the operator resumes each job. Suggest: mark them. It adds one
   optional field to `POST /reload`, and no job runs before the operator resumes.
3. **Support files and first-time setup stay in `install.sh`.** The install copies the files that
   the gates import, but not `app-token.sh` (the config names it) or the clone (a one-time
   step). Suggest: keep it so. A lifecycle file has no key for extra files, and slice 1 closed
   its keys on purpose. Adding a key is a decision for CUE-15.
4. **`cue install` needs a running daemon.** It calls `GET /lifecycles` first, so that a run
   cannot install and so that the output can say `reloaded`. A first install on a machine
   with no daemon must use `install.sh`. Suggest: accept this. The daemon is part of every cue
   install, and `cue daemon install` sets it up.
