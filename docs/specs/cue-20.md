# CUE-20: Change settings quickly, globally and per job

This is slice 1 of 3. It builds the write layer and the Settings screen for the global level and for hand-written job files. Slice 2 adds sources and the lifecycle level. Slice 3 adds the confirms for settings that widen a run. The design is in `docs/specs/cue-20/ux.md` and `docs/specs/cue-20/engineering.md`; this spec follows both.

## Problem

A setting changes only when the user edits a YAML file by hand. The global settings are in `~/.config/cue/config.yaml`. The job settings are in `~/.config/cue/jobs/<job>.yaml`. To raise a job's daily budget, change its model, or poll less often, the user finds the file and edits it. `cue pause` and `cue resume` are the only quick changes.

Two gaps in the code make a quick change unsafe today:

- `config.Load` drops the decode error (`internal/config/config.go:61`). A `config.yaml` with one typo gives the defaults, and `daily_cost` becomes $20.
- The daemon reads `config.yaml` once, at start (`internal/daemon/daemon.go:117`). A global change needs a restart.

`setHarnessPin` (`internal/cli/system.go:456`) also writes `config.yaml` through a `map[string]any`. It loses the comments and the order of the file.

## Goal

When this slice is done:

1. The user presses `,` in the TUI and sees a Settings screen with the Job tab and the Global tab. Each row shows its value and its source: `job`, `global`, or `default`.
2. The user changes a global setting or a setting of a hand-written job in one step. The app writes only that value in the file that holds it. Comments, key order, and other fields stay byte for byte the same.
3. Raising one job's `limit.daily_cost` takes `,` `⏎`, the new value, and `⏎`.
4. The daemon uses a new global value at the next tick, with no restart. A broken `config.yaml` keeps the last good values.
5. The detail block names the file before the write. The flash and the log line name it after.
6. A save that fails writes nothing and says why.
7. Every save leaves one `setting` line in the job's log, or in the daemon log for a global change.

## Not in scope

- The Lifecycle tab, lifecycle `model` and `limit` keys, and the install record. This is slice 2.
- A job that a `.job.ts` source renders, and a job that a lifecycle installed. The Settings screen shows these jobs read-only. Slice 2 makes them writable.
- Rows that widen a run: `permission`, `policy`, `cwd`, `gate.env`, `mcp_servers`. They show under **Widens a run** as `edit in file`. This is slice 3. No row of this slice can widen a run.
- `z` (undo) and the budget-hold clear. These are slice 3.
- Rows that stay in the file by design (UX decision 17): `harnesses`, `secrets`, `webhooks`, `path`, `command`, `trigger.webhook`, `harness`, `skill`, `prompt`.
- A CLI command. The task decides that the app is enough.
- An override store. Every write goes to the file that holds the value.
- A change to the guard, the policy, or the secrets.

## Design

### The settings table: `internal/settings` (new)

One Go slice holds one row per setting. A row has the key path, the levels, the type, the check, the cost class, and whether the app can edit it. The TUI rows, the checks, the confirms, and the `setting` log line all read this table.

In this slice the app edits these rows:

| Level | Key | Type and check |
|---|---|---|
| global | `max_runs` | integer, 1 or more |
| global | `max_gates` | integer, 1 or more |
| global | `max_runs_per_hour` | integer, 0 or more; 0 shows as `none` |
| global | `daily_cost` | dollars, above 0 |
| global | `notify` | text; see Open question 3 |
| global | `keep_runs` | duration, such as `30d` (`job.ParseDuration`, `internal/job/job.go:195`) |
| job | `model` | text, with the model name check below |
| job | `limit.daily_cost`, `limit.max_cost` | dollars, above 0; clearing the key means no limit |
| job | `limit.max_runs`, `limit.max_items`, `limit.max_attempts`, `limit.max_requeues`, `limit.max_queue` | integer, 0 or more |
| job | `limit.timeout`, `limit.waiting_ttl` | duration |
| job | `limit.priority` | one of `job.Priorities` (`job.go:168`) |
| job | `trigger.every` | duration |
| job | `trigger.cron` | cron expression |
| job | `gate.model` | text, with the model name check below |

The fields of `job.Job`, `job.Limit`, `job.Trigger`, `job.Gate`, and `config.Config` that are not in this table go on a second list with a reason: `edit in file`, `widens (slice 3)`, or `not a setting`. A drift test fails when a field is on neither list. A later field then needs a decision.

A value from the loader decides what the row shows. FROM is `job` when the file sets the key, and `default` when it does not. The Global tab uses `global` for a set key and `default` for an unset key. A job row never shows `global`; the detail line of the budget rows names the global cap instead (UX decision 3).

### The YAML writer

The writer replaces the bytes of one value. It never encodes a whole document.

1. Decode the file into a `yaml.Node` tree to find the span of the key and its value (line and column).
2. Splice the new bytes into the original text.
3. For a new key, add the line at the end of its block. When the parent block is missing, such as `limit:`, add the block at the end of the file.
4. For a clear, remove the key line. Remove the parent key too when it then has no children.
5. Make a new scalar with `yaml.Marshal` of one `ScalarNode` with an explicit tag. The text `true` or `{a: b}` stays a string.
6. Keep the line ending that the file uses.

The writer refuses a file that it cannot splice, and the row then shows `edit in file` with the reason: a flow mapping parent (`limit: {daily_cost: 5}`), a block scalar value, an anchor or alias, or a value over several lines. It refuses a value with a newline or a control character.

`setHarnessPin` moves onto this writer, so that it keeps comments.

Spike 1 in the engineering document could not run, because the module cache has no `gopkg.in/yaml.v3` there. The build does not wait for it. The golden round-trip tests below prove the splice on the real library.

### The write

`settings.Save(change)` runs these steps. A failure in any step writes nothing.

1. Refuse a target that is a symlink or that resolves outside its folder.
2. Compare the file's hash with the hash that the form read when it opened. A mismatch writes nothing and the screen reloads (UX decision 15).
3. Refuse a job that is not hand-written (see "Read-only jobs").
4. Make the new bytes with the writer.
5. Validate the new bytes with the same loader that `cue job` load uses. For a job, `job.LoadFileIn` (`job.go:244`) splits into `LoadBytesIn(name, raw, lifecycle)` and a path wrapper that reads the file and calls it. For `config.yaml`, step 5 calls `config.LoadChecked` on the bytes. A problem fails the save with the loader's words.
6. Write with `lifecycleinstall.Apply` (`internal/lifecycleinstall/apply.go:30`), which writes all or none. An `Entry` gets `Data []byte`. With it, `Apply` writes those bytes and does not read `Src` (the copy in `apply.go:77`). `Apply` checks the step 2 hash again before the rename.
7. Announce and reload: see "The daemon".

A save of a job file changes one file: `<jobs>/<job>.yaml`. A save of a global setting changes one file: `config.yaml`.

### Read-only jobs

A job is read-only in this slice when its YAML starts with `# source` lines (`job.ParseHeader`, `internal/job/source.go:47`) or when `Job.Lifecycle` is not empty. A hand edit of these files is lost at the next render or install. The Job tab shows every row with `edit in file`, and the detail block says why:

- `board-build.yaml is rendered from board-build.job.ts. Editing it here comes in a later release.`
- `board-build belongs to the lifecycle dev-cue. Editing it here comes in a later release.`

Hand-written is the common case for a user's own job. Both messages go away in slice 2.

### The model name check

Today the model goes into the argument list unchecked (`internal/harness/claude.go:130`). The loader gets a check: letters, digits, and `.-_:[]`, with no leading `-`. It applies to `model` and `gate.model` of every job. A value such as `--dangerously-skip-permissions` fails to load.

### `internal/config`

- `LoadChecked() (Config, []string, error)` returns an error for bad syntax or a bad type, and a warning for an unknown key. It fills the defaults the way `Load` does. `Load` calls it and drops the error, so its callers (`internal/cli/system.go:119`, `system.go:236`, `cli.go:1236`, `cli.go:1306`, `gatecmd.go:119`, `internal/tui/spec.go:187`) do not change.
- `Live(old, new Config) Config` copies only the six live global keys into `old`. `path` (`daemon.go:118`), `harnesses`, `webhooks`, and `secrets` stay read at start.

### The daemon

- `d.cfg` becomes an `atomic.Pointer[config.Config]`. One dispatch takes one snapshot. The readers are `queue.go:259`, `runs.go:395`, `runs.go:560`, `api.go:396`, `daemon.go:626-635`, `daemon.go:746`, `daemon.go:789`, `webhook.go:47`, and `forward.go:138-187`. The tests that set `d.cfg` (`hold_test.go:16`, `secrets_test.go:71`, `forward_test.go:195`, `lifecycle_test.go:415`) change to the new accessor.
- `reloadJobs` (`daemon.go:249`) also stats `config.yaml`. When its modification time changed, it calls `config.LoadChecked`. On success it applies `config.Live` and stores the new snapshot. On an error it keeps the last good snapshot, logs the error, and keeps the error for the status.
- The status (`GET /status`, `api.go:396`) gets `config_error`. The Settings screen shows `✗ not loaded: <reason>` on the Global tab.
- A run that is active keeps its view: the daemon copies the limits when the run starts (`internal/daemon/runs.go:523`, `runs.go:529`), and a job reload swaps the job pointer (`daemon.go:304`).
- A write that needs a prompt reload calls `POST /reload` (`api.go:440`). The handler already runs `reloadJobs`; it now reloads the config in the same call. With no daemon, the row shows `saved · daemon not running`.

#### The `setting` log line

On each load, `reloadJobs` compares the table rows only. It logs `setting <key> <old> → <new> in <file> (<by>)` once per change. `<by>` is `tui` when the TUI announced the file's new hash in the body of `POST /reload`, and `file` otherwise. The body is `{"announce": {"<file>": "<hash>"}}`; the field is optional, so an older caller still works. The TUI announces before the rename and calls again after it. A job's line goes to `cue logs job:<name>`. A global line goes to the daemon log (`paths.DaemonLog`).

### `internal/tui`

The TUI process writes, not the daemon: a launchd daemon cannot read `~/Documents` (`daemon.go:308-315`).

- New screen `scSettings` (`tui.go:122`) with a tab type `setTab`: Job, Lifecycle, Global. In this slice the Lifecycle tab name is dim and `tab` skips it.
- `,` opens it. On a job row it opens the Job tab. With no job selected (Inbox, Runs tab, Stats), it opens the Global tab. A lifecycle heading opens the Global tab until slice 2.
- New file `internal/tui/settings.go` holds the screen. `view.go` draws it the way the other screens draw. It reads rows from `settings.Read` and saves through a `Writer` interface, so `view_test.go` uses a fake.
- The detail block shows the setting's description, its default, today's spend and the global cap for a budget row, and the `writes <file>` line.
- `⏎` opens an edit form: a title, the input, the `was …` line, and the `writes` line. The form needs a validation line and must stay open on a failure. Today `updateForm` closes the form on submit (`tui.go:465`, `tui.go:472`). The form gets an optional `check func([]string) string`. When it returns text, the form stays open and draws the text in red under the input.
- `⌫` clears the value at this level. The value from the next level shows through (`default`). The key shows in the key bar only when the row has a value in the file.
- `e` opens the file that holds the row: the job file or `config.yaml` (`editFile`, `tui.go:1229`).
- `esc` goes back.
- The key bar follows the council rules: `⏎` hides on an `edit in file` row, `⌫` hides when the file has no value.
- `,` shows in the key bar of the Jobs tab at 100 columns, in dim text. At 80 columns, `?` lists it (`helpText`, `view.go:1898`).

#### Confirms in this slice

A raise of `daily_cost`, `max_runs`, or `max_runs_per_hour` on the Global tab, or a clear that leaves a cap at `none`, asks `y` first (UX decision 9). The confirm shows the old and the new value. It takes only `y`. `⏎` does nothing in it, so a second `⏎` after a save cannot confirm. The key bar shows `[y] yes  [esc] no`. The existing `confirm` helper (`tui.go:517`) accepts `enter`, so this confirm needs its own flag on `form`.

A job's own limit or model needs no confirm. The form shows the old value, today's spend, and the global cap before `⏎`.

#### Messages

- `limit.daily_cost $5 → $10 in board-build.yaml · applies at the next check; running runs keep $5`
- `max_runs 4 → 6 in config.yaml · applies at the next check`
- `✗ type a dollar amount above 0, such as 10`
- `not saved: <file>: <reason>`
- `not saved: <file> changed on disk. The screen shows its new values.`
- Row states: `saved`, `saved · daemon not running`, `✗ not loaded: <reason>`, `edit in file`.

The row shows `saved` until the daemon loads the file, then the value alone.

#### Screens (80x24)

```
cue  6 jobs                                                      inbox empty
──────────────────────────────────────────────────────────────────────────────
 board-build › settings        [Job]   Lifecycle   Global

   SETTING              VALUE                 FROM
▌  limit.daily_cost     $5                    job
   limit.max_runs       1                     default
   limit.max_cost       none                  default
   limit.timeout        30m                   default
   model                sonnet                job
   trigger.every        10m                   job
   gate.model           haiku                 job
   Widens a run
   permission           acceptEdits           edit in file
   policy               12 entries            edit in file
   cwd                  cue-board             edit in file
   gate.env             2 names               edit in file
   mcp_servers          none                  edit in file
 limit.daily_cost · USD a day for this job · today $3.10 spent
 writes board-build.yaml
──────────────────────────────────────────────────────────────────────────────
[⏎] change  [⌫] clear  [e] open file         tab level  esc back  ? keys
```

```
 Change limit.daily_cost of job:board-build
 › 10x
 ✗ type a dollar amount above 0, such as 10
 was $5 · today $4.98 spent · all jobs stop at $20 a day
 writes board-build.yaml
──────────────────────────────────────────────────────────────────────────────
[⏎] save  [esc] cancel
```

No line is wider than 78 columns. At 100x30 the layout is the same, with longer values.

### The files

| File | Change |
|---|---|
| `internal/settings/` (new) | table, readers, YAML writer, `Save`, `Writer` interface |
| `internal/settings/testdata/` (new) | golden inputs and outputs |
| `internal/job/job.go` | `LoadBytesIn`; model name check |
| `internal/config/config.go` | `LoadChecked`, `Live` |
| `internal/lifecycleinstall/plan.go`, `apply.go` | `Entry.Data`; `Apply` writes it |
| `internal/daemon/daemon.go`, `api.go`, `queue.go`, `runs.go`, `webhook.go`, `forward.go` | atomic config, reload, `setting` line, `POST /reload` body, `config_error` |
| `internal/cli/system.go` | `setHarnessPin` on the YAML writer |
| `internal/tui/settings.go` (new), `tui.go`, `view.go` | the screen, `,`, form check, the `y`-only confirm |

### What changes in the docs

- README: the Settings screen under "Use it"; the `setting` log line; the six live global keys; the sentence that `config.yaml` is read only at start (README line 286 area).
- `docs/design.md`: "Global config" (line 285); the reload paragraph (line 420, `POST /reload`); the API table (line 1362).
- `AGENTS.md`: add the `internal/settings` row; update the `internal/config` row.

## Security

No change to the guard, the policy, or the secrets. A run gets no new command and no new path. The TUI writes the files that `AlwaysDeniedWrites` already protects from a run (`internal/job/policy.go:49`). No row of this slice widens a run.

The slice adds three checks that make a write safe:

- The new bytes pass the loader of `cue job` load before the rename.
- A broken `config.yaml` keeps the last good caps. Today it silently gives the defaults.
- A model name that starts with `-` fails to load, so it cannot become an argument of the harness.

Attack inputs for `internal/settings/attacks_test.go`. The save is refused or stays a literal:

- A target that is a symlink to `~/.zshrc`.
- A job name or a file path with `..`, a `/`, or a symlinked folder.
- `model: "--dangerously-skip-permissions"`; `gate.model` with the same value.
- A value with a newline, then a second key: `10\npermission: bypassPermissions`.
- Values that stay literals: `{a: b}`, `true`, `!!python/object`, `&a x`, `*a`, `# x`, `1e309`, a very long string.
- A file swapped between the hash check and the rename (test hook): `Apply` refuses.
- A job file that has changed on disk since the form opened.
- A `config.yaml` that does not decode: the daemon keeps the old caps.

In `internal/guard/attacks_test.go`: the cases that exist for `config.yaml` (lines 149-171) and for `jobs/` (lines 384-398) stay. The build adds no guard case, and the review confirms this.

## Tests

- **`internal/settings`.** Golden round-trips in `testdata/` for a commented `config.yaml` and a commented job file. Each test makes one edit and checks that every byte outside the value's line stays the same. Cases: replace, add a key, add a parent block, clear, clear the last child, CRLF, a trailing comment, a flow mapping parent (refused). `attacks_test.go` with the inputs above. A fuzz test: any value that passes the writer decodes back to the same scalar. The table's drift test.
- **`internal/job`.** `LoadBytesIn` and `LoadFileIn` refuse the same inputs. The model name check refuses a leading `-` and a space.
- **`internal/config`.** `LoadChecked`: an error for bad syntax and a bad type, a warning for an unknown key, the same defaults as `Load`. `Live` copies the six keys and leaves the others.
- **`internal/lifecycleinstall`.** `Apply` writes `Data` bytes, leaves an entry that is the same alone, and undoes all on a failure.
- **`internal/daemon`**, with `-race`:
  - A tick after a `max_runs` write gives `planInput` (`queue.go:259`) the new value.
  - A broken `config.yaml` keeps the old value, sets `config_error`, and a later good file clears it.
  - A running run keeps its start limits.
  - A tick between the announce and the rename logs one `(tui)` line; a hand edit logs `(file)`.
  - `POST /reload` with no body still works.
- **`internal/cli`.** `setHarnessPin` keeps the comments and the order of `config.yaml`.
- **`internal/tui`.** `view_test.go` model tests with a fake `Writer`: journeys J1 and J4 of the UX document, the invalid value that keeps the form open, the failed write, the conflict message, `⌫`, the `y`-only confirm (`⏎` does nothing), the read-only job rows, and key bar entries at 80 and 100 columns. One `TestDrive` flow script (`internal/tui/drive_test.go:33`) captures the Job tab, the edit form, and the Global tab at 80x24; it needs a sample daemon.
- **`test/e2e.sh`.** A `max_runs` change in `config.yaml` shows in the status within one tick, and a broken file keeps the old value.

Run `test/ci.sh`, and `GOOS=darwin go vet ./...` and `GOOS=linux go vet ./...` before the push.

## Open questions

1. **`notify` has no reader.** No Go code reads `Config.Notify` (a search of `internal/` and `cmd/` finds only its default at `config.go:75`). The task names `notify` as a global setting. Suggestion: keep the row, with the check "any text", and say in the detail block that this version does not read it. The alternative is to leave the row out until a feature uses it.
2. **Rendered and lifecycle jobs are read-only in slice 1.** This keeps a hand edit from being lost at the next render or install. Suggestion: accept it; slice 2 makes them writable.
3. **`POST /reload` body.** The `announce` field is new and optional. Suggestion: accept it; the alternative, a separate log endpoint, can log one change twice (engineering document, Alternatives).
4. **Global raise confirm in this slice.** UX decision 9 puts the global cost confirm with the cost confirms, but slice 1 would otherwise let one `⏎` raise a cap for all jobs. Suggestion: ship the `y`-only confirm for the Global tab in slice 1, as this spec says.
