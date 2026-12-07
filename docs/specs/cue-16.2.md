# CUE-16.2: Show a lifecycle in cue jobs and cue show

This spec is slice 2 of CUE-16. Slice 1 (`docs/specs/cue-16.md`) landed: the loader gives each
job its `Lifecycle` and `Origin` (`internal/job/job.go:50-55`), and `internal/job/lifecycle.go`
holds the file type, the checks, and the merge. This slice shows that data in the CLI. It
follows the approved UX document (`docs/specs/cue-16/ux.md`, "Terminal").

## Problem

An operator who declares a lifecycle cannot see it. `cue jobs` prints one flat table
(`writeJobs`, `internal/cli/cli.go:364`) with no order and no link between jobs. `cue show
job:x` does not say that a job gets `repo`, `clone`, or `cwd` from a lifecycle, or that the job
hides a shared value (`internal/cli/cli.go:659-690`). The daemon holds the facts: the loaded
lifecycles, `Job.Origin`, and the handover problems (`Daemon.LifecycleProblems`,
`internal/daemon/lifecycle.go:156`). It exposes none of them. `JobView`
(`internal/daemon/api.go:60`) has no lifecycle field, and no endpoint lists lifecycles.

## Goal

When this slice is done:

1. `cue jobs` prints one table for each lifecycle, then the jobs outside any lifecycle as a
   second table. The lifecycle table has a heading line, the stage number in the JOB cell, and
   a `NEXT` column.
2. With no lifecycle file, `cue jobs`, `cue jobs --wide`, and `cue jobs --json` print the same
   bytes as before this slice.
3. `cue jobs --json` adds `lifecycle` and `stage` to each job of a lifecycle. A job outside a
   lifecycle has neither field.
4. `cue show job:<name>` of a lifecycle job prints the lifecycle line and each `vars`,
   `secrets`, and `cwd` value with its source. An override says what it hides. Secrets show
   names only.
5. `cue show lifecycle:<name>` prints the stages, the handovers, and the shared values.
6. A lifecycle with a handover failure prints `▲ lifecycle` with the reason and no `NEXT`. A
   broken lifecycle file prints one line that says how many jobs it holds.
7. The daemon serves the data: new fields on `JobView` and a new `GET /lifecycles`.

## Not in scope

- `cue pause`, `cue resume`, `cue install`, and `cue remove` for a lifecycle: slice 3.
- The TUI heading row, keys, and detail block: slice 4. The TUI reads `JobView`, so it must
  still build and pass its tests. It does not show the new fields.
- A `WAITING` column and a count of items that wait for a merge (UX question 2). `QUEUED`
  keeps today's meaning.
- Any change to the loader, the merge rule, the checks, or the `lifecycle` condition. This
  slice reads them.
- Any change to the guard, the policy, or secrets.

## Design

### The daemon keeps the loaded lifecycles

`lifecycleStep` (`internal/daemon/lifecycle.go:60`) reads `lcs.OK` and drops it. Add a field
`lifecycles map[string]*job.Lifecycle` to `Daemon` (beside `lifecycleErrs`,
`internal/daemon/daemon.go:42-49`). `lifecycleStep` sets it to `lcs.OK` under `d.mu`, in the
block that already sets `lifecycleErrs`. Add `Daemon.Lifecycle(name) (*job.Lifecycle, bool)`,
which follows `Daemon.Job`.

One helper gives the lifecycle and the stage number of a job:

```go
// lifecycleOf returns the lifecycle that lists a job and its 1-based stage, or "" and 0.
// A broken lifecycle lists its jobs (lifecycleListed) but gives no stage.
func (d *Daemon) lifecycleOf(job string) (name string, stage int)
```

It scans `d.lifecycles` first (stage = the position in `Stages`, plus 1). If no good lifecycle
lists the job, it scans `d.lifecycleListed` for a broken one and returns stage 0. A job is in
at most one lifecycle (slice 1, rule 3), so the scan has one answer. The jobs list is short,
so a scan is fine.

### `JobView`

Add to `JobView` (`internal/daemon/api.go:60`):

```go
Lifecycle string `json:"lifecycle,omitempty"`
Stage     int    `json:"stage,omitempty"`
// Sources is set only by GET /jobs/{job}, never by GET /jobs.
Sources *Sources `json:"sources,omitempty"`
```

`jobView` (`api.go:92`) sets `Lifecycle` and `Stage` from `lifecycleOf`. A job outside any
lifecycle gets the zero values, and `omitempty` leaves both out of `--json`. A stage is never 0
for a good lifecycle, so `omitempty` does not hide a real stage. A job of a broken lifecycle
has `lifecycle` and no `stage`.

`Sources` carries the values of one job with their origin. The `GET /jobs/{job}` handler
(`api.go:308`) fills it. `GET /jobs` does not, so `cue jobs --json` gets only `lifecycle` and
`stage`.

```go
type Sources struct {
    Vars    []Source `json:"vars,omitempty"`
    Secrets []Source `json:"secrets,omitempty"`
    Cwd     *Source  `json:"cwd,omitempty"`
}
// Source is one value of a job and where it came from.
type Source struct {
    Name  string `json:"name"`
    Value string `json:"value,omitempty"` // empty for a secret
    From  string `json:"from"`            // "lifecycle" or "job"
    Hides string `json:"hides,omitempty"` // the shared value that a job value hides
}
```

`Sources` is nil unless the job is loaded and `Job.Origin` is not empty. It reads the loaded
job: `j.Vars` for the values, and `j.Origin` for the keys `vars.<key>`, `cwd`, and
`gate.env.<name>`, and the hidden values `hides.vars.<key>` and `hides.cwd` that
`Job.merge` writes (`internal/job/lifecycle.go:372-415`). Vars sort by name. `Value` of a
secret is never set: the type has the name only, and the code reads `gate.env` names, not
`config.yaml`.

### `GET /lifecycles`

New route in `routes` (`api.go:289`), after `GET /jobs/{job}`:

```go
type LifecycleView struct {
    Name        string   `json:"name"`
    File        string   `json:"file"`
    Description string   `json:"description,omitempty"`
    // Error is the load failure of a broken lifecycle. A broken lifecycle has Jobs and no
    // Stages and no shared values.
    Error    string            `json:"error,omitempty"`
    Problems []string          `json:"problems,omitempty"` // handover failures
    Jobs     []string          `json:"jobs"`               // in stage order
    Vars     map[string]string `json:"vars,omitempty"`
    Cwd      string            `json:"cwd,omitempty"`
    Secrets  []string          `json:"secrets,omitempty"` // names only
    Stages   []StageView       `json:"stages,omitempty"`
}
type StageView struct {
    Job     string   `json:"job"`
    Stage   int      `json:"stage"`
    Approve string   `json:"approve,omitempty"`
    Then    []string `json:"then,omitempty"`
}
```

The list holds the good lifecycles, then the broken ones, sorted by name. For a lifecycle with
`Problems`, the handler leaves `Approve` and `Then` empty in every stage. The daemon never
sends a flow that it knows is wrong (slice 1: "A wrong flow is never drawn as true"). For a
broken lifecycle, `Jobs` is `lifecycleListed[name]` (the last good list, from the meta table,
`internal/daemon/lifecycle.go:17`), and `Error` is `lifecycleErrs[name]`. The route needs no
write and no new store call. It sits behind the same `d.auth` wrapper as every route
(`api.go:179`), so a caller inside a run is refused.

### `cue jobs`

`cmdJobs` (`internal/cli/cli.go:344`) gets the lifecycles with `c.Get("/lifecycles", &lcs)`
after it gets the jobs. If the daemon answers 404 (an older daemon after an upgrade, before a
restart), the CLI prints today's table. Any other error is an error of `cue jobs`.

`--json` prints the job array as today. The new fields come from `JobView`. `cue jobs --json`
does not print the lifecycles.

For the plain output, `writeJobs(dst, jobs, wide)` keeps its signature and its bytes. A new
`writeJobsGrouped(dst, jobs, lcs, wide)` does the work, and `cmdJobs` calls it. When `lcs` is
empty **or** no job has a `Lifecycle`, it calls `writeJobs` and nothing else. This is what
keeps the bytes the same.

Otherwise it prints, for each lifecycle in `lcs` order, then the outside jobs:

```
LIFECYCLE dev-cue · 6 jobs · 1 hold · 1 paused · 3 queued · $6.05 today
JOB                    TRIGGER              GATE  MODE     STATE    RUNNING    QUEUED  TODAY    NEXT
1 triage               every 30m + webhook  kit   auto·0↗  active   —          2       $0.12/5  merge → council-prd +2
...
6 build                every 30m + webhook  kit   auto·0↗  ▲budget  —          —       $5.02/5  review → —

JOB     TRIGGER   GATE  MODE     STATE   RUNNING  QUEUED  TODAY
backup  every 1h  none  read·0↗  active  —        —       $0.00/5
```

(This is the UX document's sample, "`cue jobs`".) The rules:

- **One tabwriter for each table.** A table has its own widths, as the UX document says. The
  tabwriter settings are those of `writeJobs` (`tabwriter.NewWriter(dst, 2, 4, 2, ' ', 0)`).
  A blank line separates tables.
- **Heading line.** `LIFECYCLE <name> · <n> jobs`, then each of these parts when its count is
  above 0, in this order: `<n> hold` (jobs with at least one hold), `<n> paused`, `<n> queued`
  (the sum of `Queued`). It ends with `$<sum of CostToday> today`. The parts join with ` · `.
- **JOB cell.** `<stage> <name>`, such as `3 council-ux`. Rows sort by stage. The outside
  table keeps the plain name.
- **`NEXT` cell.** `<approve> → <first target>`, and ` +<n>` when there are more targets. With
  no target the cell is `<approve> → —`. A job whose lifecycle has `Problems` has no `NEXT`
  cell (see below). `NEXT` comes after `TODAY`. With `--wide`, `DESCRIPTION` stays last, after
  `NEXT`. The outside table has no `NEXT` and no change to its columns.
- **Handover failure.** For a lifecycle with `Problems`, the table has no `NEXT` column. A line
  `▲ lifecycle: <problem>` for each problem follows the heading line, before the column
  header. The jobs still print with their stage numbers, because the stage order is valid.
- **Broken lifecycle file.** A line replaces the table:
  `lifecycle <file name>: <error>; <n> jobs held (△lifecycle)`. The held jobs print in the
  outside table, in their order, because their stage is unknown. `n` is `len(Jobs)`. (UX,
  "Errors", last block.) The error is one line, as `cmdValidate` prints it.
- **Order.** Good lifecycles sort by name, then the broken lines, then the outside table. The
  outside table is omitted when it would be empty.
- A job that the daemon could not load (`Loaded` false) prints as today: STATE `invalid`.

### `cue show job:<name>`

`cmdShow` (`cli.go:659`) prints the new lines only when `v.Lifecycle != ""`. A job outside a
lifecycle prints exactly today's lines. The new lines follow the `trigger` line, in the layout
of the UX document ("`cue show`"):

```
lifecycle dev-cue · stage 3 of 6 · merge → spec-draft
items    map[done:4 waiting:1]
vars
  repo       victorfrederiknielsen/cue   from lifecycle:dev-cue
  stage      ux                          from job
secrets  github-hook                     from lifecycle:dev-cue
cwd      ~/.local/share/cue-dev          from lifecycle:dev-cue
policy   own; a lifecycle never shares policy
```

- The lifecycle line needs the lifecycle: `cmdShow` calls `GET /lifecycles` and finds the
  entry by name. The stage count is `len(Jobs)`. With `Problems` or `Error`, the line ends with
  `▲ lifecycle: <reason>` and has no `merge → …` part. With no stage (broken file), it reads
  `lifecycle dev-cue · broken: <error>`.
- Each value line is `<name>  <value>  from lifecycle:<name>` or `from job`. An override reads
  `branch  dev  from job (hides lifecycle:dev-cue: main)`. The columns align by padding to the
  longest name and value in the block.
- `secrets` prints names only, as `secrets  a, b`, each with its source. Where sources differ,
  it prints one line per name, like `vars`. A job with no `gate.env` prints no `secrets` line.
- A job with no `cwd` prints no `cwd` line.
- The last line `policy   own; a lifecycle never shares policy` always prints for a lifecycle
  job. It repeats the UX sample.
- `--json` prints `{"job": v, "checks": checks}` as today. `v` now holds `lifecycle`, `stage`,
  and `sources`.

### `cue show lifecycle:<name>`

`cmdShow` gets a case `lifecycle` (the `ref` function already knows the kind,
`cli.go:244`). It gets `GET /lifecycles` and finds the name. An unknown name returns the error
`no lifecycle "x". Known: a, b` (or `Known: none`), which the CLI prints as `cue: <message>`.

```
lifecycle:dev-cue  6 jobs · 7 handovers
about    One task from Idea to Done
file     ~/.config/cue/jobs/dev-cue.lifecycle.yaml
stages
  1 triage               merge   → council-prd, council-ux, council-engineering
  2 council-prd          merge   → spec-draft
  ...
  6 build                review  → —
vars
  repo    victorfrederiknielsen/cue
secrets  github-hook
cwd      ~/.local/share/cue-dev
```

With `Problems`, `stages` lists the job names only, and `▲ lifecycle: <problem>` lines follow
the title. With `Error`, it prints `▲ lifecycle: <error>` and `jobs  a, b, c` (the held jobs).
`--json` prints the `LifecycleView`.

### Files

- `internal/daemon/lifecycle.go`: the `lifecycles` field, `Lifecycle`, `lifecycleOf`, and a
  `lifecycleViews()` that builds the list.
- `internal/daemon/api.go`: the `JobView` fields, `Sources`, `Source`, `LifecycleView`,
  `StageView`, the route, and the `Sources` fill in `GET /jobs/{job}`.
- `internal/cli/cli.go`: `cmdJobs`, `cmdShow`. New `internal/cli/lifecycle.go` content (the file
  exists, `internal/cli/lifecycle.go:13`): `writeJobsGrouped`, `nextCell`, `headingLine`, and
  the show printers.
- `docs/design.md`: add a "Display" paragraph to "### Lifecycles" (the section slice 1 adds
  after "### Job"). It states the table rules, the `lifecycle` and `stage` JSON fields, the
  `Sources` rule, and `GET /lifecycles`.
- `README.md`: one line under `cue jobs` and `cue show` for the lifecycle output.

## Security

No change. This slice adds read-only output. It does not change the guard
(`internal/guard`), a policy, `gate.env`, or the loader that holds the merge rule.

Two facts the build must keep, and a test pins each:

- A secret shows by name only. `Source.Value` stays empty for a secret, and the secret store is
  not read. Test: a lifecycle with `secrets: [S]` and a stored value `hunter2` for `S`. Neither
  `cue show job:a`, `cue show lifecycle:x`, nor either `--json` output contains `hunter2`.
- `GET /lifecycles` and the new `GET /jobs/{job}` data sit behind `d.auth`. A caller inside a
  run gets 403, as for every route. Test: the table in `internal/daemon/api_test.go` that
  covers `callerInRun` gains `GET /lifecycles`.

No new input goes to `internal/guard/attacks_test.go`. The route takes no argument, and the
name in `cue show lifecycle:<name>` is matched against the list, never used as a path.

## Tests

Golden files live in `internal/cli/testdata/jobs/<case>.golden`. A helper `golden(t, name,
got)` in `internal/cli/golden_test.go` compares the bytes, and rewrites the file when the test
runs with `-update`. The repo has no golden helper today, so this slice adds the smallest one.
All input is built from fixed `JobView` and `LifecycleView` values, with no clock.

`internal/cli/jobs_test.go` (extend, and keep `TestJobsWide`):

- **No lifecycle file.** `writeJobsGrouped` with empty `lcs` and jobs with no `Lifecycle`:
  bytes equal the output of `writeJobs`, for narrow, and `--wide`. Also a golden file captured
  from `writeJobs` before the change, so the check does not compare the code with itself.
- **With a lifecycle.** Golden files for narrow, `--wide`, and `--json`, built from the UX
  sample: a lifecycle of six jobs with a hold, a pause, and queued items, and `backup` outside.
  `--wide` has `DESCRIPTION` last, after `NEXT`.
- `--json` of a lifecycle job has `lifecycle` and `stage`. `--json` of an outside job has
  neither key (decode into `map[string]any` and check the keys).
- A handover failure: no `NEXT` column, a `▲ lifecycle:` line for each problem.
- A broken lifecycle: the one line, and the held jobs in the outside table.
- Several targets (`+2`), no target (`→ —`), and a heading with zero counts (the zero parts
  drop out).
- `cue show job:`: golden files for a lifecycle job with shared values, one with an override
  (`hides`), one with a job `gate.env` secret next to a shared one, and one outside a
  lifecycle (bytes as today).
- `cue show lifecycle:`: golden files for a good one, a handover failure, a broken one, and
  the unknown-name error.

`internal/daemon/lifecycle_test.go` (extend the `lcFixture` file):

- `lifecycleOf` gives stage numbers by `stages` order, 0 for a broken lifecycle, and `""` for
  a job outside.
- `GET /lifecycles` lists good and broken lifecycles. A fixed file moves a lifecycle from the
  broken part of the list to the good part. A handover failure leaves `Approve` and `Then`
  empty and sets `Problems`.
- `GET /jobs` has `lifecycle` and `stage` and no `sources`. `GET /jobs/{job}` has `sources`,
  with `from` and `hides` set as `Job.Origin` says. A job outside has none of these.
- A restart with a broken file: `GET /lifecycles` lists the lifecycle with the jobs from the
  meta list (slice 1 attack input 9).

`internal/daemon/api_test.go`: the `callerInRun` case for `GET /lifecycles`.

`test/e2e.sh` (the `QUICK=1` lifecycle case that slice 1 adds): after the lifecycle loads, run
`cue jobs` and check the heading line and a stage number. Break the file and check the one line.

Every command in `AGENTS.md` "Build and test" must pass: `test/ci.sh`, and `go vet` for both
platforms. The TUI tests (`internal/tui`) must pass without a change.

## Open questions

1. **A handover failure drops the whole `NEXT` column of its table.** The task says "no
   `NEXT`". Another reading keeps the column and prints `—` in each cell. Suggest: drop the
   column, so that the table cannot look like a flow with no handovers.
2. **The heading line drops a part that is 0.** The UX sample has no zero case. Suggest: drop
   the part, so that a calm lifecycle reads `LIFECYCLE dev-cue · 6 jobs · $0.00 today`.
3. **A broken lifecycle prints its jobs in the outside table.** The stage is unknown, so the
   daemon cannot give an order. Suggest: accept this. The one line above the tables names the
   cause, and the jobs show `△lifecycle` in STATE.
4. **`cue jobs` against an older daemon.** The CLI prints today's table on a 404 from
   `/lifecycles`. Suggest: accept this, because the CLI and the daemon are one binary and the
   gap lasts until the daemon restarts.
5. **Golden helper.** The repo has none. Suggest: add the 20-line helper in
   `internal/cli/golden_test.go` and use it for this slice only. Slice 4 may reuse it.
