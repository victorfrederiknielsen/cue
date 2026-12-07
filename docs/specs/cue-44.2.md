# CUE-44.2: Show the lifecycle graph in the TUI

## Decision page

This spec is slice 2 of CUE-44. Slice 1 added `flow.Graph` and the graph in `cue show
lifecycle:x`. This slice shows the same graph in the TUI. `⏎` on a lifecycle heading of the Jobs
tab opens a new graph screen. `esc` goes back to the heading. The screen scrolls, the cursor
moves from node to node, and the detail block shows the job of the selected node. Amber marks
items that wait for you and blue marks items that run. Everything else in the graph has no
colour. The Jobs tab and the graph then share one glyph rule, and the one-line flow of the
heading (`flowLine`) is gone.

Decisions, each with a suggestion:

1. **`⏎` on a node.** Should it open the job screen? **Suggestion:** no. The task does not ask
   for it, and a node is not a job row. `⏎` on a node shows a note. A later task can add it.
2. **Keys on the graph screen.** The graph screen has no action keys (`p`, `n`, `u`, and so on).
   Without a guard, they would act on the job that was last selected on the Jobs tab.
   **Suggestion:** each action key shows a note and does nothing.
3. **A seventh role.** `flow.JobGlyph` gives `⏸` and `●` the same role `glyph`, but the Jobs tab
   draws them dim and green. **Suggestion:** add the role `paused` for `⏸`, so that each role
   maps to one style and each glyph belongs to one role.
4. **`⏎ graph` twice.** The task puts `⏎ graph` in the detail block of a heading. The key bar
   also lists a key that acts. **Suggestion:** show it in both, as the task says for the detail
   block and as the key-bar rule says for the bar.
5. **Drive captures.** The task names `drive_test.go` for the 80x24 and 100x30 captures. That
   file runs a script from `test/drive/`. **Suggestion:** add `test/drive/graph.txt`, and run
   it the way `lifecycle.txt` runs.

Not in scope:

- The board of CUE-39 and the rendered image of CUE-21.
- A new endpoint, a new field in the protocol, or a change to the lifecycle file.
- Counts for each item kind, and a job screen that opens from a node.
- Changes to `internal/flow` layout, to `cue show`, or to the `kinds` data.

What the guard still refuses: no change. The graph screen reads `GET /jobs`, `GET /lifecycles`,
`GET /why`, and `GET /jobs/{job}/checks`, as the Jobs tab does. It adds no write.

## Build appendix

### Problem

A person who watches the Jobs tab sees a lifecycle as one heading with a one-line flow, made by
`flowLine` (`internal/tui/jobrows.go:295-332`). The line shows the order of the jobs. It shows
no hand-over, no loop, no count, and no state for each job. Slice 1 draws all of these in
`cue show lifecycle:x`, but a person who lives in the TUI must leave it to see them. The user
asked for the graph on 2026-11-08 (see `docs/specs/cue-44.md`, "Problem"). CUE-16 kept `⏎` on
a heading for this view (`docs/specs/cue-16/ux.md:95`), and `README.md:147` says that `⏎` does
nothing there.

The glyph rule also lives twice: `jobGlyph` (`internal/tui/view.go:822-836`) and `flow.JobGlyph`
(`internal/flow/flow.go`) hold the same first-match rule. A change to one would drift from the
other.

### Goal

- `⏎` on a lifecycle heading opens the graph screen. `esc` goes back, and the cursor stays on
  the heading.
- The graph screen draws `flow.Graph`, scrolls when it is taller than the screen, and keeps the
  selected node and its edge lines in view when they fit.
- The cursor visits the node lines only. The detail block shows the selected job as a job row
  does.
- The counts and glyphs refresh with the Jobs tab, with no new request.
- The Jobs tab and the graph call `flow.JobGlyph` for the state glyph. The TUI shows its own
  spinner for a running job.
- With the styles stripped, the TUI graph is the same bytes as the graph of `cue show
  lifecycle:dev-cue`.
- `flowLine` is deleted, and the heading detail block shows `⏎ graph`.

### Design

**Roles and styles (`internal/flow/flow.go`, `internal/tui/graph.go`).**
Add `RolePaused = "paused"` to the roles of `internal/flow`. `JobGlyph` returns it for `⏸`
(`flow.go`, the `State.Paused` case). `RoleGlyph` is then `●` only. Add
`func NodeLines(ls []Line) []int` to `internal/flow`. It returns the index of each node line:
the lines whose second segment has the role `stage`. The nodes come in the order of
`lc.Stages`, so node k belongs to `lc.Stages[k]`.

The new file `internal/tui/graph.go` holds the style table, one entry for each role:

| Role | Style | Same as |
|---|---|---|
| `glyph` | green | the `●` of `jobGlyph` |
| `paused` | dim | the `⏸` of `jobGlyph` |
| `problem` | red | the `✗` and `▲` of `jobGlyph`, and `▲ lifecycle:` lines |
| `wait` | amber | the `?` of `jobGlyph`, and `README.md:139` |
| `run` | blue | the spinner of `jobGlyph` |
| `stage`, `job`, `approve`, `arrow`, `target`, `edge`, `kind`, `doc`, `count` | none | |

Edges, kind lines, and edge text have no colour, so the words name the actor. Under `NO_COLOR`
the styles of `tui.go:34` apply, and the count words (`1 waits for you`, `1 running`) keep the
meaning.

```go
// GraphLines draws the lifecycle graph in styled lines, width columns wide at most.
func GraphLines(lc daemon.LifecycleView, jobs []daemon.JobView, width int) []string
```

`GraphLines` is exported, so the test in `internal/cli` can call it. It calls `flow.Graph`, and
styles each segment by its role. A segment of the role `run` that starts with `flow.Spinner`
gets `spinner()` (`internal/tui/view.go:769`) in its place, so the glyph animates.

**One glyph rule (`internal/tui/view.go`).** `jobGlyph` becomes a call of `flow.JobGlyph`:

```go
func jobGlyph(j jobView) string {
	g, role := flow.JobGlyph(j)
	if role == flow.RoleRun {
		g = spinner()
	}
	return styleOf(role).Render(g)
}
```

`styleOf` is the table above. `headGlyph` (`jobrows.go:106`) and `glyphText` (`jobrows.go:103`)
keep their code. `headGlyph` already works from `glyphText`.

**The screen (`internal/tui/tui.go`, `internal/tui/graph.go`).**

- Add `scGraph` after `scSettings` in the `screen` constants (`tui.go:127-137`). A saved state
  holds the screen as a number, so the new value goes last. Add `graph string` to `model`: the
  name of the open lifecycle.
- `enter()` (`tui.go:1009`), on `scJobs` with a heading: when the lifecycle has an `Error`,
  show the note `nothing to open: the lifecycle file does not load`. Otherwise set `m.graph`
  to the name, call `m.open(scGraph)`, and set `cursor[scGraph]` to 0. A lifecycle with
  `Problems` opens: the graph shows its problem lines and its nodes with no edges.
- `enter()` on `scGraph` shows the note `the graph has nothing to open`.
- `listLen()` (`tui.go:672`) for `scGraph` is the number of stages of the open lifecycle.
  `cur()` then keeps the cursor on a node, and `j` and `k` move from node to node with no
  change to the key code.
- `key()` (`tui.go:871`): on `scGraph`, an action key (the keys that reach `m.action`) shows
  `the graph takes no action · esc goes back` and does nothing. `m.job` still holds the last job
  of the Jobs tab, so `action` must never run here.
- `restore()` (`tui.go:108`): when the saved screen is `scGraph`, or `Back` holds it, go back
  to `scJobs` with an empty `Back`, as for `scSettings`. The graph name is not saved.
- `escLabel()` (`view.go:453`) needs no change: `esc` goes back to `jobs`.
- `View()` (`view.go:39`) calls `viewGraph` for `scGraph`.

`viewGraph` builds the screen as the other list screens do (`viewJobs`, `view.go:925`):

1. A title line, such as `lifecycle:dev-cue  6 jobs · 8 handovers`, built by the same code as
   the title of `cue show`. Move that code to a shared function next to `flow.Graph`
   (`flow.Title(lc)`), and call it from `writeLifecycle` (`internal/cli/lifecycle.go:536-544`).
2. `listMark`, then the lines of `GraphLines(lc, m.data.jobs, m.w-1)`. The width leaves one
   column for the cursor gutter of `row()` (`view.go:743`).
3. The node line at `cur()` goes through `row(true, …)`. The other lines go through
   `row(false, …)`. The cursor therefore marks a node line only.
4. After `dock`, the detail block of the job of the selected node: `m.jobDetail(job)`
   (`view.go:1013`). A job that is not in `m.data.jobs` shows a block with its name and
   `not loaded`.

Scrolling reuses `layout` and `window` (`view.go:626`, `view.go:670`). `window` keeps only the
marked row in view, so the edge lines under a node at the bottom would hide. Make `window`
keep the lines that follow the marked row, up to the next row without a continuation mark, when
they fit. The view puts a continuation mark (a control character, stripped like `lowMark`) in
front of the kind and hand-over lines of the selected node. A test (below) fixes the result.

`load()` (`tui.go:382`) already fetches `GET /jobs` and `GET /lifecycles` on every screen, so
the counts refresh with the Jobs tab. Add the data of the selected job for `scGraph`, as for
`scJobs`: the `/why` ref, the checks, and the sources (`tui.go:389-443`). The selected job is
`lc.Stages[cur()].Job`. Share the code with the `scJobs` case, with no copy.

**Keys and the heading (`internal/tui/view.go`, `internal/tui/jobrows.go`).**

- `baseKeys()` for `scGraph` (`view.go:217`) has no action keys. Its navigation keys are
  `esc` (the `jobs` label), `?`, and `q`.
- `headKeys` (`jobrows.go:469`) lists `⏎ graph` first, as the primary key, for a lifecycle
  without an `Error`.
- `headDetail` (`jobrows.go:259`) shows a dim line `⏎ graph` in place of `flowLine`.
- Delete `flowLine` (`jobrows.go:293-332`) and `TestFlowLine` (`jobrows_test.go:299`).
- `helpText()` (`view.go:2056`): add `⏎` on a heading, and the keys of the graph screen, where
  the help lists the keys of each screen.

**Docs.**

- `README.md:147`: replace `` `⏎` does nothing on a heading.`` with `` `⏎` opens its graph, and
  `esc` goes back.``
- `docs/design.md`, the TUI paragraph (the text that starts `The TUI. The Jobs tab`): the detail
  block of a heading shows `⏎ graph` and the jobs that need you, in place of the flow in one
  line. Add the graph screen: how it opens and leaves, the one glyph rule through
  `flow.JobGlyph`, the colours (amber for `wait`, blue for `run`, the Jobs tab colours for the
  state glyphs, none for the rest), the cursor on node lines, the scroll, and the refresh with
  the Jobs tab.
- `docs/design.md`, the `cue show` text: nothing changes, except that the title moves to
  `flow.Title`.

**Drive script.** Add `test/drive/graph.txt` after `test/drive/lifecycle.txt`. It opens the
graph on the heading, takes shots at 80x24 and 100x30, moves to the last node (`build`) and
takes a shot, and presses `esc`.

### Security

No change. The graph screen reads four endpoints that the Jobs tab already reads, and it writes
nothing. The one new risk is that an action key acts on a stale `m.job`. The `key()` guard above
refuses it, and a test covers it (see "Tests"). The doc texts of the kinds come from gate
source, and `flow.Graph` already strips their control characters, so the screen draws no escape
sequence from a gate. The change adds no guard rule and no input to
`internal/guard/attacks_test.go`.

### Tests

**`internal/flow`** (`internal/flow/flow_test.go`)
- `TestJobGlyph`: the `paused` case gives `⏸` with `RolePaused`. The `calm` case gives `●` with
  `RoleGlyph`.
- Over every state of a `JobView` that the test builds, a glyph never has two roles, and a role
  has one style (see `internal/tui` below).
- `NodeLines` of the graph of `dev-cue` gives the six node lines, in stage order. A lifecycle
  with problems gives its stages' node lines, after the problem lines.
- `Title` gives `lifecycle:dev-cue  6 jobs · 8 handovers`, and no handover count for a
  lifecycle with a problem or an error.

**`internal/tui`**
- `graph_test.go`, `TestEveryRoleHasOneStyle`: the style table has an entry for each role
  constant of `internal/flow`, and the test fails for a role without one. The coloured roles are
  `glyph`, `paused`, `problem`, `wait`, and `run`, each with a different colour. The others
  render with no escape sequence.
- `TestJobGlyphUsesFlow`: for each state in `TestJobGlyph` of `internal/flow`, `ansi.Strip` of
  `jobGlyph` equals the glyph of `flow.JobGlyph`, and a running job shows `spinner()`.
- `view_test.go`, `TestGraphScreen`, on `devCueModel` (`jobrows_test.go:51`):
  - `⏎` on the heading sets `screen` to `scGraph`. `esc` goes back, and the cursor is on the
    heading.
  - `j` moves the cursor from node 1 to node 2. The cursor never rests on a kind line or an
    edge line: for each position of `cur()`, the line with `▌` is a node line.
  - The detail block shows the job of the selected node.
  - `⏎` on a node shows the note, and the screen stays. `p`, `u`, `n`, and `c` show the note
    and post nothing (a fake client that fails on any request).
  - `⏎` on a heading with an `Error` shows the note, and the screen stays on the Jobs tab.
  - `⏎` on a heading with `Problems` opens a graph with problem lines and no edges.
- `TestGraphScrolls`: at 80x24 the view has no more than `m.h` lines. With node 1 selected it
  shows `↓ N more`. With node 6 selected, `build` and its five kind lines and its edge line
  are all in view, and `↑ N more` shows.
- `TestGraphRefreshes`: replace `m.data.jobs` with a job that has one more running item, call
  `Update` with a `dataMsg`, and the count on the node changes.
- `TestRestoreDropsTheGraph`: a saved state with `Screen: scGraph`, and one with `Back`
  holding `scGraph`, restore to `scJobs` with an empty `Back`.
- `jobrows_test.go`: the heading detail block shows `⏎ graph`, and `headKeys` lists `⏎` first.
  `TestFlowLine` is gone.
- `drive_test.go`: `TestDrive` runs `test/drive/graph.txt` when `CUE_DRIVE_SCRIPT` names it. No
  code change is needed. The 80x24 and 100x30 shots go into the PR summary.
- `testdata/graph-80x24.golden` and `testdata/graph-100x30.golden`, written with the `-update`
  flag of `jobrows_test.go:20`, hold the plain text of the screen on `devCueModel`.

**`internal/cli`** (`internal/cli/jobs_test.go`)
- `TestShowLifecycleGraphMatchesTUI`: give one `LifecycleView` and one `JobView` list for
  `dev-cue` (with kinds, one running job, one waiting item, queued items, and a stuck item) to
  `writeLifecycle` and to `tui.GraphLines(lc, jobs, 80)`. Strip the styles of the second with
  `ansi.Strip`. The result is the same bytes as the graph lines of the first output, that is,
  its output without the title line and the `file` line. The view has no description, vars,
  secrets, or cwd, so the graph is the end of the output.
- `internal/cli/testdata/jobs/show-lifecycle.golden` stays as it is.

### Open questions

The open questions are on the decision page.
