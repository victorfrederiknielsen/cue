# UX: Group jobs into a lifecycle (CUE-16)

There is no PRD for this task. The task file is the requirement source. Each journey step names the task bullet that it serves: **T-share** (share values), **T-flow** (name stages and handovers), **T-graph** (show as a graph), **T-cmd** (act on a whole lifecycle).

## What you get, in one page

A **lifecycle** is a file that names a group of jobs, in order. cue shows the group as one heading row in the TUI and one table in `cue jobs`. You can pause, resume, and install the group with one command.

| You do | You see |
|---|---|
| Open the TUI Jobs tab | A `dev-cue` heading row. Its six jobs sit under it, in stage order, each with its own state. Jobs outside the lifecycle follow, unchanged. |
| Select the heading | The detail block draws the flow in one line and names the jobs that need you. |
| Press `p` or `u` on the heading | The whole group pauses or resumes. The flash line says how many jobs changed. |
| Run `cue jobs` | One table for the lifecycle, with a `NEXT` column. One table for the other jobs, as today. |
| Run `cue pause lifecycle:dev-cue` | One line per job, then totals and the undo command. |
| Run `cue show job:council-ux` | Each shared value, with the file it comes from. |

What does **not** change: no new key, glyph, or colour in the TUI. A job outside any lifecycle keeps its row and its columns. With no lifecycle file at all, `cue jobs` prints the same bytes as today. A lifecycle shares `vars`, secrets, `cwd`, and setup. It never shares policy. Each job keeps its own policy and its own guard. One job belongs to at most one lifecycle. The TUI graph is a later task. The declaration holds all that it needs.

### How faithful the screens are

The screens below are drawn by hand from the render code. They are not captured from a run. Each one has the real 80x24 frame: the header, the rule, the tab line, the column header, the selection bar, the detail block at the bottom, the tooltip line, and the key bar. Real colours are listed under each screen, because plain text loses them. A reviewer who wants to try the design, not read it, needs the prototype. A revision cannot build one. See "Prototype" and decision 1.

## Screens

All screens use sample data. The lifecycle is `dev-cue`. Its jobs are in these states: `triage` has 2 queued items, `council-prd` runs, `council-ux` waits for you, `council-engineering` is idle, `spec-draft` is paused, and `build` holds a budget stop. `backup` is a job outside the lifecycle.

### Screen 1. Today, for comparison (no lifecycle)

This is the same Jobs tab as today, with the same jobs. Nothing here changes after this task for a job with no lifecycle.

```
cue  7 jobs · 1/4 running · 2 queued                             ◆ 1 in inbox  i
────────────────────────────────────────────────────────────────────────────────
 [Jobs]   Runs · 1 running

   JOB                  TRIGGER              STATE
▌● triage               every 30m + webhook  2 queued · next in 12m
 ⠋ council-prd          every 30m + webhook  running
 ? council-ux           every 30m + webhook  waits for you
 ● council-engineering  every 30m + webhook  next in 12m
 ⏸ spec-draft           every 30m + webhook  paused
 ▲ build                every 30m + webhook  budget hold
 ● backup               every 1h             next in 41m




 triage
 every 30m + webhook · kit gate · last check 4m ago · normal priority
   2 queued: waiting for a slot
   4m ago   items   1 item

────────────────────────────────────────────────────────────────────────────────
[n] run now  [c] check  [p] pause  [⏎] open     tab runs  s stats  ? keys
```

The seven jobs have no order and no link. A person must know that `triage` feeds `council-prd`.

### Screen 2. With the lifecycle, heading selected

```
cue  7 jobs · 1/4 running · 2 queued                             ◆ 1 in inbox  i
────────────────────────────────────────────────────────────────────────────────
 [Jobs]   Runs · 1 running

   JOB                    TRIGGER              STATE
▌▲ dev-cue                6 jobs               1 hold · 1 paused
 ●   triage               every 30m + webhook  2 queued · next in 12m
 ⠋   council-prd          every 30m + webhook  running
 ?   council-ux           every 30m + webhook  waits for you
 ●   council-engineering  every 30m + webhook  next in 12m
 ⏸   spec-draft           every 30m + webhook  paused
 ▲   build                every 30m + webhook  budget hold
 ● backup                 every 1h             next in 41m




 dev-cue
 lifecycle · 6 jobs · $6.05 today
   triage → council-prd, council-ux, council-engineering → spec-draft → build
   ▲ build budget hold · ⏸ spec-draft paused · ? council-ux waits for you

────────────────────────────────────────────────────────────────────────────────
[p] pause lifecycle  [u] resume lifecycle     tab runs  s stats  ? keys
```

What a person reads here:

- **Colours.** `▲` is red. `⏸` is dim, and a paused row is dim. `?` and `waits for you` are amber. The spinner and `running` are blue. `●` is green. The `▌` bar and its row take the selection colour. The heading name `dev-cue` is bold, as every detail title is. `◆ 1 in inbox` is amber.
- **The heading glyph** is the worst glyph of its jobs, in the order that the TUI uses today: `▲` for a hold, then `⏸` only if every job is paused, then `?`, then the spinner, then `●`. It is red `▲` here because `build` holds a stop.
- **The heading cells.** TRIGGER holds the job count. STATE counts the exceptions in words that the TUI already uses.
- **The order.** The group comes first. The jobs outside any lifecycle follow, in today's order.
- **The key bar.** `p` and `u` act on the lifecycle, and the labels say so. `u` shows only when a job is paused, and `p` only when one is not. Here both show. `P` and `U` keep their meaning: all jobs. There is no `⏎` on the heading, because opening a lifecycle is the graph, a later task.
- **No tooltip** on the heading. The tooltip line is empty, and the detail block already fills the row.
- **No fold.** The list is flat, and the filter works as today.

### Screen 3. A job of the lifecycle selected

```
cue  7 jobs · 1/4 running · 3 queued                             ◆ 1 in inbox  i
────────────────────────────────────────────────────────────────────────────────
 [Jobs]   Runs · 1 running

   JOB                    TRIGGER              STATE
 ▲ dev-cue                6 jobs               1 hold · 1 paused
 ●   triage               every 30m + webhook  2 queued · next in 12m
 ⠋   council-prd          every 30m + webhook  running
▌?   council-ux           every 30m + webhook  waits for you
 ●   council-engineering  every 30m + webhook  next in 12m
 ⏸   spec-draft           every 30m + webhook  paused
 ▲   build                every 30m + webhook  budget hold
 ● backup                 every 1h             next in 41m




 council-ux
 every 30m + webhook · kit gate · last check 4m ago · normal priority
   after merge → spec-draft · stage 3 of 6 in dev-cue
   dev-cue gives repo, clone, branch, cwd · own: stage, prototype
   4m ago   items   1 item

────────────────────────────────────────────────────────────────────────────────
[n] run now  [c] check  [p] pause  [⏎] open     tab runs  s stats  ? keys
```

A job row, its key bar, and its detail block are today's. The body gains two lines: the handover, and the sources of the values. A job that overrides a shared value says so in the second line: `branch overrides dev-cue (main)`. The key bar follows the state of the job, as today: a paused job shows `[u] resume  [n] run once  [⏎] open`, and a held job such as `build` shows `[h] clear hold  [e] edit  [⏎] open`.

### Screen 4. After `p` on the heading

The operator pressed `p` on the heading in screen 2. `council-prd` has a run, and the run keeps going. Every job is now paused, so `u` is the only lifecycle key.

```
cue  7 jobs · 1/4 running · 2 queued                             ◆ 1 in inbox  i
────────────────────────────────────────────────────────────────────────────────
 [Jobs]   Runs · 1 running

   JOB                    TRIGGER              STATE
▌▲ dev-cue                6 jobs               1 hold · 6 paused
 ⏸   triage               every 30m + webhook  paused
 ⏸   council-prd          every 30m + webhook  paused
 ⏸   council-ux           every 30m + webhook  paused
 ⏸   council-engineering  every 30m + webhook  paused
 ⏸   spec-draft           every 30m + webhook  paused
 ▲   build                every 30m + webhook  paused · budget hold
 ● backup                 every 1h             next in 41m




 dev-cue
 lifecycle · 6 jobs · $6.05 today
   triage → council-prd, council-ux, council-engineering → spec-draft → build
   ▲ build budget hold · all other jobs paused · run:rjqk5 keeps going
✓ paused 6 jobs of dev-cue · 1 run keeps going
────────────────────────────────────────────────────────────────────────────────
[u] resume lifecycle     tab runs  s stats  ? keys
```

The flash line takes the place of the tooltip for 8 seconds, as today. Its `✓` is green. The paused rows are dim, except `build`: a row with a hold is not dimmed, as today. `backup` is not touched.

### Screen 5. At 100x30: what changes

The layout does not change. At 100 columns `LAST RUN` and `TODAY` fit, as they do today. The heading shows the sum of the cost in `TODAY` and no last run.

```
   JOB                    TRIGGER              STATE                   LAST RUN    TODAY
▌▲ dev-cue                6 jobs               1 hold · 1 paused                   $6.05
 ●   triage               every 30m + webhook  2 queued · next in 12m  ✓ 12m ago   $0.12 of $5
 ⠋   council-prd          every 30m + webhook  running                 ✓ 2h ago    $0.61 of $5
 ?   council-ux           every 30m + webhook  waits for you           ✓ 1h ago    $0.30 of $5
 ●   council-engineering  every 30m + webhook  next in 12m             ✓ 1d ago    $0.00 of $5
 ⏸   spec-draft           every 30m + webhook  paused                  ✓ 5h ago    $0.00 of $5
 ▲   build                every 30m + webhook  budget hold             ✗ 20m ago   $5.02 of $5
```

### Screen 6. The lifecycle file is broken

A job must not run without its shared `vars`, secrets, and `cwd`. So while the lifecycle file fails to parse, each job that it lists carries a condition named `lifecycle` and does not start. cue already shows a job condition as a red `▲` and the condition name in STATE. This adds no new display for the rows. Two facts about the daemon change the build. Nothing sets a `lifecycle` condition today, and a condition only displays today: the daemon does not check it before it starts a job. So the build adds a start-path check for this condition, and keeps the condition after a restart. Today each condition also makes one inbox row, so six held jobs would raise the header from `1 in inbox` to `7`. The build must raise one inbox row for the lifecycle, with the file and the line. A job that no lifecycle file lists is not affected.

```
   JOB                    TRIGGER              STATE
▌▲ dev-cue                6 jobs               6 lifecycle
 ▲   triage               every 30m + webhook  lifecycle
 ▲   council-prd          every 30m + webhook  lifecycle
 ▲   council-ux           every 30m + webhook  lifecycle
 ▲   council-engineering  every 30m + webhook  lifecycle
 ▲   spec-draft           every 30m + webhook  lifecycle
 ▲   build                every 30m + webhook  lifecycle
 ...
 dev-cue
 lifecycle · 6 jobs
   ▲ lifecycle: dev-cue.yaml line 7: cannot parse; the jobs stay held
```

## Terminal

Each block is one session. The prompt is `$`. The columns, their order, and the padding of today's `cue jobs` stay. New text is the heading line, the stage number in the JOB cell, and the `NEXT` column.

### `cue jobs`

```
$ cue jobs
LIFECYCLE dev-cue · 6 jobs · 1 hold · 1 paused · 3 queued · $6.05 today
JOB                    TRIGGER              GATE  MODE     STATE    RUNNING    QUEUED  TODAY    NEXT
1 triage               every 30m + webhook  kit   auto·0↗  active   —          2       $0.12/5  merge → council-prd +2
2 council-prd          every 30m + webhook  kit   auto·0↗  active   run:rjqk5  —       $0.61/5  merge → spec-draft
3 council-ux           every 30m + webhook  kit   auto·0↗  active   —          —       $0.30/5  merge → spec-draft
4 council-engineering  every 30m + webhook  kit   auto·0↗  active   —          —       $0.00/5  merge → spec-draft
5 spec-draft           every 30m + webhook  kit   auto·0↗  paused   —          —       $0.00/5  merge → build
6 build                every 30m + webhook  kit   auto·0↗  ▲budget  —          —       $5.02/5  review → —

JOB     TRIGGER   GATE  MODE     STATE   RUNNING  QUEUED  TODAY
backup  every 1h  none  read·0↗  active  —        —       $0.00/5
```

- Jobs appear in stage order. Several targets show as the first and `+n`.
- `--wide` keeps `DESCRIPTION` last, after `NEXT`.
- `--json` adds a `lifecycle` field and a `stage` field to each job. A job outside any lifecycle has neither field.
- `QUEUED` keeps today's meaning. Items that wait for an approval are not counted (question 2).
- With no lifecycle file in the install, the output is the same bytes as today. With a lifecycle file, the jobs outside it print as a second table with its own header and widths. That is new text (question 5).

### `cue pause` and `cue resume`

```
$ cue pause lifecycle:dev-cue
pause lifecycle:dev-cue · 6 jobs
  job:triage               paused
  job:council-prd          paused · run:rjqk5 keeps going
  job:council-ux           paused
  job:council-engineering  paused
  job:spec-draft           already paused
  job:build                paused
5 paused · 1 already paused · 1 run keeps going
undo with: cue resume lifecycle:dev-cue

$ cue resume lifecycle:dev-cue
resume lifecycle:dev-cue · 6 jobs
  job:triage               resumed
  job:council-prd          resumed
  job:council-ux           resumed
  job:council-engineering  resumed
  job:spec-draft           resumed
  job:build                stays ▲budget · clear it with: cue hold clear job:build budget
5 resumed · 1 held
```

- The daemon returns one result per job. It does not promise all or nothing: the store pauses job by job today, with no transaction. A failure on one job prints on its line, and the other jobs keep their result. A second call prints `already paused`. The pause is stored with each job, so it survives a restart.
- **Pause marker (decided).** `pause lifecycle:` stores the reason `lifecycle:dev-cue` with each job that it pauses. `resume lifecycle:` resumes only jobs with that reason. A job that a person paused by hand prints `job:x  stays paused (paused by hand) · resume it with: cue resume job:x`. The new resume must also reset the next check time, as the single-job resume does.
- A budget or failure hold stays, and the line says how to clear it.
- `--over-budget` works as for one job, and for a lifecycle it applies to jobs whose hold it clears. `--all` keeps its meaning: every job.
- When the daemon is down, the CLI prints today's error and changes nothing.
- `cue pause job:<name>` keeps printing `paused`.
- Build cost: today `/pause-all` and `/resume-all` loop over jobs and are not all or nothing, and the CLI knows only the job, run, item, and harness kinds. This needs a new daemon endpoint that returns one result per job, and a `lifecycle` kind in the CLI.

### `cue install` and `cue remove`

```
$ cue install lifecycle:dev-cue
install lifecycle:dev-cue · 1 lifecycle, 6 jobs, 3 skills
  lifecycle:dev-cue        new
  job:triage               same
  job:council-prd          changed
  job:council-ux           changed
  job:council-engineering  changed
  job:spec-draft           same
  job:build                same
  skill:dev-council        changed
  skill:triage             same
  skill:build              same
reloaded: 6 jobs, 1 lifecycle
```

- `install` writes all files or none. An upgrade is the same command. `cue install` of a job installs only the job.
- `cue remove lifecycle:dev-cue` removes the lifecycle file only. The jobs stay, and the output names the shared values that each job then loses.
- An older cue that does not know lifecycles must fail on the file and not ignore it.

### `cue show`

New lines are marked with `+` here for the reader. The real output has no mark.

```
$ cue show job:council-ux
job:council-ux  active
about    Writes the UX design of each task whose plan has ux next
trigger  every 30m + webhook · gate kit · claude-code auto · $0.30 of $5.00 today
+ lifecycle dev-cue · stage 3 of 6 · merge → spec-draft
items    map[done:4 waiting:1]
+ vars
+   repo       victorfrederiknielsen/cue   from lifecycle:dev-cue
+   clone      ~/.local/share/cue-dev/cue  from lifecycle:dev-cue
+   branch     main                        from lifecycle:dev-cue
+   stage      ux                          from job
+   prototype  true                        from job
+ secrets  github-hook                     from lifecycle:dev-cue
+ cwd      ~/.local/share/cue-dev          from lifecycle:dev-cue
+ policy   own; a lifecycle never shares policy
gate log
  12:30:11  ok     1 new item
```

With an override, the line reads `branch     dev   from job (hides lifecycle:dev-cue: main)`. The merge rule is: the job wins, and the lifecycle value is the default. Secrets show names only, never values. `cue show lifecycle:<name>` lists the stages, the handovers, and the shared values.

### Errors

Errors print on stderr as `cue: <message>`. `cue validate` prints `✓ <ref> is valid` or `✗ <ref> is invalid`, with 4-space detail lines.

```
$ cue pause lifecycle:dev
cue: no lifecycle "dev". Known: dev-cue

$ cue validate
✓ lifecycle:dev-cue is valid · 6 jobs · 7 handovers

$ cue validate
✗ lifecycle:dev-cue is invalid
    job "build" is also in lifecycle:release; list a job in one lifecycle only

$ cue validate
✗ lifecycle:dev-cue is invalid
    stage "spec-draft" hands over to "bild": no such job; did you mean "build"?

$ cue pause lifecycle:dev-cue
pause lifecycle:dev-cue · 6 jobs
  job:triage               paused
  job:council-prd          paused · run:rjqk5 keeps going
  job:council-ux           failed: store is locked
  ...
4 paused · 1 failed · retry with: cue pause lifecycle:dev-cue

$ cue jobs
lifecycle dev-cue.yaml: line 7: cannot parse; 6 jobs held (△lifecycle)
```

## Declaration

One file per lifecycle, next to the job files. The spec picks the exact path and the format, with CUE-15 in view. The operator writes this:

```yaml
version: 1
name: dev-cue
description: One task from Idea to Done
vars:
  repo: victorfrederiknielsen/cue
  branch: main
  clone: ~/.local/share/cue-dev/cue
secrets: [github-hook]
cwd: ~/.local/share/cue-dev
stages:                     # every job of the lifecycle is one entry
  - job: triage
    approve: merge          # what releases the next stage
    then: [council-prd, council-ux, council-engineering]
  - job: council-prd
    approve: merge
    then: [spec-draft]
  - job: council-ux
    approve: merge
    then: [spec-draft]
  - job: council-engineering
    approve: merge
    then: [spec-draft]
  - job: spec-draft
    approve: merge
    then: [build]
  - job: build
    approve: review
    then: []
```

This holds 6 stage entries and 7 handovers. It holds what the graph needs later: the stage order, the job at each stage, the handover (`then`), and the gate that approves it (`approve`: `merge`, `review`, or `none`). Parallel jobs get the order of the list. The graph later draws them side by side from `then`.

- cue checks the file on load. It rejects a `then` or `job` that names an unknown job, and a job that two lifecycles list. A job file with no lifecycle keeps working with every value that it declares.
- **The declaration is the source of truth for the display, and `cue validate` checks it against the jobs.** `then` and `approve` repeat what each job's gate and trigger say. `cue validate` warns when a `then` target has no trigger that fits, or when `approve` does not match the job's gate. A handover never runs anything: the jobs still start each other through their own triggers. The spec decides what "fits" means.
- **A mismatch is an error (decided).** `cue validate` fails, and the daemon checks the same rule on load. A mismatch holds the lifecycle's display with a `▲ lifecycle` condition, as a parse failure does. A warning would let the TUI and `NEXT` show a false flow.
- **Removal test:** a job's trigger is a display string today, so "fits" has no definition yet. If the spec cannot define it, cut `then` and `approve` from slice 1 and keep the shared values. The flow line in screen 2 then comes from `stages` order only.

## Journeys

### 1. Operator declares a lifecycle (T-share, T-flow)

1. The operator creates `dev-cue.yaml` as above.
2. The operator removes the repeated `vars` from the job files.
3. The operator runs `cue validate` and sees `✓ lifecycle:dev-cue is valid · 6 jobs · 7 handovers`.
4. The operator runs `cue jobs`, or opens the TUI, and sees screen 2. Failure paths: screen 6 and "Errors".

### 2. Operator reads the flow (T-flow, T-graph)

1. The operator opens the Jobs tab and sees screen 2: the group first, in stage order.
2. The operator reads STATE to see where work is.
3. The operator selects the heading, and the detail block draws the flow and names the jobs that need attention.
4. The operator selects a job (screen 3) and reads its stage and its handover.
5. In a terminal, `cue jobs` shows the same order, with the handover in `NEXT`.

### 3. Operator stops and starts the flow (T-cmd)

1. The operator selects the heading and presses `p` (screen 4), or runs `cue pause lifecycle:dev-cue`.
2. cue pauses every job in one daemon call. A running run keeps going, and the output says so.
3. Later, the operator presses `u`, or runs `cue resume lifecycle:dev-cue`.
4. A job that holds a budget or failure stop stays held. The line says why and gives the command that clears it.

### 4. Maintainer checks where a value comes from (T-share)

1. The maintainer runs `cue show job:council-ux`.
2. cue prints each value with its source. An override says what it hides.
3. The maintainer changes the source file, not the job file.

### 5. User with a job outside any lifecycle

In an install with no lifecycle file, nothing changes: screen 1 stays screen 1, and `cue jobs`, `--wide`, and `--json` print the same bytes as today. With a lifecycle file, the job keeps its row, its columns, and its `--json` fields. Only the table split of `cue jobs` is new.

## Words

| Term | Meaning | Never say |
|---|---|---|
| lifecycle | a named group of jobs that forms one flow | pipeline, workflow, group |
| stage | the place of a job in its lifecycle: its position in `stages`. Parallel jobs each have a number | step |
| handover | what starts the next job after output is approved | trigger, transition |
| approve | the gate or merge that releases a handover | |
| shared value | a var, secret, or cwd that a lifecycle gives to its jobs | |
| override | a job's own value that replaces a shared value | |
| hold | a stop that cue sets, such as `budget` (`▲`) | |
| paused | a job stopped by a person | |

## Rules check

- **One meaning per key.** No new key. `p` and `u` act on the selected row. On a heading row they act on the group, and the key bar labels them `lifecycle`.
- **One meaning per glyph and colour.** No new glyph and no new colour. The heading takes the glyph of its worst job. `→` appears only in `NEXT` and in the detail block. `▲` stays "cue stopped it".
- **Key bar.** It lists only keys that act on the selected row. The heading row has no `⏎`, `n`, `c`, or `h`.
- **Detail block.** It sits at the bottom, above the tooltip and the keys, and shows what the row does not.
- **Width.** The widest TUI line is 80 columns. The columns drop out whole, by today's rule: `LAST RUN`, then `TODAY`, then `TRIGGER`. The handover is in the detail block, so no lifecycle column can fall out of the list.
- **No regression.** Golden tests hold `cue jobs`, `--wide`, `--json`, and the Jobs tab for jobs outside a lifecycle.

## Build requirements that the screens imply

- The Jobs tab picks its row by index into the job list (`internal/tui/view.go:197`, `:925`, `:943`). A heading is a second kind of row, so the build needs a row model for the selection, the key bar, and the detail block. This is the main cost of the TUI slice.
- `cue pause lifecycle:` needs the new endpoint named above.
- The daemon must set and keep the `lifecycle` condition.
- The screens come from the render code: `internal/tui/view.go:25-78` (frame), `:117-174` (header), `:181-297` (key bar), `:777-847` (glyphs and STATE words), `:881-1008` (Jobs tab and detail block); `internal/cli/cli.go:354-381` (`cue jobs`).

## Docs that change

README (CLI list and TUI rules), AGENTS.md, and `docs/design.md`. `contrib/dev-cue/*.yaml` should lose its repeated `vars`. That proves the feature.

## Prototype

The prototype on the branch `cue/CUE-16-ux-proto` is from the first run. It does not match the screens above. Treat it as out of date.

A revision builds no prototype, so this document has none. Without one, a person cannot see the design in the real app. `test/jobs-fixture.sh` starts a sample daemon with jobs in every state. The rebuild adds the `dev-cue` lifecycle to that fixture, and a `-mock` start for the TUI, and then checks the rendered screens against screens 1 to 6.

## Open questions

1. **Rebuild the prototype?** Suggest: yes, now, in a new first run, from screens 1 to 6. This is the only way to show the real look. A revision cannot do it.
2. **Items that wait for a merge (the council's three personas asked for it in slice 1).** Most waiting in this flow is for a merge, and screens 2 to 4 cannot show it: `QUEUED` counts only queued items. Decided: the flow view is incomplete without it. The daemon should supply a per-job count of items that wait for an approval, with the gate name and the oldest age. Then the TUI shows `waits for merge` in STATE, the heading STATE counts every non-idle state in the order of its glyph (it drops `1 running` and `1 waits for you` in screen 2 today), and `cue jobs` adds a `WAITING` column before `NEXT`. The spec decides whether the daemon can supply it. You decide whether slice 1 waits for it. Suggest: yes, because the screens show a false calm without it.
3. **Pause marker.** Decided in "`cue pause` and `cue resume`": a persisted reason. Open: does `cue resume lifecycle:` offer a flag that also resumes jobs paused by hand? Suggest: no; use `cue resume job:x`.
4. **Does a lifecycle pause stop the gate jobs and the merge handover?** Suggest: it pauses cue jobs only. A merge on GitHub still happens, and the next job waits paused.
5. **Is a heading row acceptable to scripts that parse `cue jobs`?** Suggest: yes. Scripts use `--json`. The heading line and the second table are new text in the plain output.
6. **Does `install` belong in this task?** Suggest: yes, as slice 3. The task names it. The spec settles how it relates to `contrib/dev-cue/install.sh`, which copies files with `cp` today.
