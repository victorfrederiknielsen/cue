# UX: A board of tasks and what waits for you (CUE-39)

There is no PRD for this task. The task file is the source of the requirements. Each journey step names the task bullet that it serves:

- **T-row**: one row for each piece of work, grouped by the key that its items share.
- **T-cells**: the row shows the stage, the status, the run, the PR, and the age.
- **T-wait**: a top section "waits for you", with the one action for each entry.
- **T-done**: done rows leave after a short time.
- **T-where**: the board is in the TUI and in the CLI.

## What you get, in one page

The **board** shows the work of a lifecycle as one row for each **task**. A task is all the items that share one item key. For dev-cue, the key is the task ID, such as `CUE-39`. The top section, **Waits for you**, lists each thing that only you can move: a question, a stuck item, a hold, and a PR that waits for your merge. Each entry names its one action and its key.

| You do | You see |
|---|---|
| Open the TUI and press `tab` twice, or `⏎` on the `dev-cue` heading | The **Board** tab: Waits for you, then In flight, then the tasks done in the last 24 hours. |
| Select a "merge" entry and press `o` | The PR opens in the browser. You merge it on GitHub. |
| Select a question and press `r` | The reply form, as in the inbox. |
| Run `cue board` | The same two sections as text, with a command or a link in place of each key. |
| Run `cue board --json` | The same rows and fields as the TUI, from one type. |
| Run `cue show lifecycle:dev-cue` | The declaration, as today, plus one line: `board  9 tasks · 4 wait for you · cue board dev-cue`. |

Decisions, with the reason for each:

1. **A third top-level tab, Board.** It is not the Jobs tab grouped another way. A Jobs row is a job, and a Board row is a task. If one list mixes them, `⏎`, `p`, and `u` get two meanings (`p` and `u` on a heading act on the lifecycle, `internal/tui/tui.go:957`). `tab` keeps its one meaning, "the next tab". Its cycle (`tui.go:853-859`) grows from two tabs to three. `⏎` on a lifecycle heading switches to the Board tab. Today that key prints "nothing to open" (`tui.go:920-922`), and CUE-16 kept the slot for "open a lifecycle". The Board tab shows only when at least one lifecycle is loaded. Without one, the tab line prints the same bytes as today.
2. **Waits for you is the inbox, filtered to the lifecycle.** README:166 says that ranking by what needs you is the inbox's job. All four personas agreed that a second list would drift from the first. The section reuses `Daemon.Inbox()` (`internal/daemon/actions.go:479`), its kinds, and its glyphs (`internal/tui/view.go:1530-1553`). It adds one inbox kind, **merge**: a stage PR that waits for you. The kind also shows in `i` and in `cue inbox`, so the header count `◆ n in inbox` stays true.
3. **The key exists already.** Every dev-cue gate sets the item `key` to the task ID (`contrib/dev-cue/council.gate.ts:171`, `build.gate.ts:170`, and the triage, spec, and review gates). The board groups by `Item.Key`. dev-cue needs no new lifecycle field. A new field in the lifecycle file would break a downgrade: the decoder rejects unknown fields (`internal/job/lifecycle.go:111`). The spec decides whether another lifecycle needs an optional field.
4. **`cue board` is the command, and `cue show lifecycle:x` points to it.** The task names `cue board`, and the user asks for "the board". `cue show` stays the declaration. The maintainer asked for no `cue board` (see Open question 4).
5. **No merge from cue.** The one action for a PR is `o`, which opens it. A merge from cue would be a new network call and a new guard question. The plan forbids a GitHub call from the daemon.

## Journeys

### 1. The user asks "what is stuck or waiting?" (T-wait, T-where)

1. The user opens the TUI. When something needs the user, it opens on the inbox, as today (README:134). Open question 1 asks whether it opens on the Board instead.
2. The user presses `tab` until the Board tab shows (screen 1). The Waits for you section is at the top, and it never scrolls away at 80x24.
3. The user reads each entry: the glyph, the kind, the task, the stage, what waits, the action, and the age.
4. The user selects an entry. The key bar shows its one action in bold, and the detail block says what the action does.
5. The user presses the key. The entry leaves the section on the next refresh, and the cursor moves to the next entry, as in the inbox.

Failure paths:

- The daemon is down. The TUI shows `✗ daemon not running`, as today (`view.go:148`, `:607`).
- The daemon restarts. The lifecycles load in the next step (`internal/daemon/lifecycle.go:131`). Until then, the tab shows `loading lifecycles`, not an empty board.
- The items of a lifecycle have no key. The tab shows screen 3.

### 2. The user merges a stage PR (T-wait)

1. The user selects a `◊ merge` entry, such as `CUE-37  council-prd  PR #212 ready`.
2. The detail block says `merge the PR to approve the prd; council-ux starts after it`, and how old the PR fact is: `seen by the gate 4m ago`.
3. The user presses `o`. The PR opens in the browser. The user merges it on GitHub.
4. On the next gate check, the item of the next stage appears. The entry leaves Waits for you, and the task row shows the next stage.

Failure paths:

- The gate has not checked since the merge. The entry stays, and its age line says `seen by the gate 32m ago`. The board never shows a PR fact without its age.
- The item has no PR link. The entry reads `no PR link` and has no `o` key.
- The user closes the PR. That rejects the step (`contrib/dev-cue/README.md:4`). The gate reports the item gone, and the entry leaves.

### 3. The user answers, retries, or clears a hold from the board (T-wait)

1. A question entry has `r reply`. A stuck or unsure entry has `R retry`. A hold has `h clear hold`. Each key opens the same form and asks the same confirm as in the inbox (`tui.go:1018`, `:1123`, `:1139`).
2. `d` dismisses a question, a stuck item, or an unsure item, as in the inbox (`tui.go:1129`). A dismiss has no undo. A merge entry has no `d`: it leaves when the PR merges or closes.

### 4. The user checks the board from a terminal (T-where)

1. The user runs `cue board`. cue prints the same sections and rows as the TUI.
2. Each action is a command to paste, or the PR link.
3. A script runs `cue board --json` and gets the same fields under the same names.

### 5. The user looks for a task that finished (T-done)

1. A task is done when the last stage of the lifecycle (a stage with no `then`) is done and nothing of the task waits.
2. The row stays on the board, dim with `✓`, for 24 hours after its last item ended. The time comes from the stored end time, so a restart does not bring a row back.
3. After 24 hours, the row leaves the TUI. `cue board --all` shows it until the store prunes its items (`keep_runs`, `internal/daemon/daemon.go:652`). In the TUI, the job's Items tab shows the items, as today.

## Commands

### `cue board [lifecycle:<name>]`

With no argument, it prints each lifecycle that has rows. Columns drop out whole when the terminal is narrow, as in `cue jobs`.

```
$ cue board
dev-cue · 9 tasks · 4 wait for you · 4 in flight · 1 done today

WAITS FOR YOU
KIND      TASK    STAGE        WHAT                         AGE  ACTION
stuck     CUE-33  spec-draft   gate failed 3 times          1d   cue retry item:p3x9a
hold      —       build        budget $5.02 of $5           3h   cue hold clear job:build budget
merge     CUE-37  council-prd  PR #212 ready · seen 4m ago  2h   https://github.com/victorfrederiknielsen/cue/pull/212
question  CUE-41  council-ux   Which tab owns the board?    12m  cue reply run:rk2m1

IN FLIGHT
TASK    STAGE         STATUS   RUN    PR    AGE  TITLE
CUE-39  council-ux    running  rfbr7  #231  12m  A board of tasks and what waits for you
CUE-40  triage        ready    —      —     3m   Retry a gate from the inbox
CUE-38  build         queued   —      #229  40m  Show the cost of a lifecycle
CUE-35  council-engi  started  rq7d2  #227  1h   Stop a run from the CLI

DONE IN THE LAST 24H
CUE-30  build         done     —      #201  4h   Settings for one job
```

- `--json` prints `{"lifecycles": [{"name", "key_label", "waits": [...], "rows": [...]}]}`. Each entry of `waits` has `kind`, `glyph`, `task`, `job`, `stage`, `what`, `at`, `ref`, `action`, `key`, `command`, `pr_link`, `pr_seen_at`. Each entry of `rows` has `task`, `title`, `stage`, `stages`, `status`, `run`, `pr_link`, `pr_seen_at`, `at`, `done_at`. The TUI renders the same type, so parity holds by construction.
- `--all` adds the done rows older than 24 hours.
- Exit code 0 in every case below, also for an empty board. Exit code 1 only when the daemon is down or the lifecycle is unknown.

### Empty boards and errors

```
$ cue board
No lifecycle. A board shows the tasks of a lifecycle: see cue show lifecycle.

$ cue board lifecycle:dev-cue
dev-cue · 0 tasks
Nothing waits for you. Nothing is in flight.

$ cue board lifecycle:dev-cue
dev-cue · its items have no key, so cue cannot group them into tasks.
The gate of each stage sets the key of its items. 14 items in 6 jobs.

$ cue board lifecycle:dev
cue: no lifecycle "dev". Known: dev-cue

$ cue board
cue: the cue daemon is not running. Start it with: cue daemon start
```

The daemon-down text is the one that the CLI prints today. The spec takes the exact string from the code.

### `cue show lifecycle:<name>`

It prints the declaration, as today (`internal/cli/lifecycle.go:530-607`). It adds one line after the stages: `board  9 tasks · 4 wait for you · cue board dev-cue`. With no key, the line reads `board  none: the items have no key`.

## Screens

The screens use sample data. The lifecycle is `dev-cue`. Colours: `!`, `▲`, and `✗` are red; `?`, `◊`, and the `· 4 wait` count are amber; `~` is violet; the spinner and `running` are blue; `✓` and done rows are dim. The `▌` bar marks the selected row. The prototype prints these screens; the images below come from it.

### Screen 1. The Board tab, a merge entry selected (80x24)

```
cue  8 jobs · 1/4 running · 2 queued                             ◆ 4 in inbox  i
────────────────────────────────────────────────────────────────────────────────
 Jobs   Runs · 1 running   [Board] · 4 wait

 Waits for you
   KIND      TASK    STAGE         WHAT                          ACTION      AGE
 ! stuck     CUE-33  spec-draft    gate failed 3 times           R retry      1d
 ▲ hold      —       build         budget $5.02 of $5            h clear      3h
▌◊ merge     CUE-37  council-prd   PR #212 ready                 o open PR    2h
 ? question  CUE-41  council-ux    Which tab owns the board?     r reply     12m

 In flight
   TASK    STAGE         STATUS    RUN     PR     TITLE                      AGE
 ⠋ CUE-39  council-ux    running   rfbr7   #231   A board of tasks and wh…   12m
 ○ CUE-40  triage        ready     —       —      Retry a gate from the i…    3m
 ○ CUE-38  build         queued    —       #229   Show the cost of a life…   40m
 ⠋ CUE-35  council-engi… started   rq7d2   #227   Stop a run from the CLI     1h
 ✓ CUE-30  build         done      —       #201   Settings for one job        4h
 CUE-37 Explain a hold in the inbox
 council-prd · PR #212 · seen by the gate 4m ago · item:k2j9x
   ◊ merge the PR to approve the prd; council-ux starts after it

────────────────────────────────────────────────────────────────────────────────
[o] open PR  [⏎] open run     tab jobs  i inbox  ? keys
```


What a person reads here:

- **Order.** Waits for you sorts by the glyph order that the heading already uses (CUE-16): red first, then amber, then violet. Inside a colour, the oldest first. The oldest wait blocks the flow the longest. So the red stuck and hold rows come before the amber merge and question rows.
- **No duplicate.** A task with an entry in Waits for you does not also show in In flight. A task with two entries, such as a question and a PR, shows twice.
- **Space.** Waits for you keeps at most 6 rows at 80x24. A seventh adds the line `+3 more · i opens the inbox`. In flight takes the rest and scrolls. The selected row always stays in view.
- **Parallel stages.** One task has one row. When several stages are open, STAGE shows the first and a count: `council-prd +2`.
- **Width.** At 80 columns, TITLE is cut first. Under 72 columns, TITLE and RUN drop out whole.

### Screen 2. A task of In flight selected (80x24)

The key bar follows the row, as today. A running task shows `[⏎] open run  [a] attach  [L] logs`. A ready task shows `[⏎] open job`. The detail block lists each stage of the task with its item status, one line: `triage ✓ · council-prd ✓ · council-ux ⠋ · council-engineering ✓ · spec-draft –`.

### Screen 3. The lifecycle has no key (80x24)

```
cue  8 jobs · 0/4 running                                        ◆ 1 in inbox  i
────────────────────────────────────────────────────────────────────────────────
 Jobs   Runs   [Board]

 dev-cue: its items have no key, so cue cannot group them into tasks.
 The gate of each stage sets the key of its items. 14 items in 6 jobs.

 Waits for you
   KIND      TASK    STAGE         WHAT                          ACTION      AGE
▌? question  —       council-ux    Which tab owns the board?     r reply     12m

 Which tab owns the board?
 council-ux · run:rk2m1
   ? reply sends your answer to the run, as in the inbox

────────────────────────────────────────────────────────────────────────────────
[r] reply  [d] dismiss  [⏎] open run     tab jobs  i inbox  ? keys
```


Waits for you still works: it is the inbox, filtered to the lifecycle's jobs. Only the task rows need the key.

### Screen 4. Nothing waits (80x24)

When something is in flight, the section title reads `Waits for you · nothing`, dim, on one line, and In flight moves up. With no task at all, the tab shows one line, and the key bar shows only the keys that work:

```
cue  8 jobs                                                          inbox empty
────────────────────────────────────────────────────────────────────────────────
 Jobs   Runs   [Board]

 Nothing waits for you. Nothing is in flight in dev-cue.

────────────────────────────────────────────────────────────────────────────────
tab jobs  ? keys
```


### At 100x30

The layout does not change. TITLE gets the extra columns, and Waits for you keeps up to 8 rows.

## Words

| Term | Meaning | Never say |
|---|---|---|
| board | the view of the tasks of a lifecycle | dashboard, kanban |
| task | the items of a lifecycle that share one item key; the column label comes from the lifecycle (dev-cue: `TASK`) | ticket, card, work |
| waits for you | an inbox row of a lifecycle job, or a stage PR to merge | pending, blocked |
| merge | the inbox kind for a stage PR whose `approve` is `merge` and that waits for you | approve (as a kind) |
| in flight | a task that has an open item and nothing that waits for you | active, running |
| stuck | the item status `stuck` (`internal/store/items.go:20`), and only that | idle, blocked |
| done | a task whose last stage is done and that has nothing open | finished, closed |

The user's "what is stuck" also means "nothing moved". The board shows that as the age in AGE, not as the word "stuck".

## Rules check

- **One meaning per key.** `tab` is "the next tab". `⏎` is "open": on a heading, it opens the Board tab; on a row, the run, as on every list. `r`, `R`, `h`, and `d` keep their inbox meaning. `o` is new, with one meaning: open the PR link of the selected row. No other screen uses `o`.
- **One meaning per glyph and colour.** One new glyph: amber `◊`, "a PR waits for your merge". Amber keeps "waits for you". `◆` stays "the inbox count" and `?` stays "a question". `↑` stays "more above". The legend (`view.go:1944`) lists `◊`. The screenshot font has only the runes that the TUI source uses today (`internal/shot/gen/main.go:85-112`), so `font.bin` has no `◊` yet. The build runs the generator in `internal/shot/gen` again, and the generator says on stderr when Go Mono lacks a rune. Until then, a screenshot with `◊` fails the glyph check (`internal/shot/atlas.go:94`). The prototype's screens show this: the snapshot reports `no glyph: U+25CA`. Any new glyph has the same step.
- **Key bar.** It lists only the keys that act on the selected row. A merge row has no `d`.
- **Detail block.** It sits at the bottom, above the tooltip line and the keys. It shows what the row does not: the full title, the PR fact and its age, and what the action does.
- **Width.** No line is wider than the screen. Columns drop out whole, and the selected row stays in view.
- **No regression.** Without a lifecycle, the tab line and every other screen print the same bytes as today. The golden tests `jobs-80x24.golden` and `jobs-100x30.golden` stay.

## Prototype

The prototype is on the branch `cue/CUE-39-ux-proto`. It runs with mock data and no daemon. The PR says how to start it. It shows screens 1, 3, and 4: the Board tab with its two sections, the keys of each row, the empty board, and the board with no key. It leaves out the daemon, the API, `cue board`, the real gate data, and the refresh after an action. A key press shows the flash text of the real action and changes nothing. `-snapshot 80x24` prints one frame and exits; the screens in this document come from it.

Two known defects of the prototype, which the build fixes:

- A cut STAGE cell, such as `council-engin…`, leaves no space before STATUS. The build keeps one space between columns.
- The image of screen 1 may show as text only, because `font.bin` has no `◊` yet (see Rules check).

## Open questions

1. **Does the TUI open on the Board tab when something waits?** Today it opens on the inbox (README:134). The glanceable goal ("no key press") needs the Board on the first screen. Suggest: yes, when a lifecycle is loaded. Its top section is the inbox rows, so the rule "open on what needs you" still holds. Change the README rule.
2. **Where does "a PR waits for your merge" come from?** No gate reports PR state today, and the daemon makes no GitHub call. Suggest: the spec derives it from the store. A stage item with `approve: merge` is done, has a `PRLink` (`internal/store/items.go:77`), and no item of a stage in its `then` has the same key yet. Its age is `LastSeen` of the item. If that is not enough, the gate adds a field in its item data.
3. **Do items of jobs outside the lifecycle join the task row?** `review` and `auto-merge` are outside dev-cue (`dev-cue.lifecycle.yaml:3`), but their asks name the task. Suggest: yes. A row takes every item with its key from every job. STAGE shows the job name for such an item.
4. **Keep `cue board`, or only `cue show lifecycle:x`?** The maintainer asked for no new command: one CLI surface, fewer golden tests. Suggest: keep `cue board`, because the task names it and the user asks for "the board". `cue show` points to it.
5. **A build PR with `approve: review`.** The `review` job approves, and `auto-merge` merges, but `auto-merge` is paused by default. Suggest: when `auto-merge` is paused, the build PR is a `merge` entry after the review approves. The spec checks the data for this.
6. **Is 24 hours right for done rows?** Suggest: yes, fixed, with no setting. The spec checks that it is shorter than the default `keep_runs`.
