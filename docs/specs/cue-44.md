# CUE-44: Show a lifecycle as a graph

This spec is slice 1 of two. Slice 1 adds the graph and prints it in `cue show lifecycle:x`.
Slice 2 (`CUE-44.2`) adds the TUI view. The design is in `docs/specs/cue-44/engineering.md`.

## Problem

`cue jobs`, `cue show`, and the TUI Jobs tab show a lifecycle as a list of jobs. A list does
not show the order, the branches, or the loops. The user asked on 2026-11-08 for a lifecycle
"rendered as a graph … with the gates and handovers". Today:

- `cue show lifecycle:x` prints one `stages` line for each job, such as `1 triage  merge  → council-prd, build`
  (`internal/cli/lifecycle.go:554-571`). It shows no loop, no meaning of an edge, and no count of items.
- The `dev-cue` lifecycle cannot state the direct path from triage to spec-draft. The
  triage job already sends a task to `spec-draft` when the plan has `stages: []`
  (`contrib/dev-cue/spec.gate.ts:102`), but `then` of `triage` does not list it
  (`contrib/dev-cue/dev-cue.lifecycle.yaml:20`).
- `docs/design.md:446-447` says that an older daemon refuses a version 2 lifecycle with
  `version must be 1`. The code does not do this. `LoadLifecycleBytes` decodes with
  `KnownFields(true)` (`internal/job/lifecycle.go:111`) before `Validate` reads `version`
  (`lifecycle.go:117`). An older daemon fails on the first unknown key, with a yaml error.

## Goal

- `cue show lifecycle:x` prints the graph of the lifecycle: one node for each job, one
  hand-over line for each `then` target, one kind line for each item kind of the job's gate,
  and the count of items at each node.
- The graph comes from data that the daemon already uses: `stages` (`then`, `approve`) and the
  item kinds of the gate. A changed job, gate, or lifecycle file changes the graph with no
  second edit.
- No graph line is wider than 80 columns, and none is wider than 60 columns for `dev-cue`.
- Every lifecycle file that exists stays valid for the same cue and for an older cue.
- `docs/design.md` says what the code does for an older daemon.

## Not in scope

- The TUI view, the glyph rule shared with the Jobs tab, and the removal of `flowLine`
  (`internal/tui/jobrows.go:295-332`). These are slice 2.
- The board of CUE-39 and the rendered image of CUE-21. Both can reuse the nodes later.
- New keys in the lifecycle file, a new lifecycle `version`, and a change to rule 4 ("a `then`
  target comes later", `docs/design.md:457`). `CheckHandovers` (`internal/job/lifecycle.go:246`)
  does not change.
- Counts for each item kind, and a count on an edge. The second needs data from GitHub that cue
  does not keep.
- `cue jobs` and its `nextCell` (`internal/cli/lifecycle.go:119`). It stays a table cell.
- A change to the guard, the policy, or the secrets.

## Design

### The graph model

A **node** is one stage: its job, its stage number, its `approve` word, its state glyph, and its
counts. A **hand-over** is one `then` target of a stage. A **kind line** is one item kind of the
job's gate, drawn under the node.

A loop, such as CI to a fix run, is a kind line and not an edge. The fix item belongs to the same
job `build`, and no job hands work back to another job. So the file holds no cycle, and rule 4
stays as it is.

The edge text comes from the `approve` word of the stage, through a fixed table in
`internal/flow`:

| `approve` | Edge text |
|---|---|
| `merge` | `after you merge its PR` |
| `review` | `after a review passes` |
| `none` | `after the run ends` |

`approve` is a label (`docs/design.md:461-462`). Cue cannot tell a merge from a review, so the
text says only what the label says. A stage with no `then` target has one line, `→ end`, with the
same text.

### `internal/gate`

Add `Kinds(t *Types) []Kind` in `internal/gate/fields.go`, next to `writeUnion` (line 60), which
already walks the `oneOf` variants of `Types.Data` with `tagName` and `Description`
(`internal/gate/schema.go:26-28`). A `Kind` has `Name` (the `const` of the tag) and `Doc` (the
`Description` of the variant). The order is the order of the gate source. A gate with no union
gives no kinds. A gate with one kind gives none, because one kind is the job itself and draws no
loop.

### `internal/daemon`

- `StageView` (`internal/daemon/api.go:138`) gains `Kinds []KindView` with the tag
  `json:"kinds,omitempty"`. `KindView` has `Name` and `Doc`.
- The `GET /lifecycles` handler (`internal/daemon/lifecycle.go:208`) fills `Kinds` from
  `gate.Kinds(d.itemTypes(job))`. `itemTypes` (`internal/daemon/runs.go:315`) returns nil for a
  job with no protocol 2 gate, and for a job that no check or hook has cached yet since the
  daemon started. That job has no kind lines. This is true data: cue does not know its kinds yet.
- A lifecycle with `Problems` sends no `approve`, no `then`, and no `kinds`, so the daemon never
  sends a wrong flow.
- No new endpoint. The counts come from `GET /jobs`: `Counts` by item status, `Queued`, and
  `Running` of `JobView` (`internal/daemon/api.go:62-87`).

### `internal/flow` (new package)

```go
// Graph returns the lines of a lifecycle graph that fit in width columns.
func Graph(lc daemon.LifecycleView, jobs []daemon.JobView, width int) []Line
```

A `Line` is a list of `Seg{Role, Text}`. The roles are `glyph`, `stage`, `job`, `approve`,
`arrow`, `target`, `edge`, `kind`, `doc`, `wait`, `run`, `count`, and `problem`. `Line.Plain()`
joins the texts. Slice 2 maps each role to one TUI style.

The package imports `internal/daemon` (for the view types, which `cli` and `tui` already import)
and the standard library only. Add a row for it to the package table in `AGENTS.md`.

**The node glyph.** `flow.JobGlyph(daemon.JobView)` returns the glyph and a role, with the
first-match rule of `jobGlyph` in `internal/tui/view.go:822-836`: `✗` for a job that did not load,
`▲` for a hold or a condition, `⏸` for a paused job, `?` for an item that waits, a spinner for a
running job, and `●` otherwise. The graph adds no glyph of its own. In plain text the spinner is
its first frame, `⠋`. Slice 2 makes `view.go` call `flow.JobGlyph`, so the Jobs tab and the graph
share one rule.

**Layout.** One node line, then its kind lines, then its hand-over lines. Kind lines and
hand-over lines have a 4-column indent. The node line has the glyph, the stage number, the job
name padded to the longest job name of the lifecycle, the `approve` word padded to 7, and the
counts.

1. Never cut a job name, a stage number, an arrow, or a count.
2. When a line is wider than `width`, cut the `doc` text first and then the edge text, each with
   `…`.
3. When a line still does not fit, return it as it is. The test at 60 columns shows that this
   does not happen for `dev-cue`.

The renderer strips control characters from each `doc` text before it draws it.

**Counts.** For each node, from the `JobView` of its job: `running` (the length of `Running`),
`waits for you` (`Counts["waiting"]`), `queued` (`Queued`), and `stuck` (`Counts["stuck"]` plus
`Counts["unsure"]`). The node prints each part above 0, joined with ` · `, or `—`. The statuses
are in `internal/store/items.go:12-24`.

**Marks.** Each has one meaning:

| Mark | Meaning |
|---|---|
| state glyph (`●`, `▲`, `⏸`, `?`, `✗`, spinner) | the state of the job, as on the Jobs tab |
| `→` | a hand-over to a later stage, or to the end |
| `↺` | an item kind of the job's gate |
| amber (slice 2) | items that wait for you |
| blue (slice 2) | items that run |

Edges, kind lines, and edge text have no colour. The words name the actor. `←` and `↳` stay
free of this use, because `internal/tui/spec.go:88` and `internal/tui/runview.go:277` already
use them.

### `internal/cli`

`writeLifecycle` (`internal/cli/lifecycle.go:530`) replaces its `stages` block (lines 554-571)
with the lines of `flow.Graph(lc, jobs, 80)`, printed with `Plain()`. The `about`, `file`,
`vars`, `secrets`, and `cwd` blocks stay. `cue show lifecycle:x` calls `GET /jobs` once more for
the counts. The width is always 80, so the output is the same on every terminal and in CI. A
lifecycle with `Problems` or an `Error` keeps its present output.

The help text of `cue show` says that the counts do not include work that waits for a merge. An
item whose PR waits for a merge is `done` for its job, and the next gate does not see it yet.

### `internal/job`

`LoadLifecycleBytes` (`internal/job/lifecycle.go:108`): when the strict decode fails, read
`version` alone. When it is above 2, return `version N needs a newer cue (this cue reads 1 and
2)` in place of the yaml key error. In every other case, keep the present error. A version 3 file
with no unknown key keeps `version must be 1 or 2` (`lifecycle.go:130`). This helps the daemons
that ship after this change, and the next format change gets a clear downgrade message.

### `contrib/dev-cue`

`dev-cue.lifecycle.yaml`: `triage` gets `then: [council-prd, council-ux, council-engineering,
spec-draft]`. Rule 4 holds, because `spec-draft` comes later. Rule 5 holds, because `spec-draft`
is already a `then` target. Update the comments of the file and `contrib/dev-cue/README.md:95`.

### The mock-up: `dev-cue` at 80 columns

```
lifecycle:dev-cue  6 jobs · 8 handovers
● 1 triage               merge   1 waits for you
    → council-prd          after you merge its PR
    → council-ux           after you merge its PR
    → council-engineering  after you merge its PR
    → spec-draft           after you merge its PR
● 2 council-prd          merge   —
    → spec-draft           after you merge its PR
● 3 council-ux           merge   —
    → spec-draft           after you merge its PR
⠋ 4 council-engineering  merge   1 running
    → spec-draft           after you merge its PR
● 5 spec-draft           merge   —
    → build                after you merge its PR
▲ 6 build                review  2 queued · 1 stuck
    ↺ build    a Ready task to build
    ↺ fix      a build PR whose CI failed
    ↺ ask      a build PR whose CI failed after the last fix round, or into …
    ↺ revise   a writer requested changes on a build PR
    ↺ merge    a build PR whose merge with main conflicts
    → end                  after a review passes
```

The title line counts 8 hand-overs, because `triage` now has 4 targets. The golden test fixes the
exact widths.

### `docs/design.md`

- "Lifecycles", the version text (lines 443-449): say that an older daemon fails on the first
  unknown key with a yaml error, and that a daemon with the pre-decode says `needs a newer cue`.
- Display (lines 477-486): add the `kinds` field of `StageView`.
- `cue show` (lines 538-539): describe the graph, its counts, and the width of 80.
- Rule 4 text: add that a loop is an item kind of a gate and not an edge.

Also update `README.md:290-298` (the `cue show lifecycle:x` example). `README.md:147` and the TUI
text change in slice 2.

## Security

No change. The change adds no path, no command, and no network reach for a run. `GET /lifecycles`
and `GET /jobs` keep their access rules. The `doc` texts of the kinds come from gate source that
the user installed, and the daemon already parses it with the gate types. The renderer strips
control characters from each `doc` text, so a gate cannot move the cursor or set a terminal title
in `cue show`. The change adds no guard rule and no input to `internal/guard/attacks_test.go`.

## Tests

**`internal/gate`** (`internal/gate/fields_test.go`)
- `Kinds` on the parsed types of `contrib/dev-cue/build.gate.ts` gives build, fix, ask, revise,
  and merge, in that order, with their doc texts. A gate with one kind, and a gate with no union,
  give none.

**`internal/daemon`** (`internal/daemon/lifecycle_test.go`)
- `GET /lifecycles` sets `kinds` after a check, sets none before the first check, and sets none
  for a lifecycle with `Problems`.

**`internal/job`** (`internal/job/lifecycle_test.go`, `internal/job/contrib_test.go`)
- A file with version 3 and an unknown key gives `needs a newer cue`. A version 3 file with no
  unknown key still gives `version must be 1 or 2`. A version 1 file with an unknown key keeps its
  yaml error.
- The `contrib` test passes with the new `triage → spec-draft` edge.

**`internal/flow`** (`internal/flow/flow_test.go`, `internal/flow/testdata/dev-cue.golden`)
- A golden file built from the real files in `contrib/dev-cue` (the lifecycle file and the job
  files), not from a copy. A changed `then` or `approve` fails the test with no second edit.
- Every line of the golden output is at most 80 columns, and at a width of 60 every line still
  fits (`lipgloss.Width`).
- `JobGlyph` follows the first-match order, with one case for each glyph.
- A `LifecycleView` with no `kinds` (an older daemon) renders with no error and no kind lines.
- A `doc` text with an escape sequence renders without it.
- A node with no counts prints `—`. A lifecycle with `Problems` prints no edges.

**`internal/cli`** (`internal/cli/jobs_test.go`)
- `internal/cli/testdata/jobs/show-lifecycle.golden` changes to the graph. The other
  `show-lifecycle-*` goldens keep their output.
- `cue show lifecycle:x` calls `GET /jobs` once, and prints the counts of the fake daemon.

## Open questions

1. **The spinner in plain text.** The graph prints `⠋` for a running job in `cue show`.
   **Suggestion:** keep `⠋`, so the golden output is fixed. The TUI animates it in slice 2.
2. **Counts by kind.** Should a kind line show its own count, such as `fix  1 running`?
   **Suggestion:** no. The node counts show where work waits. Add it with the board of CUE-39 if
   the board needs it.
3. **`review` and `auto-merge`.** These jobs act on build PRs but are not stages
   (`contrib/dev-cue/dev-cue.lifecycle.yaml:3`). The graph shows them only through the `revise`
   and `merge` kinds of `build`. **Suggestion:** accept this. A lifecycle lists the jobs of one
   flow, and these two jobs serve every flow.
