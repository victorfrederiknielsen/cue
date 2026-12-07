# CUE-20 UX: Change settings quickly, globally and per job

This document says how a person changes a setting in the TUI at three levels: job,
lifecycle, and global. It starts from the task CUE-20 and its decisions of 2026-11-09.
There is no PRD stage: each journey step traces to a task decision, marked **[T:…]**.

## Summary

- `,` opens a new **Settings** screen. It has three tabs: **Job**, **Lifecycle**, and
  **Global**. `tab` moves between them.
- Each row shows its value and a **FROM** column: `job`, `lifecycle`, `global`, or `default`.
- The detail block at the bottom names the file that a change writes, before the write.
  The form, the confirm, the flash, and the log line name the same file.
- To raise one job's daily budget: `,` `⏎` new value `⏎`. That is 3 keypresses plus the value.
- A change that widens what a run can reach (`permission`, `policy`, `cwd`, `gate.env`,
  `mcp_servers`) needs the user to type the name of the job, lifecycle, or `global`.
- A change that can multiply spend for many jobs, or remove a cap, needs a `y`.

## What the code does today

These facts shape the design. The engineering stage owns the fixes.

- The daemon reads `config.yaml` only at start (`internal/daemon/daemon.go:117`). "Apply
  at once" for global settings needs a reload path.
- The daemon reloads a job file when its mtime changes, on each 1 s tick
  (`daemon.go:195`, `daemon.go:249`). A bad file gets the condition `invalid`.
- An edit to a `.job.ts` source only marks the job `stale` (`daemon.go:341-376`). The job
  keeps its old values until `cue job render` runs.
- A lifecycle file shares only `vars`, `cwd`, and `secrets` (`internal/job/lifecycle.go:20-22`,
  README "Write a job"). Its decoder refuses unknown keys (`lifecycle.go:78`).
- `cue install lifecycle:<name> --from <dir>` copies files and does not record `<dir>`
  (`internal/lifecycleinstall/apply.go:30`). A reinstall replaces an edited copy.
- The global `daily_cost` caps all jobs together. A job's `limit.daily_cost` caps that job.
  Neither inherits from the other.
- `0` often means "use the default", not "no limit": global `daily_cost: 0` becomes $20
  (`internal/config/config.go:72`), and `max_runs: 0` becomes 4 (`config.go:63`).
- A run loads the Claude Code project settings in its `cwd`, and their hooks run outside
  the guard (README "Limits", lines 757-759). A job with no `mcp_servers` that names MCP tools
  keeps every server of the user's Claude Code setup. So `cwd` and a clear of
  `mcp_servers` widen a run.
- `e` opens the job's YAML file (`internal/tui/tui.go:1015-1019`), also for a rendered job.
  A hand edit there is lost at the next render.
- The confirm form takes `⏎` as yes (`tui.go:448`).

## Decisions

1. **One Settings screen, opened with `,`.** `,` is free. On a job row, the screen opens on
   the Job tab. On a lifecycle heading, it opens on the Lifecycle tab. With no job selected
   (Inbox, Runs tab, Stats), it opens on the Global tab. Settings is its own screen, not a
   Job-screen tab: the Job screen is about runs, and Settings must also open for a
   lifecycle and for global values.
2. **The lifecycle level gets `model` and `limit`.** **[T: Lifecycle level: yes]** A
   lifecycle file gets two new keys, `model` and `limit`. Each job in the lifecycle gets
   them unless its job file sets its own value. This is the rule that `vars` and `cwd`
   follow today. `trigger`, `permission`, `policy`, and `gate` stay job-only. The
   lifecycle tab also shows `vars`, `cwd`, and `secrets`. The README sentence "A
   lifecycle never shares a policy, a limit…" changes to "…a policy, a gate, or a trigger".
3. **FROM tells the level that holds the value.** `job` and `lifecycle` name a file.
   `default` means no file sets it, and the detail block says the default. `global`
   shows only on the Global tab, because no job value inherits from it. A job's budget
   row names the global cap on its own detail line instead.
4. **The app names the file before every write, the same way everywhere.** The detail
   block has a `writes` line for the selected row: the first file that the save changes,
   and where it is. A file in the jobs folder shows by name only. A file in a lifecycle's
   install folder shows its name and `(<lifecycle> install folder)`. A second line,
   `then …`, names the render and the installed copy. The edit form and the confirm show
   the same lines. The flash and the `setting` log line name the first file. The Lifecycle
   tab's detail block shows the full path of the install folder.
5. **A rendered job: write the source, then render.** **[T: Edit the source]** For a job
   whose YAML starts with `# source` lines, the app writes the `.job.ts` file and then runs
   `cue job render` on it. When the render fails, the app restores the source, and the job
   stays as it was. A value that the source computes, not a plain literal, shows
   `set in code`: `⏎` is not in the key bar, and `e` opens the source.
6. **A lifecycle-installed job: write the install folder.** **[T: Edit the source]** The
   install records its `--from` folder. The app writes the job or lifecycle file there and
   then into the installed copy, so that a reinstall keeps the change. For a lifecycle
   installed before this change, the app refuses and says how to fix it (see Words).
7. **All or nothing.** Each file write is atomic: a temp file, then a rename. When a later
   file of one save fails (the render, the installed copy), the app restores the earlier
   files and says `not saved`. When the TUI stops between two writes, the daemon sees a
   `stale` job, and the row shows it.
8. **Widening needs a typed name.** **[T: All settings]** A change widens when it adds a
   `policy` entry, a `gate.env` name, or an MCP server; clears `mcp_servers`; changes
   `cwd`; or moves `permission` to a mode that asks less. These rows sit under the heading
   **Widens a run**. The app opens the danger form that `D` uses (`tui.go:1043-1057`). It
   shows what is added, one plain sentence about what runs can now do, and the `writes`
   lines. On the Lifecycle tab, it also names the jobs that change. The user types the
   job name, the lifecycle name, or `global`. A wrong name keeps the confirm open with a
   red `✗ the name does not match` line; `esc` goes back to the edit form with the edits
   kept. A change that only removes needs no confirm. List settings edit one entry per
   line in a multi-field form; `ctrl+s` saves.
9. **Cost: one job is quick; many jobs or no cap needs `y`.** The task names widening as
   reach, so a cost change never needs a typed name. A raise of one job's own limit or
   model needs no confirm: the form shows the old value, today's spend, and the global cap
   before `⏎`. Three cost changes ask `y` first, with the old and the new total:
   - a raise of `model` or a `limit.*` value on the Lifecycle tab;
   - a raise of `daily_cost`, `max_runs`, or `max_runs_per_hour` on the Global tab;
   - a `⌫` that leaves a limit at `none`, or at a higher value from the next level.
   These confirms take only `y`. `⏎` does nothing in them, so a second `⏎` after a save
   cannot confirm. The key bar shows `[y] yes  [esc] no`.
10. **A raise names and clears a budget hold.** When the job has a budget hold, the edit
    form shows `board-build has a budget hold · the save clears it when the limit is above
    today's spend`. The save clears the hold, and the flash says so. `z` undoes both.
11. **Apply at once, and show when it applied.** **[T: Apply at once]** The daemon reloads
    `config.yaml` when its mtime changes, as it does for job files. After a save, the flash
    says the old value, the new value, and the file, then `applies at the next check;
    running runs keep $5`. The row shows `saved` until the daemon loads the file, and then
    the value alone. When the load fails, the row shows `✗ not loaded: <reason>`, and the
    job gets the condition it gets today (`invalid`, `stale`, `lifecycle`). With no daemon,
    the row shows `saved · daemon not running`.
12. **`⌫` clears a value at this level.** The value from the next level then shows through,
    and FROM changes. `⌫` shows in the key bar only when the row has a value at this level.
    A clear that widens a run or removes a cap goes through decision 8 or 9.
13. **`z` undoes the last change of this TUI session.** It writes the old value back
    through the same path, with the same confirm. Undo does not outlast the TUI. `u` keeps
    its meaning, resume.
14. **`e` opens the file that holds the selected value.** On the Settings screen, `e` opens
    the `.job.ts` source, the lifecycle file, the install folder copy, or `config.yaml`. On
    the Jobs tab, `e` keeps today's meaning for a hand-written job, and opens the source for
    a rendered job.
15. **A conflict stops the write.** The app reads the file's hash when the form opens.
    When the file changed on disk since then, the app writes nothing and reloads the screen.
16. **Every change leaves one log line.** `cue logs job:<name>` shows
    `setting limit.daily_cost 5 → 10 in board-build.job.ts (tui)`. When the daemon loads a
    file that a person edited by hand, it logs `setting … (file)` for each value that
    changed. A global change logs in the daemon log.
17. **Settings that stay in the file.** `harnesses`, `secrets`, `webhooks`, and `path` in
    `config.yaml`, `command` for `exec` jobs, and a webhook trigger show as rows under
    **Edit in file**. `e` opens the file. They are hard to edit in one line, and most widen.

## Journeys

`board-build` is a job of the lifecycle `dev-cue`. Its source is `board-build.job.ts` in
the dev-cue install folder.

### J1. Raise a job's daily budget (user)

1. On the Jobs tab, select `board-build`. **[T: In the app]**
2. Press `,`. Settings opens on the Job tab, on `limit.daily_cost`, the first row.
3. Press `⏎`. The form shows `was $5 · today $4.98 spent · all jobs stop at $20 a day`,
   the hold line when there is a hold, and the `writes` lines.
4. Type `10`, press `⏎`. The flash says `limit.daily_cost $5 → $10 in board-build.job.ts ·
   applies at the next check · cleared the budget hold`. **[T: Apply at once]**

Failure paths:
- `10x` or `-1`: the form stays open with `✗ type a dollar amount above 0, such as 10`.
- The file is read-only: `not saved: board-build.job.ts: permission denied`. The form
  stays open, and nothing is written.
- The render fails: `not saved: the render failed, and board-build.job.ts is as it was:
  <reason>`.
- The file changed on disk: `not saved: board-build.job.ts changed on disk. The screen
  shows its new values.`

### J2. Change the model for a whole lifecycle (user)

1. On the Jobs tab, select the `dev-cue` heading. Press `,`. The Lifecycle tab opens.
2. Select `model` (FROM `default`). Press `⏎`, type `opus`, press `⏎`.
   **[T: Lifecycle level, Edit the source]**
3. Opus costs more, so the app asks `Raise model for 4 jobs of dev-cue? sonnet → opus`.
   Press `y`.
4. The flash says `model default → opus in dev-cue.lifecycle.yaml for 4 jobs; 1 job sets
   its own (build)`.

Failure: the lifecycle has no recorded install folder. The app writes nothing and says
`dev-cue was installed before cue recorded its folder. Run cue install lifecycle:dev-cue
--from <dir> once, then try again.`

### J3. Let a job run `gh` (user)

1. In Settings on the Job tab, select `policy` under **Widens a run**. Press `⏎`.
2. The form shows one line per policy list. On `commands`, add `gh`. Press `ctrl+s`.
3. The danger form says `Widen job:board-build? + policy.commands: gh. Runs of board-build
   can now run gh with no prompt.` and the `writes` lines. **[T: All settings]**
4. Type `board-build`, press `⏎`. The app checks the policy as `cue validate` does,
   then writes.

Failure: a wrong name keeps the confirm open with `✗ the name does not match`. A policy
that does not validate: the form stays open with the reason in `cue validate` words.

### J4. Allow more runs at once (user)

1. From the Inbox, press `,`. The Global tab opens.
2. Select `max_runs` (`4`, FROM `default`). Press `⏎`, type `6`, press `⏎`.
3. The app asks `Raise max_runs for all jobs? 4 → 6 runs at once`. Press `y`.
4. The flash says `max_runs 4 → 6 in config.yaml · applies at the next check`.

### J5. Find out why a budget changed (operator)

1. Run `cue logs job:board-build`, or press `L` on the job.
2. The log has `setting limit.daily_cost 5 → 10 in board-build.job.ts (tui)`. A hand
   edit shows `(file)` in place of `(tui)`.

## Commands

No CLI command is new. **[T: A CLI command is not required]** Two commands change:

- `cue install lifecycle:<name> --from <dir>` records `<dir>` in the installed lifecycle.
- `cue logs` shows the `setting` lines.

## Screens

### Settings, Job tab (80x24)

```
cue  6 jobs                                                      inbox empty
──────────────────────────────────────────────────────────────────────────────
 board-build › settings        [Job]   Lifecycle   Global

   SETTING              VALUE                 FROM
▌  limit.daily_cost     $5                    job
   limit.max_runs       1                     default
   limit.max_cost       none                  default
   limit.timeout        30m                   lifecycle
   model                sonnet                lifecycle
   trigger.every        10m                   job
   gate.model           haiku                 job
   Widens a run
   permission           acceptEdits           job
   policy               12 entries            job
   cwd                  cue-board             lifecycle
   gate.env             2 names               lifecycle
   mcp_servers          none                  default
 limit.daily_cost · USD a day for this job · today $3.10 spent
 writes board-build.job.ts (dev-cue install folder)
 then renders it and updates the copy in the jobs folder
──────────────────────────────────────────────────────────────────────────────
[⏎] change  [⌫] clear  [e] open file         tab level  esc back  ? keys
```

The rows scroll; `vars` follows `mcp_servers`. A `cwd` value shows the last folder name;
the detail block shows the full path. At 100x30 the layout is the same, with longer
values and the global cap on a third detail line. The Jobs tab key bar at 100 columns
adds `, settings` in dim text; at 80 columns, `?` lists it.

### The edit form (bottom block, 80 columns)

```
 Change limit.daily_cost of job:board-build
 › 10
 was $5 · today $4.98 spent · all jobs stop at $20 a day
 board-build has a budget hold · the save clears it when the limit is above
 today's spend
 writes board-build.job.ts (dev-cue install folder)
──────────────────────────────────────────────────────────────────────────────
[⏎] save  [esc] cancel
```

With an invalid value, a red line comes under the input:

```
 Change limit.daily_cost of job:board-build
 › 10x
 ✗ type a dollar amount above 0, such as 10
 was $5 · today $4.98 spent · all jobs stop at $20 a day
──────────────────────────────────────────────────────────────────────────────
[⏎] save  [esc] cancel
```

### Widen confirm (bottom block)

```
 Widen job:board-build?
 + policy.commands: gh
 Runs of board-build can now run gh with no prompt.
 writes board-build.job.ts (dev-cue install folder)
 type board-build to confirm
 › board-bild
 ✗ the name does not match
──────────────────────────────────────────────────────────────────────────────
[⏎] confirm  [esc] back to the edit
```

### Cost confirm (bottom block)

```
 Raise model for 4 jobs of dev-cue?
 sonnet → opus · build sets its own and keeps it
 writes dev-cue.lifecycle.yaml (dev-cue install folder)
──────────────────────────────────────────────────────────────────────────────
[y] yes  [esc] no
```

### Settings, Global tab (80x24)

```
cue  6 jobs                                                      inbox empty
──────────────────────────────────────────────────────────────────────────────
 settings                      Job   Lifecycle   [Global]

   SETTING              VALUE                 FROM
▌  daily_cost           $20                   default
   max_runs             4                     default
   max_gates            2                     default
   max_runs_per_hour    none                  default
   notify               grouped               global
   keep_runs            30d                   default
   Edit in file
   harnesses            1 pinned              global
   secrets              3 names               global
   webhooks             off                   default
   path                 not set               default




 daily_cost · USD a day for all jobs together · today $7.40 spent
 writes config.yaml
──────────────────────────────────────────────────────────────────────────────
[⏎] change  [e] open file                    tab level  esc back  ? keys
```

With no job selected, the Job and Lifecycle tab names are dim, and `tab` skips them.

## Words

| Term | Meaning |
|---|---|
| setting | one value that the app can show and change |
| level | job, lifecycle, or global |
| FROM | the level that holds the value, or `default` |
| widen | a change that lets a run reach more |
| writes | the first file that a save changes |
| install folder | the folder that `cue install lifecycle:<name> --from` read |

Messages:

- `limit.daily_cost $5 → $10 in board-build.job.ts · applies at the next check; running runs keep $5`
- `max_runs 4 → 6 in config.yaml · applies at the next check`
- `✗ type a dollar amount above 0, such as 10`
- `✗ the name does not match`
- `not saved: <file>: <reason>`
- `not saved: <file> changed on disk. The screen shows its new values.`
- `not saved: the render failed, and board-build.job.ts is as it was: <reason>`
- `<lifecycle> was installed before cue recorded its folder. Run cue install lifecycle:<name> --from <dir> once, then try again.`
- Row values: `set in code`, `edit in file`, `saved`, `saved · daemon not running`,
  `✗ not loaded: <reason>`

## Rules check

- **One meaning per key.** `,` is new and means Settings everywhere. `z` is new and means
  undo. `⌫` is new and means clear. `e` keeps "open the file", now the file that holds
  the value. `tab` keeps "next tab". `u` keeps resume. In the cost confirm, `⏎` does
  nothing; this is the one confirm where `⏎` is not yes, and the key bar shows it.
- **Only valid keys in the key bar.** `⏎` hides on `set in code` and `edit in file` rows,
  `⌫` hides when this level has no value, and `z` shows only after a change.
- **Detail block at the bottom.** The description, the `writes` lines, and the cap sit
  above the key bar.
- **One meaning per colour and glyph.** Red `✗` marks an invalid value, a wrong name, or a
  failed load, which is "broken". The danger form keeps its look from `D`. No new colour.
- **No line wider than the screen.** Paths show by name and folder label; mock-ups are 78
  columns.

## Prototype

The prototype adds the Settings screen to the TUI with mock data. Start it with
`go run ./cmd/cue-dev -mock`. It shows the three tabs, FROM, the `writes` lines, the edit
form with validation and the hold line, the widen confirm, the cost confirm, the flash,
`⌫`, and `z`. It writes no file and talks to no daemon. It leaves out the render, the
install-folder record, the reload, the `saved` state, the log line, and conflicts. The
guard refused `go build` in the prototype folder, so the council did not compile it. See
`proto-run.md` for what to try.

## Open questions

1. **Lifecycle `model` and `limit`.** Decision 2 adds two lifecycle keys and bumps the
   lifecycle file version. The reviewer confirms that this is what "Lifecycle level: yes"
   means, rather than a bulk edit of each job file. An older daemon refuses the new keys.
2. **Install folder in a git checkout.** Decision 6 writes into the `--from` folder, which
   is often a git checkout. The council suggests yes: the change then lives in the
   lifecycle's source, and git shows it. The reviewer confirms.
3. **Who writes.** A launchd daemon cannot read `~/Documents` (`daemon.go:308-315`). The
   council suggests the TUI process writes and renders; engineering confirms.
4. **Which `model` change is a raise.** Decision 9 needs an order of models by cost. The
   council suggests that engineering keeps a short list (haiku, sonnet, opus), and treats
   an unknown model as a raise.
