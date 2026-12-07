# CUE-39: A board of tasks and what waits for you

This is slice 1: the board data in the daemon, `GET /board`, `cue board`, and the board line
of `cue show lifecycle:x`. Slice 2 (`CUE-39.2`) adds the Board tab of the TUI and the `merge`
kind in the inbox.

## Problem

One task of dev-cue goes through triage, up to three council stages, a spec, a build, and a
review. Each step is an item of another job. cue shows jobs, items, and runs, and no screen
shows a task across its jobs. The user asks the assistant "what the board looking like"
(3 times), "check inbox" (3 times), and "check what is stuck", and installed gh-dash on
2026-11-09 to avoid the GitHub UI (see the task).

The data exists. Every dev-cue gate sets the item `key` to the task ID
(`contrib/dev-cue/council.gate.ts:180`, `spec.gate.ts:215`, `triage.gate.ts:175`,
`build.gate.ts:178`, `review.gate.ts:289`). The store has the item status, the run, the PR
link (`Item.PRLink`, `Item.PRAt`, `internal/store/items.go:77`), and the end time. Nothing
joins them.

## Goal

- `cue board` prints, for each lifecycle, one row for each task, and a top section "Waits
  for you".
- `cue board --json` and `GET /board` give the same facts from one Go type, so slice 2 draws
  the same fields.
- `cue show lifecycle:x` adds one line that counts the tasks and points to `cue board`.
- No GitHub call. No new lifecycle field. An old lifecycle file and an old gate work
  unchanged.
- A person can check it: with the fixture of the tests, `cue board` prints the sample of
  `docs/specs/cue-39/ux.md` (with the words in "Design").

## Not in scope

- The TUI (slice 2): the Board tab, the key bar, the legend, the glyph `◊` in the screenshot
  font, and the `merge` kind in `GET /inbox`, `cue inbox`, and the header count.
- A merge from cue. The one action of a PR is its link.
- A new lifecycle field, or any change to `internal/job/lifecycle.go`. The decoder rejects
  unknown fields (`internal/job/lifecycle.go:111`), so a new field would break a downgrade.
- A change to a gate. A progress hook for `triage` and `spec-draft` (they have no PR link
  today, see "Open questions") is a later task.
- A setting for the 24 hours of done rows.

## Design

### The key

A task is all the items that share one `Item.Key` (UX decision 3). The board needs no
declaration.

- A lifecycle is **keyed** when at least one item of its jobs has a key that differs from the
  job's own default key. The default key is `job.KeyFor(nil)` (`internal/job/job.go:534`): the
  job name, or the rendered `limit.key`. An item whose key equals that value has no key of its
  own.
- A job that is not loaded has no default key. The board takes the job name for it.
- Items of jobs outside the lifecycle join a row when their key is a task key of the
  lifecycle (UX question 3; `review` and `auto-merge` are outside dev-cue, `dev-cue.lifecycle.yaml:3`).
  STAGE shows the job name for them.
- The column label comes from one constant: `TASK`. JSON has it as `key_label`. A lifecycle
  file gives no label, so the spec adds none.

### The model: `internal/daemon/board.go` (new)

```go
type Board struct{ Lifecycles []BoardLifecycle `json:"lifecycles"` }

type BoardLifecycle struct {
	Name     string      `json:"name"`
	KeyLabel string      `json:"key_label"`
	Keyed    bool        `json:"keyed"`
	Items    int         `json:"items"` // open and recent items of the lifecycle's jobs
	Jobs     int         `json:"jobs"`  // jobs that have such an item
	Error    string      `json:"error,omitempty"` // a broken lifecycle
	Waits    []BoardWait `json:"waits"`
	Rows     []BoardRow  `json:"rows"`
}
```

`BoardWait` has the fields `kind`, `glyph`, `task`, `job`, `stage`, `what`, `at`, `ref`,
`action`, `key`, `command`, `pr_link`, and `pr_seen_at`. `BoardRow` has `task`, `title`,
`stage`, `stages`, `status`, `run`, `pr_link`, `pr_seen_at`, `at`, and `done_at`. These are
the names of the UX document. `stages` is a list of `{job, status}`. Times are Unix seconds,
as in `InboxRow.At`. `waits` and `rows` are `[]`, never `null`.

A new method `func (d *Daemon) Board(lifecycle string, all bool, now time.Time) (Board, error)`
builds the view. `now` is a parameter so the tests fix the clock. It follows
`lifecycleViews` (`internal/daemon/lifecycle.go:201`): good lifecycles first, each sorted by
name, then broken ones. A broken lifecycle gives `Error` and no rows. An unknown name returns
`UnknownLifecycle` (`lifecycle.go:234`), which the route answers with 404, as the pause route
does (`api.go:449`).

**Which items.** A new store method `func (s *Store) BoardItems(jobs []string, since int64) ([]Item, error)`
in `internal/store/items.go` returns the items of the jobs that are open, or that ended at or
after `since`, in one query, and `Data` is part of each item. A second call,
`func (s *Store) ItemsByKeys(keys []string, since int64) ([]Item, error)`, returns the items of
other jobs with one of the keys (the first call gives the keys). `since` is `now` minus 24
hours, or 0 with `all`. Status `gone` and `dismissed` items are read, because the newest
item of a job decides (next paragraph), but they never make a row alone.

**One item for each job and task.** A task has several items in one job: the first item and
each revision (`triage.gate.ts:123`, `council.gate.ts:133`). Only the newest item of each
(job, key) pair counts, by `Updated`. If that item is `gone` or `dismissed`, the job has no
stage for the task. That is how a closed PR leaves the board (UX journey 2).

**A row.** For each task:

- `stages` has one entry for each job with a counted item, in lifecycle stage order, then
  the outside jobs by name. `status` is a word: `preparing`, `ready`, `running` (store
  `in_flight` and `started`), or `done`. `waiting`, `unsure`, and `stuck` items belong to
  `waits`, so they never show as a row status (see "No duplicate").
- `stage` is the first open stage. It is `<job> +N` in the UI when N more stages are open.
  JSON gives `stage` as the job name only and the UI adds the count from `stages`. With no
  open stage, `stage` is the job of the item that ended last.
- `status` and `run` are those of the item of `stage`. `run` is empty unless the item has a
  `RunID` and runs.
- `title` is `data.title` of the item when it is a string, else the item title without the
  leading `<key> `.
- `pr_link` and `pr_seen_at` are `PRLink` and `PRAt` of the counted item that has a link and
  the newest `PRAt`.
- `at` is `Updated` of the item of `stage`. The age column is `now - at`.
- A task is **done** when the newest item of every stage job with no `then` (the last stage)
  is `done` and no counted item is open. Then `done_at` is the `Ended` time of that item
  and the row has `status: done`. A done row is in `rows` for 24 hours after `done_at`, from
  the stored time, so a restart brings none back. With `all` it stays until the store
  prunes the item (`keep_runs`, 30 days by default, `internal/config/config.go:137`).
- Order of `rows`: open rows by `at`, newest first; then done rows by `done_at`, newest
  first.

**Waits.** `waits` is `d.Inbox()` (`internal/daemon/actions.go:515`) filtered to the
lifecycle, plus the `merge` entries. An inbox row is kept when its `Job` is a job of the
lifecycle, or when its item has a task key of the lifecycle. A row with no job (harness,
broken lifecycle) is dropped. The kinds are the inbox kinds. The row gets its `task` from the
item key: `item:` rows by the item, `run:` rows by the first question's item. A `hold` row has
no task, and shows `—`. A `hold` row has `at` of 0, because the store keeps no start time
of a hold. The age column shows `—`.

A **merge entry** is a stage PR that waits for the user (UX question 2). It exists when all
of these are true for a stage with `approve: merge` and a task key:

1. The newest item of the stage job is `done`.
2. That item has a `PRLink`.
3. No counted item with the same key exists in any job of the stage's `then` list.

Its `at` is `Ended` of the item, and `pr_seen_at` is its `PRAt`. `what` reads `PR #212
ready`; the number comes from the link by the new function `PRNumber(link string) string` in
`board.go` (it returns `""` when the link has no `/pull/<n>`, and then `what` reads `PR
ready`). An item with no `PRLink` gives an entry with `what` `no PR link`, an empty `command`,
and an empty `key`. The next gate check that adds an item of a stage in `then` removes the
entry. A closed PR makes the gate report the item gone, and the entry leaves.

A stage with `approve: review` (build) gives no merge entry: the store holds no review
verdict (the verdict is in `out/review.json` and on GitHub, `review.gate.ts:160`). See
"Decisions made" in the summary.

**The one action.** Each wait has one action, with the key of the inbox and the CLI command:

| kind | `action` | `key` | `command` |
|---|---|---|---|
| `needs_you` | `reply` | `r` | `cue reply run:<id>` |
| `stuck`, `unsure`, `ended_failed` | `retry` | `R` | `cue retry item:<id>` |
| `hold` | `clear hold` | `h` | `cue hold clear job:<name> <hold>` |
| `merge` | `open PR` | `o` | the PR link |
| any other kind | `open` | `⏎` | `cue show <ref>` |

`hold` takes its hold name from the text before `:` in `Detail` (`actions.go:567`).

**Glyph and order.** `glyph` is the character of the inbox row (`internal/tui/view.go:1589`):
`?`, `↻`, `~`, `!`, `▲`, `✗`; and `◊` for `merge`. It carries no colour. The sort of
`waits` follows the colour order of the heading: red (`stuck`, `hold`, `ended_failed`,
`leaked`, `reply_failed`, `invalid`, `lifecycle`), then amber (`merge`, `needs_you`), then
violet (`unsure`). Inside a colour the oldest `at` comes first, and `at` 0 comes last.

**No duplicate.** A task that has at least one entry in `waits` has no row in `rows`. A task
with two entries, such as a question and a PR, shows twice in `waits`. A `hold` entry has no
task, so it hides no row.

**The numbers of the header.** `tasks` is the count of distinct task keys on the board (rows
and wait entries); `wait` is `len(waits)`; `in flight` is the open rows; `done today` is the
done rows.
A helper `func (l BoardLifecycle) Counts() (tasks, waits, flight, done int)` gives them to the
CLI and to slice 2.

### The route: `internal/daemon/api.go`

`GET /board?lifecycle=<name>&all=1` answers `Board`. It follows `GET /lifecycles`
(`api.go:446`). It is read-only and it publishes no event. The route calls `d.Inbox()`
once per request. `Board` makes no network call and starts no process.

### The CLI: `internal/cli/board.go` (new)

`cue board [lifecycle:<name>] [--all] [--wide] [--json]`. `cmdBoard` is added to the switch
of `Main` (`internal/cli/cli.go:173`), and to the usage text (`cli.go:67-75` area).

- With no argument, it prints each lifecycle that has rows or waits. With none at all it
  prints `No lifecycle. A board shows the tasks of a lifecycle: see cue show lifecycle.`
- A lifecycle prints the header `<name> · 9 tasks · 4 wait for you · 4 in flight · 1 done
  today`, then the sections `WAITS FOR YOU`, `IN FLIGHT`, and `DONE IN THE LAST 24H`, each
  with a `tabwriter` table (`table()`, `cli.go:256`). A section with no rows is left out.
  The columns are those of the UX document. TITLE is cut at 40 characters unless `--wide`
  is set. `cue jobs` has no width detection, so the board adds none.
- Ages use `ago()` (`cli.go:300`). A PR fact prints its age: `PR #212 ready · seen 4m ago`.
- A keyless lifecycle prints `<name> · its items have no key, so cue cannot group them into
  tasks.` and `The gate of each stage sets the key of its items. <n> items in <m> jobs.`, then
  `WAITS FOR YOU`.
- A lifecycle with no task prints `<name> · 0 tasks` and `Nothing waits for you. Nothing is in
  flight.`
- The exit code is 0 for an empty board. It is 1 when the daemon is down (the text of
  `client.ErrNoDaemon`, `internal/client/client.go:28`, which the UX sample abbreviated) or
  when the lifecycle is unknown (`cue: no lifecycle "dev". Known: dev-cue`).
- A daemon that has no `/board` answers 404. The CLI prints `cue: this daemon is older than
  this cue and has no board. Restart it: cue daemon install`. This follows `getLifecycles`
  (`cli.go:388`).
- `--json` prints the `Board` value, with `waits` and `rows` as `[]`.

`cue show lifecycle:x` (`cli.go:789`) keeps `writeLifecycle` as it is, so the golden files
`show-lifecycle*.golden` do not change. After it prints, the `case "lifecycle"` branch calls
`GET /board?lifecycle=<name>` and prints one more line: `board  9 tasks · 4 wait for you · cue
board dev-cue`, or `board  none: the items have no key` for a keyless lifecycle. A 404 or an
error prints no line. `--json` output of `cue show lifecycle:x` does not change.

### docs/design.md

- "Control API" (`docs/design.md:1542`): add the row `GET /board?lifecycle=&all=` → `cue board
  [lifecycle:<name>] [--all]` → Board tab (slice 2).
- Add a short "Board" section after "Inbox": the key rule, the done window, the merge rule
  (with its limit), and that the board never calls GitHub.
- `README.md`: one line in the command list. The README rule that the TUI opens on the inbox
  stays until slice 2.

## Security

No change. The route is read-only and uses the control socket with its token and peer check.
It returns data that `GET /items` and `GET /inbox` already return (titles, item data fields
`title`, PR links). It adds no network call, no process, and no secret. The guard, the
policy, and the config do not change. Items from outside the lifecycle join a row only by
key, and the route does not filter by caller.

A PR link is shown as text. `cue board` prints it as received. The build checks that a
link with a control character is printed without it (`short()` and `oneLine()` follow the
rule of `cli.go`).

## Tests

- `internal/store/board_test.go` (new): `BoardItems` returns open items and items that ended
  after `since`, not older ones; `ItemsByKeys` returns items of other jobs by key.
- `internal/daemon/board_test.go` (new), with the fixture of `lifecycle_test.go:29`
  (`newLCFixture`) and a fixed `now`:
  - one task through all stages gives one row, the right `stage`, `status`, `run`, `pr_link`;
  - a revision item next to its first item: the newest decides;
  - a `gone` newest item removes the stage; a task with only `gone` items has no row;
  - parallel stages: `stage` is the first open one, and `stages` lists all;
  - a done task shows 23 hours after `done_at`, and not at 25; `all` shows it; a new `Daemon`
    over the same store gives the same rows;
  - a `merge` entry: done item with link and no `then` item; it leaves when a `then` item
    exists; with no link it reads `no PR link` and has no key; with `approve: review` there
    is none;
  - waits: a stuck item, a question, and a hold of a lifecycle job appear, the hold of
    another job does not, a row of an outside job with a task key does; the order is red, amber,
    violet, oldest first, `at` 0 last; the actions and commands of the table;
  - a keyless lifecycle (`Keyed` false) still lists its waits; a loaded job with `limit.key`
    counts as keyed only for a key unlike its default;
  - a broken lifecycle gives `Error` and no rows; an unknown name returns the
    `UnknownLifecycle` text.
  - `GET /board` through `getAPI` (`lifecycle_test.go:252`): 200 with the JSON fields, 404 for
    an unknown name, `waits` and `rows` as `[]` when empty.
- `internal/cli/board_test.go` (new) and `internal/cli/testdata/jobs/board-*.golden` (the
  `golden` helper, `golden_test.go:13`): the sample board, an empty board, a keyless board,
  `--wide`, the daemon-down text, an unknown lifecycle, a 404 from an old daemon, and the
  `--json` fields. A PR link with a control character prints clean.
- `internal/cli/lifecycle_cmd_test.go`: the `board` line of `cue show lifecycle:x`, and no
  line on a 404; the existing golden files do not change.
- `PRNumber`: a link with and without `/pull/<n>`, and a trailing slash or query.
- `test/e2e.sh`: no change. The board has no daemon path that the unit tests miss.

## Open questions

1. **A merge entry for a stage that waits for sibling stages.** `council-prd`, `council-ux`,
   and `council-engineering` each have `then: [spec-draft]` (`dev-cue.lifecycle.yaml:21-29`).
   `spec-draft` may wait for all three, so after the user merges one council PR the entry
   stays until `spec-draft` starts. The rule cannot see a merge. Suggest: accept it for this
   slice. The entry shows `seen by the gate <age> ago`, so the user sees that the fact is old.
   A later task can make the gate report the merge in its item data.
2. **`triage` and `spec-draft` items have no PR link.** Only the council and build gates have
   a progress hook (`council.gate.ts`, `build.gate.ts`). Their merge entries read `no PR
   link` and have no action. Suggest: accept it now, and add a progress hook to the two
   gates in a separate task.
3. **The review verdict is not in the store**, so a build PR gets no merge entry (UX
   question 5). Suggest: a later task adds the verdict to the `review` item data. Until then,
   a done build task leaves the board after 24 hours although its PR may be open.
4. **The `hold` age.** The store keeps no start time of a hold, so a hold shows `—` and sorts
   last in its colour. Suggest: accept it.
