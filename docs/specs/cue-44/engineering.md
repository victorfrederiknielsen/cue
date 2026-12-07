# CUE-44 engineering design: show a lifecycle as a graph

## Summary

**A finding about today's code.** `docs/design.md:446-447` says that an older daemon refuses a
version 2 lifecycle with `version must be 1`. The code does not give that message.
`LoadLifecycleBytes` decodes with `KnownFields(true)` (`internal/job/lifecycle.go:111`) before
`Validate` reads `version` (`lifecycle.go:117`). A daemon without the `model` field fails on the
unknown key first, with a yaml error such as `field model not found in type job.Lifecycle`.
This change corrects the text in `docs/design.md`.

The design:

1. The graph adds **no key to the lifecycle file**. The forward edges come from `then` and
   `approve`, which the daemon already checks on each tick. The loops come from the item kinds
   that a protocol 2 gate declares, such as `fix` and `revise` in `build.gate.ts:117-145`.
2. Because the file format does not change, the version stays 1 or 2, and an older daemon
   reads every file that this change writes.
3. The daemon adds one optional field, `kinds`, to `StageView` in `GET /lifecycles`. The counts
   at each node come from the `JobView` fields that `GET /jobs` serves today.
4. One pure renderer in a new package `internal/flow` draws a vertical flow. `cue show
   lifecycle:x` prints it as plain text, and the TUI gives each part of a line one style. A
   test compares the two outputs.
5. `contrib/dev-cue/dev-cue.lifecycle.yaml` gains the edge `triage → spec-draft`, which the
   task names and the spec gate already supports.

## Design

### The graph model

A **node** is one stage: its job, its stage number, its `approve` word, its state glyph, and
its counts. A **hand-over** is one `then` target of a stage. A **kind line** is one item kind of
the job's gate, drawn under the node. A loop, such as CI to a fix run, is a kind line, not an
edge: the fix item belongs to the same job `build`, and no job hands work back to another job.
This keeps rule 4 ("a `then` target comes later", `docs/design.md:457`) as it is. The file
can hold no cycle, and `CheckHandovers` (`internal/job/lifecycle.go:246`) does not change.

The three personas agreed on this model. The task offered a second source, "the gates declare
what they consume and produce". The council rejects it: see "Alternatives".

**What passes and who acts.** The edge text comes from the stage's `approve` word, from a
fixed table in `internal/flow`, not from free text:

| `approve` | Edge text |
|---|---|
| `merge` | `after you merge its PR` |
| `review` | `after a review passes` |
| `none` | `after the run ends` |

`approve` is a label (`docs/design.md:461-462`): cue cannot tell a merge from a review. The
text says what the label says, and nothing more. A stage with no `then` targets has one edge
line, `→ end`, with the same text.

### `internal/job`

No change to `Lifecycle`, `Stage`, `Validate`, or `CheckHandovers`.

### `internal/gate`

Add `Kinds(t *Types) []Kind`, next to the `oneOf` walk in `internal/gate/fields.go:72`. A
`Kind` has `Name` and `Doc`. It reads the union discriminator of `Types.Data`, in the order of
the gate source. A gate whose data is not a union gives no kinds. A gate with one kind also
gives none, because one kind is the job itself and draws no loop.

### `internal/daemon`

- `StageView` (`internal/daemon/api.go:138`) gains `Kinds []KindView` with the JSON tag
  `kinds,omitempty`. `KindView` has `name` and `doc`.
- The `GET /lifecycles` handler fills `Kinds` from `gate.Kinds(d.itemTypes(job))`.
  `itemTypes` (`internal/daemon/runs.go:315`) returns the types that the last check or hook
  cached, or nil. A job with no protocol 2 gate, or with no check yet since the daemon started,
  has no kinds. The graph then draws no kind lines for it. That is true data: cue does not know
  the kinds yet.
- A lifecycle with `Problems` sends stages without `approve` and `then`
  (`internal/daemon/lifecycle.go:212`, `docs/design.md:480-481`). It also sends no `kinds`, so a
  wrong flow is never sent.
- No new endpoint. The counts come from `GET /jobs`: `Counts` by item status
  (`api.go:80`), `Queued` (`api.go:87`), and `Running` (`api.go:74`).

### `internal/flow` (new)

One pure function:

```go
// Graph returns the lines of a lifecycle graph that fit in width columns.
func Graph(lc daemon.LifecycleView, jobs []daemon.JobView, width int) []Line
```

A `Line` is a list of `Seg{Role, Text}`. The roles are: `glyph`, `stage`, `job`, `approve`,
`arrow`, `target`, `edge`, `kind`, `doc`, `wait` (items that wait for you), `run` (items that
run), `count` (other counts), and `problem`. `Line.Plain()` joins the texts.

The package imports only `internal/daemon` (for the view types, which `cli` and `tui` already
import) and the standard library. It gets a row in the `AGENTS.md` package table.

**The node glyph.** The node uses the job glyph of the Jobs tab, with the same first-match rule
and colours (`jobGlyph`, `internal/tui/view.go:822-836`: red `✗`, red `▲`, dim `⏸`, amber `?`,
blue spinner, green `●`). Move the rule into `flow.JobGlyph(JobView)`, which returns the glyph
and a role for its colour, and call it from `view.go`. Then the TUI and the graph have one rule.
The graph adds no state glyph of its own.

**Layout.** One node line, then its kind lines, then its hand-over lines, each indented 4
columns. The node line has the glyph, the stage number, the job padded to the longest job name
of the lifecycle, the `approve` word padded to 7, and the counts. The width rules:

1. A job name, a stage number, an arrow, and a count are never cut.
2. When a line is wider than `width`, cut the `doc` text first, then the edge text, each with
   `…`.
3. When a line still does not fit, the renderer returns it as it is, and the test at 60
   columns proves that this does not happen for `dev-cue`.

**The counts.** From the `JobView` of each job: `running` (the length of `Running`), `waits for
you` (`Counts["waiting"]`), `queued` (`Queued`), and `stuck` (`Counts["stuck"]` plus
`Counts["unsure"]`). The node prints the parts above 0, joined with ` · `, or `—`. These are
the item statuses of `internal/store/items.go:12-24`.

**Glyphs and colours.** Each has one meaning:

| Mark | Meaning | Where it is used today |
|---|---|---|
| state glyph (`●`, `▲`, `⏸`, `?`, `✗`, spinner) | the job's state | Jobs tab, unchanged |
| `→` | a hand-over to a later stage, or to the end | `NEXT` column and `flowLine` already mean "next" |
| `↺` | an item kind of this job's gate | not used in `internal/tui` or `internal/cli` today |
| amber | items that wait for you | `README.md:139` ("amber waits for you"), amber `?` |
| blue | items that run | the blue spinner of `jobGlyph` |

Edges, kind lines, and edge text have no colour. The actor is in the words. The council
rejected `←` for a loop, because `internal/tui/spec.go:88` uses `←` for "takes its value from",
and `↳`, because `internal/tui/runview.go:277` uses it for "answered in run". Under `NO_COLOR`,
the count words keep the meaning.

### `internal/cli`

`writeLifecycle` (`internal/cli/lifecycle.go:530`) replaces its `stages` block (lines 554-571)
with the lines of `flow.Graph`, printed with `Plain()`. The other blocks (`about`, `file`,
`vars`, `secrets`, `cwd`) stay. `cue show lifecycle:x` calls `GET /jobs` once more for the
counts. The width is 80. `nextCell` (`lifecycle.go:119`) in `cue jobs` stays: it is one table
cell, not a graph.

### `internal/tui`

- `⏎` on a lifecycle heading opens the graph view. CUE-16 kept this key for the flow
  (`docs/specs/cue-16/ux.md:95`). `README.md:147`, which says that `⏎` does nothing on a
  heading, changes in the same slice. `esc` goes back to the heading.
- The view draws `flow.Graph(lc, jobs, width)` and maps each role to one style. It scrolls, and
  the cursor moves over the node lines only. The selected node shows the detail block of its
  job, as a job row does.
- `flowLine` (`internal/tui/jobrows.go:295-332`), the one-line flow in the heading detail
  block, is deleted. The heading detail block shows `⏎ graph` in its place.
- The counts refresh with the Jobs tab: the TUI already polls `GET /jobs` and `GET
  /lifecycles`.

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

The widest line is 77 columns, counted by hand; the golden test checks it. The graph has 21 lines, so at 80x24 the TUI view scrolls.

## Data and state

- **Job files and lifecycle files:** no new key. Every installed lifecycle file stays valid.
- **`contrib/dev-cue/dev-cue.lifecycle.yaml`:** `triage` gets `then: [council-prd, council-ux,
  council-engineering, spec-draft]`. The spec gate already waits for a plan with `stages: []`
  (`contrib/dev-cue/spec.gate.ts:102`), which is the direct path. Rule 4 holds, because
  `spec-draft` comes later. Rule 5 holds, because `spec-draft` is already a `then` target.
- **The protocol:** `StageView.kinds` is optional. A new CLI or TUI with an older daemon gets no
  `kinds` and draws no kind lines. An older CLI or TUI with a new daemon ignores the field,
  because `encoding/json` skips unknown fields.
- **The store:** no change. No migration.

## Security

The change adds no path, no command, and no network reach for a run. `GET /lifecycles` and
`GET /jobs` keep their access rules. The doc texts of the kinds come from gate source that the
user installed, and the daemon already parses them with the gate types. The renderer strips
control characters from each `doc` text before it draws it, so a gate cannot move the cursor
or set a terminal title in `cue show` or the TUI. The change adds no guard rule, so it adds no input to
`internal/guard/attacks_test.go`.

## Tests

**`internal/gate`**
- `Kinds` on the parsed types of `contrib/dev-cue/build.gate.ts` gives build, fix, ask, revise,
  and merge, in that order, with their doc texts. A gate with one kind or no union gives none.

**`internal/daemon`**
- `GET /lifecycles` sets `kinds` after a check, sets none before the first check, and sets none
  for a lifecycle with `Problems`.

**`internal/flow`**
- A golden file `testdata/dev-cue.golden`, built from the real files in `contrib/dev-cue` (the
  lifecycle file and the job files), not from a copy. A changed `then` or `approve` fails the
  test with no second edit.
- Every line of the golden output is at most 80 columns, and at a width of 60 every line still
  fits (`lipgloss.Width`).
- Each role maps to one style, and no two roles share a glyph.
- A `LifecycleView` with no `kinds` (an older daemon) renders with no error and no kind lines.
- A `doc` text with an escape sequence renders without it.

**`internal/cli` and `internal/tui`**
- One test gives the CLI path and the TUI path the same `LifecycleView` and `JobView` list,
  strips the styles from the TUI output with `ansi.Strip`, and compares it with the stages block
  of `cue show lifecycle:dev-cue`. The bytes are the same.
- `show-lifecycle.golden` changes to the graph.
- `internal/tui/view_test.go`: `⏎` on a heading opens the graph, `esc` goes back, and the
  cursor skips kind and edge lines. `drive_test.go` captures the screen at 80x24 and 100x30.

**`internal/job`**
- The `contrib` test of `internal/job/contrib_test.go` still passes with the new
  `triage → spec-draft` edge.

## Rollout

- **CI:** the new tests run in the existing Go job. No new tool.
- **Release:** the release note says that `cue show lifecycle:x` prints a graph, and that `⏎` on
  a lifecycle heading opens it.
- **Upgrade:** no step. No file changes format, and the store does not change.
- **Downgrade:** an older cue reads every file. It shows the old stages list, and it ignores
  `kinds`.
- **Docs:** `docs/design.md` "Lifecycles": the version text (lines 443-449, the finding above),
  Display (477-486, the `kinds` field), `cue show` (538-539), and the TUI (541-553). Also
  `README.md:147` and `README.md:290-298`, the comments of `dev-cue.lifecycle.yaml`, and
  `contrib/dev-cue/README.md:95`. `AGENTS.md` gets the row for `internal/flow`.

## Alternatives

- **The gates declare what they consume and produce.** Each gate would gain a second contract,
  and the daemon cannot read it without running the gate. A declaration that no check reads
  drifts first. The item kinds already exist and the daemon already parses them.
- **New keys in `stages`, such as `loops` or `passes`.** `KnownFields(true)` makes an older
  daemon refuse the file and hold every job that it lists, also with a version 3, and with a
  yaml error instead of a version message. A free-text key also drifts from the gates. The
  Settings screen resets the version on each save (`fixLifecycleVersion`,
  `internal/settings/store.go:822-837`), so a version 3 needs a change there too.
- **A loop as a `then` entry back to the same or an earlier job.** It breaks rule 4, and
  `cue validate` would refuse it with a message that the user cannot act on.
- **Boxes and arrows side by side.** A fan-out of four targets and the 19-character name
  `council-engineering` do not fit in 80 columns.
- **The renderer in `internal/daemon`.** The go-engineer proposed `internal/daemon/flow.go`, to
  add no package. The chair chose `internal/flow`: `internal/daemon` owns scheduling and the
  API (`AGENTS.md:72`), and text layout does not belong there. The cost is one row in
  `AGENTS.md`.
- **Counts by kind** (`json_extract(data, '$.kind')` on `items`). It shows where a fix run
  waits, but it adds a store query for one view. See "Open questions".

## Slices

1. **Format, validation, and `cue show`.** The finding fix in `docs/design.md`, the new edge in
   `dev-cue.lifecycle.yaml`, `gate.Kinds`, `StageView.kinds`, the package `internal/flow` with
   its golden and width tests, and `cue show lifecycle:x` with counts from `GET /jobs`. The test
   that compares the CLI and TUI outputs starts here with the TUI side as a direct call of
   `flow.Graph` with the TUI styles.
2. **The TUI view with live counts.** `⏎` on a heading, the scrolling graph view, the move of
   the glyph rule into `flow.JobGlyph`, the removal of `flowLine`, the README key text, and the
   drive captures.

Follow-ups, out of scope: the board of CUE-39 (it can use the same nodes as its columns), and a
rendered image of the graph for a lifecycle README (CUE-21).

## Open questions

1. **Read `version` before the strict decode?** A small pre-decode of `version` alone would let
   a future daemon say `needs version 3` in place of a yaml key error. It helps only daemons that
   ship after it, and this change needs no new version. **Suggestion:** yes, in slice 1, because
   it is a few lines and the next format change gets a clear downgrade message.
2. **Counts by kind.** Should the kind lines show their own counts, such as `fix  1 running`?
   **Suggestion:** no, for now. The node counts show where work waits. Add it with CUE-39 if the
   board needs it.
3. **The wait for a merge.** An item whose PR waits for a person's merge is `done` for its job,
   and the next stage's gate does not see it yet. So the graph cannot count work that waits on a
   hand-over edge. **Suggestion:** accept this in this change, and say so in the `cue show` help
   text. A count on an edge needs data from GitHub that cue does not keep.
4. **`review` and `auto-merge`.** These jobs act on build PRs but are not stages
   (`dev-cue.lifecycle.yaml:3`). The graph shows them only through the `revise` and `merge`
   kinds of `build`. **Suggestion:** accept this. A lifecycle lists the jobs of one flow, and
   these two jobs serve every flow.
5. **The width of `cue show`.** Is it always 80, or does it read `COLUMNS`? **Suggestion:**
   always 80, so the golden output is the same on every terminal and in CI.
