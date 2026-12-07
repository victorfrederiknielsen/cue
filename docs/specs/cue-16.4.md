# CUE-16.4: Show a lifecycle in the TUI Jobs tab

This spec is slice 4 of CUE-16, the last slice. Slices 1 to 3 landed on main. The loader
gives each job its `Lifecycle` (`docs/specs/cue-16.md`). The API serves the lifecycles and
the stage of each job (`docs/specs/cue-16.2.md`: `GET /lifecycles`, `JobView.Lifecycle`,
`JobView.Stage`, `JobView.Sources`). The daemon pauses and resumes a whole lifecycle
(`docs/specs/cue-16.3.md`: `POST /lifecycles/{name}/pause` and `/resume`). This slice shows
all of it in the TUI. It follows the approved UX document, `docs/specs/cue-16/ux.md`,
screens 2 to 6.

## Problem

An operator who declares a lifecycle sees it in `cue jobs` but not in the TUI. The Jobs tab
(`viewJobs`, `internal/tui/view.go:881`) is one flat list of jobs in name order. It shows no
order and no link between jobs. To pause the six jobs of `dev-cue`, the operator presses `p`
six times. No TUI code reads the lifecycle fields: `grep -i lifecycle internal/tui` finds
nothing.

The list also cannot hold a second kind of row. The Jobs tab picks its row by an index into
`m.data.jobs`: `listLen` (`internal/tui/tui.go:505`), `selJob` (`tui.go:552`), the render loop
(`view.go:925`), and the key bar (`view.go:197`). A heading row has no job, so each of these
needs a row model.

## Goal

When this slice is done:

1. With a lifecycle, the Jobs tab shows one heading row for each lifecycle. Its jobs follow in
   stage order, and the jobs outside any lifecycle come last.
2. The heading glyph is the worst glyph of its jobs. TRIGGER shows the job count. STATE counts
   the exceptions.
3. Selecting a heading shows the flow in one line and the jobs that need the operator.
   Selecting a job of a lifecycle shows its handover and the source of its shared values.
4. `p` and `u` on a heading pause and resume the whole lifecycle through the slice 3
   endpoint. The key bar labels them `lifecycle`. The flash line says how many jobs changed.
5. A broken lifecycle file shows `lifecycle` in the STATE of the heading and of each held job.
   The detail block shows the file and the line.
6. With no lifecycle, the Jobs tab prints the same frame as before this slice, at 80x24 and
   at 100x30. A golden test shows it.
7. `test/jobs-fixture.sh` starts a daemon with the `dev-cue` lifecycle, so that a person can
   see the real screens.

## Not in scope

- The graph. A heading has no `⏎`. The UX document keeps the graph for a later task.
- A new key, glyph, or colour. The heading uses the glyphs, colours, and words that the Jobs
  tab uses today.
- A fold of a heading, and a filter on the Jobs tab. The list is flat, as the UX document says.
  The Jobs tab has no filter today.
- A `WAITING` count and `waits for merge` in STATE (UX question 2). `Counts` and `Queued` keep
  their meaning.
- A change to the daemon, the API, the CLI, the loader, the guard, the policy, or secrets.
  The TUI only reads `GET /jobs`, `GET /jobs/{job}`, and `GET /lifecycles`, and posts to the
  two slice 3 routes.
- The inbox row of kind `lifecycle` (`internal/daemon/lifecycle.go:409`). See open question 3.
- The job screen (`scJob`) and the Runs tab. They do not change.

## Design

### Data

`dataMsg` (`internal/tui/tui.go:146`) gains three fields:

```go
lifecycles []daemon.LifecycleView // GET /lifecycles
sources    *daemon.Sources        // GET /jobs/{job} of the selected job
sourcesOf  string                 // the job that sources belongs to
```

`load` (`tui.go:273`) adds `c.Get("/lifecycles", &d.lifecycles)` beside `c.Get("/jobs",
&d.jobs)`. `load` already ignores the error of these calls. A 404 from an older daemon leaves
the list empty, and the tab draws as today. For `scJobs`, `load` also reads `/jobs/<name>`
for the selected job when that job has a `Lifecycle`, and sets `sources` and `sourcesOf`.
Only `GET /jobs/{job}` fills `Sources` (slice 2), so the list call cannot give it.

`load` takes that name from the selected row, not from `m.job`. On a heading it is empty and
`load` makes no call. `m.job` keeps its other uses. The key handler for `j`/`k` (`tui.go:729`)
sets `m.job` only when the new row is a job, and the first-load rule (`tui.go:376`) stays.

### The row model

New file `internal/tui/jobrows.go`:

```go
// jobRow is one row of the Jobs tab: a lifecycle heading or a job.
type jobRow struct {
    head  *daemon.LifecycleView // set on a heading
    group []jobView             // the jobs of a heading, in stage order
    job   *jobView              // set on a job row
    stage int                   // the stage of a job under a heading, or 0
    of    int                   // the jobs of its lifecycle, for "stage 3 of 6"
    under bool                  // the job sits under a heading
}

// jobRows returns the rows of the Jobs tab, in the order that the tab draws them.
func (m model) jobRows() []jobRow
```

`jobRows` builds the rows from `m.data.lifecycles` and `m.data.jobs`:

1. For each lifecycle in API order (the good ones by name, then the broken ones; slice 2),
   add a heading row. Then add its jobs in the order of `LifecycleView.Jobs`. A job counts as
   a member when it is in `m.data.jobs` and its `Lifecycle` equals the lifecycle name. The
   stage comes from `JobView.Stage`, and `of` is the member count.
2. Then add each job that is not a member of any listed lifecycle, in the order of
   `m.data.jobs`. This includes a job whose `Lifecycle` names a lifecycle that the list does
   not hold. The two GET calls are not one snapshot, so this can happen for one frame. Such a
   job draws as an outside job.
3. A lifecycle with no member in `m.data.jobs` still gets a heading. A broken file with no
   saved job list needs it to show its error.

With no lifecycle, `jobRows` returns one `job` row for each job in `m.data.jobs`, in the same
order. The rest of the tab then draws as today.

The users of the job index change as follows:

| Place | Today | After |
|---|---|---|
| `listLen`, `tui.go:505` | `len(m.data.jobs)` | `len(m.jobRows())` |
| `selJob`, `tui.go:552` | `m.data.jobs[c]` | the job of row `c`; `false` on a heading |
| `selRef`, `tui.go:594` | `job:<name>` | on a heading, `lifecycle:<name>` |
| `viewJobs`, `view.go:925` | `range m.data.jobs` | `range m.jobRows()` |
| `keys`, `view.go:197` | `selJob` | a new `selRow`, see below |
| `hint`, `view.go:468` | `selJob` | on a heading, an empty tooltip |
| Enter, `tui.go:838` | opens the job | on a heading, the note `nothing to open` |

A new `selRow() (jobRow, bool)` returns the selected row. `selJob` returns false on a heading.
So each key that needs a job (`n`, `c`, `e`, `g`, `D`, `h`) already says `select a job first`
through `needJob` (`tui.go:867`). On a heading the note reads `a lifecycle row takes only p and
u`. Build checks every other caller of `selJob` and `selRef` in `internal/tui`: each stays
correct, because a heading gives no job and no job ref.

`jobRows` runs on each key press and each render. The job list is short, so it builds the rows
again each time and keeps no cache. The cursor stays an index, as today (question 2).

### The list

`viewJobs` (`view.go:881`) keeps its column rules and draws the rows of `jobRows`.

- **Name column.** A job under a heading has two spaces before its name. The heading and the
  outside jobs have none. `nameW` takes the widest name with its indent, and the cap of 24
  stays. The glyph column stays two characters. Screen 2 shows the result.
- **Heading cells.** JOB: the lifecycle name. TRIGGER: `<n> jobs`, or `1 job`. STATE: see
  "The heading STATE". `trigW` and `stateW` count the heading text as well.
- **Heading cost.** When the TODAY column shows, the heading shows the sum of `CostToday` of
  its jobs as `$6.05`, with no `of`. LAST RUN is empty for a heading (screen 5).
- **Dim.** A heading row is dim only when its glyph is `⏸`. Job rows follow today's rule
  (`view.go:938`).
- **Columns drop out whole**, by today's rule: LAST RUN, then TODAY, then TRIGGER. Nothing in
  a heading adds a column.

### The heading glyph

The glyph is the first match, in this order, over the jobs of the heading:

1. `✗` when a job did not load. This is today's glyph for it (`jobGlyph`, `view.go:778`).
2. `▲` when a job has a hold or a condition, or when the lifecycle has `Error` or `Problems`.
3. `⏸` when every job is paused.
4. `?` when a job has a waiting item.
5. The spinner when a job runs.
6. `●`.

Rules 2 to 6 are the order that the UX document names. Rule 1 is mine, so that a job that
cannot load is not hidden by a calm heading. A heading with no job and no `Error` gets `●`.
The code reuses `jobGlyph` for each job and compares the glyphs, so that the two cannot
differ.

### The heading STATE

STATE is a list of counts that the cell joins with ` · `. Each count is `<n> <word>`, where `n`
is the number of jobs. The words come from `jobState` (`view.go:795`), in this order:

1. `invalid`: jobs that did not load.
2. `hold`: jobs with at least one hold.
3. One count for each other condition name, sorted. `lifecycle` is one of them.
4. `paused`: jobs that are paused. A job with a hold and a pause counts in both.

So screen 2 reads `1 hold · 1 paused`, and screen 4 reads `1 hold · 6 paused`.

- **A broken lifecycle file** (`Error` set) counts `lifecycle` for each job of the heading,
  even before the daemon sets the condition. Screen 6 reads `6 lifecycle`.
- **A handover problem** (`Problems` set) puts the word `lifecycle`, with no count, first in
  the cell. The jobs run, and the flow is wrong (slice 1).
- **No exception.** When the list above is empty, STATE counts what the glyph rules 4 and 5
  name: `<n> wait for you` (amber, `1 waits for you` for one), then `running` (blue). When
  that is empty too, STATE is `active`. So the cell is never blank for a lifecycle at work.
  This is a decision (see the summary).

### The detail block

`jobDetail` (`view.go:959`) stays for a job. A new `headDetail` draws a heading. Both use
`block` (`view.go:761`), so the wrapping and the drop of low lines (`layout`, `view.go:582`)
stay as today.

**A heading** (screens 2 and 4):

```
 dev-cue
 lifecycle · 6 jobs · $6.05 today
   triage → council-prd, council-ux, council-engineering → spec-draft → build
   ▲ build budget hold · ⏸ spec-draft paused · ? council-ux waits for you
```

- The title is the name. The meta line is `lifecycle · <n> jobs`, with `· $<sum> today` when
  the sum is above 0.
- **The flow line.** It comes from `StageView.Then`. Each job gets a level: 0 when no job
  hands over to it, else one more than the highest level of the jobs that do. The line joins
  the levels with ` → ` and the jobs of one level with `, `, each level in stage order. The
  `dev-cue` stages give the line above. With no `then` at all, every job is level 0 and the
  line is the job names joined with `, `. With `Problems` or `Error`, the line is absent:
  the API sends no `Then` for a wrong flow, and the TUI never draws it.
- **The need line.** It lists the jobs that need the operator, worst first, then in stage
  order: `✗ <name> invalid`, `▲ <name> <jobState>`, `⏸ <name> paused`, `? <name> waits for
  you` (`N wait for you` for more than one). Each glyph has its colour. The parts join with
  ` · `. A job that runs is not listed. When every job is paused, the `⏸` parts collapse into
  one: `all other jobs paused`, or `all jobs paused` when no job is listed before it
  (screen 4). A paused job that has a run adds `run:<id> keeps going` for each run. The line
  is absent when no job needs the operator.
- **`Problems`.** One line `▲ lifecycle: <problem>` for each problem, in place of the flow
  line.
- **`Error`.** One line `▲ lifecycle: <file>: <error>; the jobs stay held` (screen 6).
  `<file>` is the base name of `LifecycleView.File`. The text of `Error` goes in as the daemon
  sends it and carries the line. Build checks, with a real broken file, that the line number
  shows. If `Error` does not start with the file name, the TUI adds it.

**A job of a lifecycle** (screen 3). The body of today's detail block gains two lines, after
the meta line and before the queue line:

```
   after merge → spec-draft · stage 3 of 6 in dev-cue
   dev-cue gives repo, clone, branch, cwd · own: stage, prototype
```

- **Line 1.** `after <approve> → <targets joined with ", ">`, then ` · stage <n> of <m> in
  <name>`. A job with no target prints `after review → —`, the dash that `NEXT` uses in `cue
  jobs`. The handover part comes from the job's `StageView`. It is absent when the lifecycle
  has `Problems` or `Error`, and then the line is `stage <n> of <m> in <name>`, or for a broken
  lifecycle just `in <name>`. The condition line that `jobDetail` already prints
  (`view.go:991`) says why the job waits.
- **Line 2.** It reads `m.data.sources` when `sourcesOf` equals the job name. It lists, joined
  with ` · `: `<lifecycle> gives <names>` for the vars and the `cwd` that the lifecycle gives;
  `<name> overrides <lifecycle> (<hidden value>)` for each value with a `Hides`; and `own:
  <names>` for the values that only the job sets. Names sort in the order of `Sources.Vars`
  (by name). The line shows no secret: `cue show` lists those by name. The line is absent
  when `Sources` is nil or is not yet loaded.

An outside job has today's block, with no new line.

### Keys

`keys` (`view.go:181`) reads `selRow`. On a job row, the keys are today's. On a heading:

- `acts` holds `{"p", "pause lifecycle"}` when a job of the heading is not paused, and
  `{"u", "resume lifecycle"}` when a job is paused. Both show when both are true (screen 2).
  Neither shows for a heading with no job. There is no `⏎`, `n`, `c`, or `h`.
- `nav` is the same as for a job. `P` and `U` keep their meaning: every job.
- The tooltip is empty, apart from the flash line.

`action` (`tui.go:864`) learns the keys `p` and `u` on a heading:

```go
case "p", "u":
    if row, ok := m.selRow(); ok && row.head != nil {
        return m, m.lifecycleCmd(row.head.Name, s)
    }
```

placed before the job cases. `lifecycleCmd` posts to `/lifecycles/<name>/pause` or `/resume`
with no body, and reads a `daemon.LifecycleResult`. It takes a small interface, `Post(path
string, in, out any) error`, which `*client.Client` fits, so that a test can pass a fake. It
sends no `over_budget` flag. It asks for no confirmation: `u` undoes `p`, and a run in
progress keeps going. `P` keeps its confirmation, because it reaches every job.

`lifecycleFlash(res daemon.LifecycleResult) (text string, failed bool)` builds the flash line
from the results. It is a pure function. It counts the results by their `Result` word:

| Verb | Text |
|---|---|
| pause | `paused <n> jobs of <name>`, then ` · <r> run keeps going` or ` · <r> runs keep going` when `r` is above 0 (the run IDs of all results), then ` · <a> already paused` when `a` is above 0 |
| resume | `resumed <n> jobs of <name>`, then ` · <s> stay paused` for `stays_paused`, then ` · <h> held` for `held` |

Here `n` is the count of `paused` or `resumed`. `1 job` is singular. When `n` is 0, the text
starts `no job changed in <name>` and keeps the other parts. When any result is `failed`, the
text adds ` · <f> failed: <first error>`, and `lifecycleCmd` returns `errMsg`, so that the
tooltip shows it as a red `✗`. Otherwise it returns `flashMsg`, and the tooltip shows a green
`✓` for 8 seconds (`tooltip`, `view.go:447`). Both messages already reload the data
(`tui.go:388-393`), so the rows show the new state at once. The text of screen 4 is
`paused 6 jobs of dev-cue · 1 run keeps going`.

If the daemon is older and has no route, the error text of the client shows as for any other
failed call.

### The help text

`helpText` (`view.go:1881`) lines for `p` and `u` add: on a lifecycle heading they act on the
whole lifecycle.

### The fixture

`test/jobs-fixture.sh` calls `runview-fixture.sh`, which writes its jobs into `$E/c/jobs`. The
script adds, after the extra runs:

- Six job files named `triage`, `council-prd`, `council-ux`, `council-engineering`,
  `spec-draft`, and `build`. Each is a copy of an existing fixture job file, so it has a gate
  and a trigger that fit a handover (slice 1, rule 5).
- `$E/c/jobs/dev-cue.lifecycle.yaml`, a copy of `contrib/dev-cue/dev-cue.lifecycle.yaml` with
  `secrets` and `clone` removed. The fixture has no such secret, and slice 1 checks the names
  against `config.yaml`.
- A state that matches screen 2: `cue pause job:spec-draft`, a budget hold on `build`, a
  waiting item on `council-ux`, and a run on `council-prd`. Build reads `test/e2e.sh` for the
  way to set each one. When the fixture cannot set a state, the script prints which screen
  then differs.

The script also prints the line that breaks the lifecycle file and the line that restores it,
for screen 6: `echo 'stages: [' >> $E/c/jobs/dev-cue.lifecycle.yaml` and the undo. A person
runs `TestDrive` (`internal/tui/drive_test.go:30`) against it with a script that selects the
heading with `k`, takes shots at `size 80 24` and `size 100 30`, and presses `p` and `u`. The
script file goes to `test/drive/lifecycle.txt`.

### `docs/design.md`, README, AGENTS.md

- `docs/design.md`: add a paragraph "The TUI" to "### Lifecycles" (added by slice 1). It states
  the row model, the heading glyph rule, the STATE counts, and the keys.
- `README.md`: add the heading row and the two lifecycle keys to the TUI rules.
- `AGENTS.md`: the layout row for `internal/tui` adds `jobrows.go` (the Jobs tab row model).

### Existing behavior that does not change

With no lifecycle, `jobRows` returns the jobs in the old order, `keys` and `hint` follow the old
branches, and `viewJobs` draws the old columns with no indent. The golden tests below hold this.
A job that sits outside a lifecycle keeps its row, its key bar, and its detail block when a
lifecycle exists.

## Security

No change. The TUI reads three existing routes and posts to the two routes of slice 3. All sit
behind `d.auth`. The change does not touch the guard, the policy, or the secrets. The detail
block shows the names and values of vars, as `cue show` does, and never a secret value:
`Sources` has no field for one (slice 2). A test checks that the line shows no name from
`Sources.Secrets`.

## Tests

Each test below runs without a daemon. A fake poster or fixed `dataMsg` values give the data.

**Golden tests first.** Before any code change, build writes the golden files from the code on
main, in `internal/tui/testdata/`: `jobs-80x24.golden` and `jobs-100x30.golden` for the Jobs tab
of a fixed model with no lifecycle. The model has jobs in these states: active, paused, held,
waiting, and not loaded. It has no running job, no `NextCheck`, and no `LastCheck`, so the
frame holds no clock text and no spinner. The test sets the colour profile as `TestDrive` does
(`lipgloss.SetColorProfile(termenv.ANSI256)`) and compares `tagged(view)` (`drive_test.go:227`),
so the golden holds the colours. It fails on any byte of difference. A `-update` flag rewrites
the files. No later commit of the build changes them.

In `internal/tui/jobrows_test.go` (table-driven, like `view_test.go`):

- `jobRows`: order for two lifecycles and outside jobs; a broken lifecycle with a saved job
  list; a lifecycle with no job in the list; a job whose lifecycle is unknown; no lifecycle
  gives the old order.
- Selection: `j` and `k` cross heading and job rows; `selJob` is false on a heading;
  `m.job` does not change on a heading; the cursor stays inside the list when the lifecycles
  vanish.
- The heading glyph: each of the six rules, and the order between them. The heading cells:
  `6 jobs` and `1 job`, the cost sum, the STATE counts of screens 2, 4, and 6, a handover
  problem, and the no-exception case.
- The flow line: the `dev-cue` stages give the screen 2 text; no `then` gives a comma list;
  a diamond; `Problems` gives no flow line.
- The need line: the order, the `all other jobs paused` collapse, the `keeps going` text, and
  the absence for a calm lifecycle.
- The job detail: the two lines with and without an override; no line without `Sources`; an
  outside job is unchanged; no secret shows.
- Keys: the key bar of a heading with a job paused, with none paused, with all paused, and with
  no job; `hint` on a heading is empty; Enter on a heading gives the note; `n` on a heading
  gives the note of `needJob`.
- `lifecycleFlash`: each row of the table above, `n` of 0, one job, and a failure.
- `lifecycleCmd` with a fake poster: the path for `p` and `u`, no body, and `errMsg` on a
  `failed` result.

`TestLifecycleScreens`, in the same file: render the model at 80x24 and 100x30 for screens 2,
3, 4, 5, and 6 of the UX document. Compare the rows, the detail block, the key bar, and the
flash line with the text of the screen, and check the colours with `tagged`. Where the code
differs from the hand-drawn screen, the test follows this spec, and the PR summary lists each
difference.

`internal/tui/drive_test.go`: no code change. Add `test/drive/lifecycle.txt` (see "The
fixture") and a line in the header comment of `drive_test.go` that names it.

`test/jobs-fixture.sh`: build runs it once, runs `cue validate lifecycle:dev-cue`, and reads the
`cue jobs` output. The result goes in the PR summary, with the screens that `TestDrive` wrote.

Every command in `AGENTS.md` "Build and test" must pass: `test/ci.sh`, and `go vet` for both
platforms.

## Open questions

1. **Heading STATE with no exception.** The UX document counts only exceptions, and screen 2
   drops `1 running` and `1 waits for you`. A calm lifecycle would then have a blank STATE. This
   spec fills it with the `waits for you` and `running` counts only when no exception shows.
   Suggest: keep it. The full count needs the `WAITING` data of UX question 2.
2. **The cursor is an index.** When a lifecycle appears or goes away, rows shift and the cursor
   stays at its index, as it does today when a job appears. Suggest: keep it. A cursor that
   follows the row would be a new rule for every tab.
3. **The inbox row of kind `lifecycle`.** The daemon raises it for a broken file. The TUI draws
   it with the default `▲ lifecycle` label, and I did not check what `⏎` and `d` do on it. This
   slice does not change the inbox. Suggest: check it in review of the build, and open a task
   if the keys fail.
4. **No confirmation on `p` for a heading.** `P` asks first, because it pauses every job. A
   lifecycle pause stops six jobs at once, and `u` undoes it. Suggest: no confirmation, so that
   the heading acts like a job row.
5. **Fixture jobs are copies.** The fixture copies existing job files and renames them. If a
   copy does not pass the handover check, the heading shows `lifecycle` and the screens differ
   from screen 2. Suggest: accept this, and let the build adjust the copies until
   `cue validate lifecycle:dev-cue` passes.
