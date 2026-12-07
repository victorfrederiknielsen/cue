# CUE-20.2: Sources and the lifecycle level

This is slice 2 of 3 of CUE-20. Slice 1 (on main) built the write layer, the Global tab, and the Job tab for hand-written job files. This slice makes the Job tab write the jobs that slice 1 shows read-only, and adds the lifecycle level. Slice 3 adds the widening rows and the cost confirms for them. The design is in `docs/specs/cue-20/ux.md`, `docs/specs/cue-20/engineering.md`, and `docs/specs/cue-20.md`. This spec follows all three.

## Problem

After slice 1, two kinds of job still need a hand edit for any setting:

- **A job that a `.job.ts` source renders.** Its YAML starts with `# source` lines. A hand edit of the YAML is lost at the next `cue job render`. The Job tab shows every row as `edit in file` (`internal/settings/store.go:101`, `readOnlyWhy`).
- **A job that a lifecycle installed.** `cue install lifecycle:<name> --from <dir>` copies the files and forgets `<dir>` (`internal/cli/install.go:80-88`). A hand edit of the installed copy is lost at the next install. The Job tab shows these rows as `edit in file`.

A third gap: a lifecycle shares only `vars`, `cwd`, and `secrets` (`internal/job/lifecycle.go:22-36`). To change the model or a budget for the four jobs of `dev-cue`, the user edits four job files. A new job of the lifecycle does not get the value.

## Goal

When this slice is done:

1. A save on the Job tab works for a job that a `.job.ts` source renders. The app edits a number, a string, or a list of strings in the `job({...})` literal. It renders the source and writes the new `<job>.yaml`. When the render fails, the source is as it was.
2. A value that the source computes shows `set in code`. `⏎` does nothing on that row. `e` opens the source.
3. `cue install lifecycle:<name> --from <dir>` records `<dir>`. A save for a job of that lifecycle writes the install folder first and the installed copy second. A reinstall keeps the change.
4. A lifecycle that was installed before this change gets the refusal text of UX "Words". Nothing is written.
5. A lifecycle file can set `model` and `limit`. Each job of the lifecycle that has no value of its own gets them. `Job.Origin` records the source of each shared value.
6. The Lifecycle tab shows `model`, the `limit.*` rows, `vars`, `cwd`, and `secrets`. The user changes `model` and `limit.*` there. A change that raises the cost asks `y` first.
7. The Job tab shows `lifecycle` in FROM for a value that the lifecycle gives.
8. Before the app reads or runs a file of an install folder, it checks that the file is the installed copy and that its source is the one that was last rendered.
9. The README and `docs/design.md` describe the lifecycle keys.

## Not in scope

- Rows that widen a run: `permission`, `policy`, `cwd`, `gate.env`, `mcp_servers`. They stay `edit in file`. The `cwd` row of the Lifecycle tab is read-only too. This is slice 3. The lexer already maps `gate.env` to `env`, so slice 3 needs no new lexer work (see "The lexer").
- `z` (undo) and the budget-hold clear. These are slice 3.
- A widening confirm. No row of this slice can widen a run (see "Security").
- Edit of `vars`, `secrets`, and `stages` of a lifecycle. See Open question 3.
- A CLI command for settings. The task decides that the app is enough.
- A render from a private copy of the install folder. See Open question 2.
- A change to the guard or the policy. The guard gets new test cases only.
- A new key in the job file or in `config.yaml`.
- The `limit.key` and `limit.unreported` keys at the lifecycle level. They stay "not a setting" (`internal/settings/table.go:161-162`).

## Design

### How a save finds its files

`Store.Save` today refuses a job that is rendered or lifecycle-installed (`store.go:297-301`). It now classifies the job and builds a list of files. A new type in `internal/settings` holds the result:

```go
type Target struct {
    Kind     TargetKind // Plain, Sourced, Installed, InstalledSourced, Lifecycle
    Jobs     string     // the jobs folder
    From     string     // the install folder; "" when Kind has no install folder
    Source   string     // the .job.ts path; "" when there is no source
}
```

| Kind | When | Files, in write order |
|---|---|---|
| Plain | no `# source` header, no lifecycle | `<jobs>/<job>.yaml` (slice 1) |
| Sourced | a header, no lifecycle | `<jobs>/<job>.job.ts`, then `<jobs>/<job>.yaml` from the render |
| Installed | no header, `Job.Lifecycle` set | `<from>/<job>.yaml`, then `<jobs>/<job>.yaml` |
| InstalledSourced | a header, `Job.Lifecycle` set | `<from>/<job>.job.ts`, then `<from>/<job>.yaml` and `<jobs>/<job>.yaml` from the render |
| Lifecycle | a save on the Lifecycle tab | `<from>/<name>.lifecycle.yaml`, then `<jobs>/<name>.lifecycle.yaml` |

`<from>` is the folder in the install record (see "The install record"). The source of a job is the first `# source` line (`job.ParseHeader`, `internal/job/source.go:47`). The build accepts it only when its path equals `<job>.job.ts`. `RenderFile` writes the job file beside its source (`internal/gate/render.go:365`), so any other path is not a job's own source. The Job tab then shows `edit in file` with that reason.

The sources come before the YAML. The daemon's stale check (`internal/daemon/daemon.go:274`) then never sees a job file that is newer than its sources.

### The install record

- New function `paths.InstallsDir()` in `internal/paths/paths.go`: `~/.config/cue/installs`.
- `cue install` writes `<InstallsDir>/<lifecycle>.yaml` with one key: `from: <absolute --from folder>`. `PlanFor` (`internal/lifecycleinstall/plan.go:113`) gets the folder as `Dest.InstallsDir` and adds an entry of the new kind `KindRecord` with `Data`. `Apply` writes it with the other files, all or none.
- `compare` (`plan.go:363`) reads `e.Src` today. It uses `e.Data` when an entry has it, so a second install of the same folder leaves the record as it is.
- `writeInstallPlan` (`internal/cli/install.go:28`) prints one line for the record, and does not count it in the summary line.
- `cue remove lifecycle:<name>` (`internal/cli/lifecycle.go:446`) removes the record with the other files.
- `lifecycleinstall.ReadRecord(installsDir, name) (from string, err error)` reads it. It returns `ErrNoRecord` when the file is missing. It refuses a relative path, a path with `..`, a file that is a symlink, and a `from` that is not a folder.

An older daemon ignores the record. A run cannot write it: `~/.config/cue/**` is in `AlwaysDeniedWrites` (`internal/job/policy.go:53`).

The refusal for a lifecycle with no record is the message of UX "Words": `<lifecycle> was installed before cue recorded its folder. Run cue install lifecycle:<name> --from <dir> once, then try again.` The Job tab shows it in the detail block, and all rows show `edit in file`.

### The base checks

The base checks run before any render and before any write that reads an install folder. They run in this order. They apply to every kind except Plain.

1. **The install-folder file equals the installed copy**, byte for byte. This covers each job file or lifecycle file that the save reads. It anchors the `# source` header that check 2 trusts. It also makes a changed record harmless: a `from` that names another folder has no file that equals the installed copy.
2. **The source matches its last render.** `job.SourceChanged` (`internal/job/source.go:66`) on the install-folder YAML (or the jobs-folder YAML for Sourced) reports no change. This covers each module that the header lists.
3. **The header paths stay inside the folder.** Each path of the header is relative, has no `..`, and resolves, with symlinks resolved, inside the folder. `SourceChanged` joins the path with the folder without this check (`source.go:74`).

A failure writes nothing. The message is `not saved: <file> changed since the last install or render. Check it, then run cue install.` For a Sourced job, the end reads `then run cue job render <source>`.

From the end of the checks, the app uses the checked bytes in memory. It reads no checked file again, except for the render.

### The write

`Save` takes these steps. A failure in any step writes nothing, and a failure after step 7 restores the source.

1. Refuse a symlink target, or a folder that resolves elsewhere (`checkTarget`, `store.go:117`). This now covers the install folder and the source.
2. Compare the hash of each file with the hash that the form read (`ErrConflict`). `View.Hash` becomes `View.Hashes`, one hash for each file of the target.
3. Classify the job. Refuse a lifecycle that has no record.
4. Run the base checks.
5. Make the new bytes: the YAML writer for a YAML file, the lexer for a source.
6. Validate. A YAML file passes the loader that the daemon uses (`job.LoadBytesIn`). A lifecycle file passes `job.LoadLifecycleBytes` (new, see "`internal/job`"). A lifecycle save also loads each job of the lifecycle with the new lifecycle and the job's bytes from the jobs folder. A job that would not load fails the save with its own words.
7. For a source: write it with `Apply`, render, run the render checks. When one of them fails, write the old source back with `Apply`. The message is `not saved: the render failed, and <job>.job.ts is as it was: <reason>`. When the write back fails, the message says `<file> is not restored; run git checkout or restore it by hand`.
8. Write the YAML files with one `Apply` call: the install folder first, the jobs folder second. `Apply` checks each `OldHash` again before the rename (`internal/lifecycleinstall/apply.go:114-125`). When it fails after step 7, restore the source as step 7 says.
9. Announce and reload (slice 1, `Store.Announce` and `Store.Reload`). The announcement names the first file of the target. For a lifecycle, it names the jobs-folder lifecycle file.

When the TUI stops between step 7 and step 8, the daemon sees a stale job for at most the time of one render. The row shows it. No file is left half written.

### The lexer: `internal/settings/jobts.go` (new)

The lexer reads the `job({...})` literal of a `.job.ts` file. It does not parse TypeScript, and it runs no code.

- **Tokens.** It knows `//` and `/* */` comments, `'` and `"` strings with escapes, template literals with `${}` nesting, regular brackets, and a regular expression only after the tokens `(`, `,`, `=`, `:`, `[`, `!`, `&`, `|`, `?`, `{`, `}`, `;`, and `return`. When a token cannot be placed with certainty, the file is "set in code" for every row.
- **The call.** It finds the identifier `job` that is not after `.` or an identifier character, then an optional balanced `<...>` type argument list, then `(`, then `{`. A file with no such call, or with two, gives "set in code" for every row.
- **The object.** It reads the keys of the object: identifier keys and string keys. A computed key (`[x]`) or a spread (`...x`) in an object makes the lexer refuse to add a key to that object. An existing literal key of that object stays editable. The render checks catch a spread that overrides the value.
- **The value.** A value is editable when it is a number literal, a string literal (`'` or `"`, without a template), or an array of string literals. Anything else is "set in code": an identifier, a call, a template literal, a ternary, a negative number with an expression, and so on.
- **The key path.** `limit.daily_cost` is the key `daily_cost` in the object of the key `limit`. `gate.env` is the top-level key `env` of `job()` (`internal/gate/kit/gate.ts:326`). `gate.model` is not a key of a source (`JobGate`, `gate.ts:285`, has no `model`), so the `gate.model` row of a sourced job shows `edit in file` with the reason `a source has a code gate`.
- **The edit.** It replaces the byte span of a value with `json.Marshal` output. It refuses a value that has a newline or a control character, as the YAML writer does (slice 1). Go escapes `<`, `>`, `&`, U+2028, and U+2029 in `json.Marshal` output, so the result is a valid string literal in a `"` string. A new key goes at the end of its object as `key: value,`. When the parent key is missing, the lexer adds `limit: { key: value },` at the end of the `job()` object. A clear removes the key and its trailing comma. It removes the parent key when it then has no members.
- **The API.** `ParseJobTS(src []byte) (*JobTS, error)`; `(*JobTS).Get(path []string) (Literal, bool)`; `(*JobTS).Set(path []string, v Scalar) ([]byte, error)`; `(*JobTS).Clear(path []string) ([]byte, error)`. A `Literal` has the kind `Number`, `String`, `StringList`, or `Code`.

The Job tab reads the source for a Sourced job. A row whose key the source sets as a literal shows its value and FROM `job`. A row whose key the source computes shows `set in code`, and the detail block says `<key> is set by code in <job>.job.ts · e opens it`. A row whose key the source does not set shows the value of the loaded job and FROM `default`, or `lifecycle`. A save on that row adds the key.

### The render and the render checks

`gate.RenderFile` (`internal/gate/render.go:268`) renders and returns only the file text. It drops `Rendered.Modules`. The build splits it: new `RenderJobFile(ctx, src, env, opts) (*RenderedFile, error)` returns `Content`, `Modules`, and the header `Sources`. `RenderFile` calls it, so `cue job render` does not change. The save calls `RenderJobFile` with `RenderOptions{}` (`TrustSource` false) and `os.Environ()`, as `validateRender` does (`internal/cli/jobcmd.go:75`). One render means one set of modules to check. The engineering document says that `internal/gate` does not change. This is the one change, and Decisions made names it.

The render checks run on the result, in this order:

1. **The modules.** The set of `Modules` plus the source must equal the files of the `# source` header, without the gate file (`GateFile(j)`, which `RenderFile` adds to the header at `render.go:317-325` and the import never loads). For each file except the edited source, the hash on disk now must equal the hash of the old header. This catches a file that changed during the render (up to twice `RenderLimit`, `render.go:26`) and a module that a planted `node_modules` pulls in (`kit/run.ts:53-58`).
2. **The job.** The app makes the expected job and requires `reflect.DeepEqual` with the new one:
   - Decode the old job file (the install-folder or jobs-folder YAML, equal to the checked bytes) into a `map[string]any`.
   - Set or delete the target key in the map.
   - Marshal the map, and load it with `job.LoadBytesIn(name, bytes, lifecycle)`.
   - Load the new render with the same call and the same lifecycle.
   - A `# source` header is a YAML comment, so both loads ignore it.

   This runs the same defaults, merge, and checks on both sides. When the two jobs differ, the save fails with `not saved: the render changes more than <key>: <fields>`. `<fields>` lists the top-level `yaml` names of the `job.Job` fields that differ. A hand edit of the rendered YAML, kept under a valid header, fails here.

These checks cannot undo what the code did while it ran. The base checks guard that. See "Security".

### `internal/job`

- **Loaders.** `LoadLifecycleFile` (`lifecycle.go:71`) splits like `LoadFileIn` did in slice 1. New `LoadLifecycleBytes(file string, raw []byte) (*Lifecycle, error)` does the decode and `Validate`. `file` is the base name for the messages and for the name check. `LoadLifecycleFile` reads the file and calls it.
- **The keys.** `Lifecycle` (`lifecycle.go:22`) gets:

  ```go
  Model string         `yaml:"model" json:"model,omitempty"`
  Limit *LifecycleLimit `yaml:"limit" json:"limit,omitempty"`
  ```

  `LifecycleLimit` has the ten limit keys that are table rows: `max_runs`, `max_items`, `max_attempts`, `max_requeues`, `max_queue`, `waiting_ttl`, `timeout`, `max_cost`, `daily_cost`, `priority`. The strict decode (`lifecycle.go:78`) refuses `key`, `unreported`, and any other key under `limit`. `Validate` runs `CheckModelName` on `Model` and the limit checks of `Job.Validate` on the limit values.
- **The version.** `Validate` (`lifecycle.go:94`) takes 1 or 2. A file with `model` or `limit` must be version 2: `model needs version: 2`. A file at version 2 with neither key fails: `version 2 is for a lifecycle that sets model or limit`. A version 1 file loads as it does today. An older daemon refuses a version 2 file with `version must be 1` and stops its jobs (`internal/daemon/daemon.go:285-296`), which is the downgrade that the release note names.
- **The merge.** `merge` (`lifecycle.go:372`) runs before the defaults. For `model`, and for each limit key, it gives the lifecycle value to the job when the job's value is the zero value. This is the rule that `cwd` follows (`lifecycle.go:392-402`), and the way that a zero limit means "not set" in `applyDefaults` (`job.go:289-316`). A job that sets `limit.max_runs: 0` gets the lifecycle value, as a job without the key does. `Origin` gets one entry for each key that the lifecycle sets: `model`, `limit.<key>`. The value is `lifecycle` when the lifecycle gave it, and `job` when the job's own value wins. `hides.<key>` holds the lifecycle value that a job value hides. A lifecycle that sets neither key adds no entry, so the existing tests of `Origin` (`lifecycle_test.go:176-202`) do not change.
- **A lifecycle limit is per job.** Each job gets its own cap. A lifecycle `limit.daily_cost` of $5 gives each job $5, and does not lift the global `daily_cost` (`internal/config/config.go`).

### `internal/settings`

- **The level.** `Level` gets `LevelLifecycle`. The table gets lifecycle rows: `model`, and the ten limit rows. They reuse the check of the job row with the same key. A new bool field `Cost` marks the rows that can raise the cost: `model`, `limit.daily_cost`, `limit.max_cost`, `limit.max_runs`, `limit.max_items`, `limit.max_attempts`, `limit.max_requeues`, `limit.max_queue`, and `limit.timeout`. `limit.waiting_ttl` and `limit.priority` do not.
- **Display only.** The lifecycle level also lists `vars`, `cwd`, and `secrets` as read-only rows: `N keys`, the folder name, and `N names`. They show `edit in file`. `Other` (`table.go:128`) gets `vars`, `cwd`, and `secrets` for `LevelLifecycle` with a reason. The drift test (`table_test.go`) covers `job.Lifecycle` too.
- **Reading a job.** `jobView` (`store.go:206`) reads `Job.Origin`. A row that the job file does not set, and that `Origin` marks `lifecycle`, shows FROM `lifecycle`. The detail block says which lifecycle file holds the value.
- **Reading a lifecycle.** New `Store.Lifecycle(name) (*View, error)`. It reads the jobs-folder lifecycle file and the record. `View` gets `Lifecycle`, `From` (the install folder), `Writes` (the first file, then the `then …` line), `Jobs`, and `Own map[string][]string`: for each row, the jobs that set their own value and so keep it.
- **The `writes` lines.** A file in the jobs folder shows by name. A file in an install folder shows its name and `(<lifecycle> install folder)`. The second line names the render or the installed copy: `then renders it and updates the copy in the jobs folder`. The Lifecycle tab's detail block shows the full path of the install folder (UX decision 4).
- **The `Writer` interface** (`store.go:77`) gets `Lifecycle(name string) (*View, error)`. `Change` gets `Lifecycle string`. The fake Writer in `view_test.go` follows.
- **The version key.** A lifecycle save that sets the first of `model` or `limit` also sets `version` to 2 in the same new bytes. A clear that removes the last of them sets `version` to 1. Both edits go through the YAML writer on one buffer, so one `Apply` writes both. This keeps a lifecycle at version 1 when it uses no new key, and so keeps it loadable by an older daemon.
- **Raises.** New `RaisesCost(r Row, old, new string) bool` for the Lifecycle tab:
  - `model`: the order is haiku, sonnet, opus. A name has the rank of the word that it contains, in any case (`claude-opus-4`, `sonnet[1m]`). A change is a raise unless both names have a rank and the new rank is not above the old one. `default` and any other name have no rank, so a change from or to them is a raise. A `⌫` of `model` goes to `default`, so it is a raise.
  - The dollar, count, and time rows: a raise is a higher value, or a clear that leaves `none` for a row where `none` means no limit. A clear that returns to the default is a raise when the default is higher than the old value.
- **Affected jobs.** `Store` counts the jobs of the lifecycle whose file sets the key (`Has`, slice 1). Those keep their own value. The others get the new value.

### `internal/daemon`

- `GET /lifecycles` (`api.go:115`, `LifecycleView`) gets `Model` and `Limit` (a map of key to text), so `cue show lifecycle:<name>` and the TUI can show them. `Limit` is empty when the lifecycle sets no limit.
- The `setting` log line (`internal/daemon/settings.go:124`, `logSettings`) names the file that holds the value. When `Origin[key]` is `lifecycle` after the load, the line names `<lifecycle>.lifecycle.yaml`, not the job file. `by` takes its announcement from that file. The first job that reads the announcement no longer deletes it: a lifecycle change reloads each of its jobs (`daemon/lifecycle.go:92-99`), and each job logs its own line. The announcement expires after `announceTTL`.
- `cue show job:<name>` (`api.go:170-190`) says which `model` and `limit` values come from the lifecycle. `Sources` gets `Model *Source` and `Limit []Source`, in the form of `Cwd` and `Vars`. `fromText` (`internal/cli/lifecycle.go:181`) prints them.

### `internal/tui`

- **Opening.** `openSettingsFromScreen` (`internal/tui/settings.go:101`) opens the Lifecycle tab on a lifecycle heading (`r.head`, `tui.go:664`). On a job row of a lifecycle job, the tab line shows all three tabs. On a job with no lifecycle, the Lifecycle tab name is dim, and `tab` skips it.
- **The tab.** `setLifecycle` (`settings.go:20`) is live. `tab` goes Job, Lifecycle, Global. `loadSettingsView` reads `m.sw.Lifecycle(name)`. The title is `dev-cue › settings`. The rows are `model`, the `limit.*` rows in the order of the Job tab, then a heading `From the lifecycle file` with `vars`, `cwd`, and `secrets`.
- **Editing.** `settingEdit` and `settingClear` (`settings.go:252`, `293`) take the lifecycle level. A `Change` for the Lifecycle tab sets `Lifecycle` and `Level`.
- **The cost confirm.** A save on the Lifecycle tab asks `y` before the write when `RaisesCost` is true. The confirm uses the `yesOnly` flag of slice 1 (`settings.go:324`). It has this text:

  ```
   Raise model for 4 jobs of dev-cue?
   sonnet → opus · build sets its own and keeps it
   writes dev-cue.lifecycle.yaml (dev-cue install folder)
  ──────────────────────────────────────────────────────────────────────────────
  [y] yes  [esc] no
  ```

  The first line names the key and the number of jobs that get the value. The second line shows the old and the new value, and names each job that keeps its own. When no job keeps its own, it stops after the values. An old value of `default` shows as `default`.
- **The flash.** `model default → opus in dev-cue.lifecycle.yaml for 4 jobs; 1 job sets its own (build)`. A job save shows the first file and, for a source, `rendered`: `limit.daily_cost $5 → $10 in board-build.job.ts · rendered · applies at the next check; running runs keep $5`.
- **The refusal rows.** A `RowState.Why` of `set in code` shows in the value column. `⏎` hides on the row and `e` opens the source. `settingFile` (`settings.go:337`) uses the first file of `Result.File`.
- **Keys.** The key bar rules of slice 1 hold. `e` opens the file that holds the selected value: the source for a Sourced row, the install-folder file for an Installed row, the lifecycle file on the Lifecycle tab. On the Jobs tab `e` keeps its slice 1 meaning for a hand-written job, and opens the source for a rendered job (UX decision 14).

### Screens (80x24)

The Job tab of an InstalledSourced job:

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
   trigger.every        set in code           job
   gate.model           edit in file          default
   Widens a run
   permission           acceptEdits           edit in file
   policy               12 entries            edit in file
   cwd                  cue-board             edit in file
   gate.env             2 names               edit in file
   mcp_servers          none                  edit in file
 limit.daily_cost · USD a day for this job · today $3.10 spent
 writes board-build.job.ts (dev-cue install folder)
 then renders it and updates the copy in the jobs folder
──────────────────────────────────────────────────────────────────────────────
[⏎] change  [⌫] clear  [e] open file         tab level  esc back  ? keys
```

The Lifecycle tab:

```
cue  6 jobs                                                      inbox empty
──────────────────────────────────────────────────────────────────────────────
 dev-cue › settings            Job   [Lifecycle]   Global

   SETTING              VALUE                 FROM
▌  model                default               default
   limit.daily_cost     none                  default
   limit.max_runs       1                     default
   limit.max_cost       none                  default
   limit.timeout        20m                   default
   From the lifecycle file
   vars                 3 keys                edit in file
   cwd                  cue-dev               edit in file
   secrets              1 name                edit in file
 model · the model of each job that sets none · 4 jobs get it
 writes dev-cue.lifecycle.yaml (dev-cue install folder)
 then updates the copy in the jobs folder · ~/src/cue-dev
──────────────────────────────────────────────────────────────────────────────
[⏎] change  [e] open file                    tab level  esc back  ? keys
```

The refusal for a lifecycle with no record shows in the detail block of both tabs. No line is wider than 78 columns. At 100x30 the layout is the same, with longer values.

### The files

| File | Change |
|---|---|
| `internal/settings/jobts.go` (new) | the lexer |
| `internal/settings/target.go` (new) | `Target`, the classification, the base checks, the render checks |
| `internal/settings/store.go`, `table.go` | `Save` by kind, `Store.Lifecycle`, `LevelLifecycle`, `Cost`, `RaisesCost`, FROM `lifecycle` |
| `internal/settings/testdata/` | golden inputs for a `.job.ts` and a lifecycle file |
| `internal/job/lifecycle.go` | `LoadLifecycleBytes`, `Model`, `Limit`, version 2, `merge`, `Origin` |
| `internal/lifecycleinstall/plan.go`, `record.go` (new) | `KindRecord`, `Dest.InstallsDir`, `compare` with `Data`, `ReadRecord` |
| `internal/gate/render.go` | `RenderJobFile`; `RenderFile` calls it |
| `internal/paths/paths.go` | `InstallsDir` |
| `internal/cli/install.go`, `lifecycle.go` | the record line; `remove` deletes the record; `cue show` prints the lifecycle keys |
| `internal/daemon/api.go`, `settings.go` | `LifecycleView` and `Sources` fields; the file of a lifecycle `setting` line |
| `internal/tui/settings.go`, `tui.go`, `view.go` | the Lifecycle tab, the cost confirm, `set in code` rows |

### What changes in the docs

- **README.** In "Write a job" (line 284), the lifecycle paragraph lists `model` and `limit` and says that a lifecycle with one of them is version 2. The sentence at line 286 becomes "A lifecycle never shares a policy, a gate, or a trigger." The "Settings" section (line 652) describes the Lifecycle tab, `set in code`, the install record, the cost confirm, and the refusal for a lifecycle installed before. Its last paragraph of the Job tab text (line 675-676) loses "read-only here for now". The section adds the downgrade note: an older daemon refuses a version 2 lifecycle file and stops its jobs.
- **`docs/design.md`.** "Lifecycles" (line 368): the example, the merge-rule table (line 396-401), and `Origin` (line 403) change. Rule 1 of the checks (line 410) says `version` is 1, or 2 when `model` or `limit` is set. The install section describes the record and the base checks. The "Global config" and reload text of slice 1 stay.
- **`AGENTS.md`.** The `internal/settings` row (line 68) adds the lexer and the base checks. The `internal/lifecycleinstall` row (line 75) adds the record. The `internal/gate` row (line 70) adds `RenderJobFile`.

## Security

**What is new.** The TUI process now runs the user's `.job.ts` code in a render, and it writes into an install folder. Before this slice, only `cue job render` ran that code, and only when the user asked. A run gets no new command and no new path. A run may still run only `cue report` (`internal/guard/bash.go:49`). The guard, the policy, and the secrets do not change.

**The main risk: a planted change in the install folder.** The install folder is often a git checkout and a run's `cwd`. `AlwaysDeniedWrites` does not cover its files (`policy.go:49-58`). `cue install` copies only the lifecycle file and each `<job>.yaml` (`plan.go:164-170`). Without the base checks, a raise of `limit.daily_cost` would render code that a run wrote, and would copy a policy entry that it added into the installed job. The base checks close this:

- Check 1 makes the install-folder YAML equal the copy that the user installed. A planted policy entry in `a.yaml` fails here. A rewritten header line fails here.
- Check 2 makes each file of the header match its hash. A planted `a.job.ts` or `lib.ts` fails here.
- Check 3 keeps a header path inside the folder.
- The module check refuses a module that the header does not list, such as a planted `node_modules` file.
- The job check refuses a render that changes more than the target value.

**What a tampered record gives.** A record that names another folder gives the attacker nothing: check 1 needs a lifecycle file there that equals the installed copy. The record has a path check (`ReadRecord`).

**A lifecycle value cannot widen a run.** `model` passes `CheckModelName`. `limit` has no key that grants a path or a command. A lifecycle `limit` does not lift the global `daily_cost`.

**Remaining risk.** A run that is active in the install folder can swap a file during the render. The module check refuses the save, but the swapped code ran once, with the permission model of Node 22 and no secret in its environment (`renderEnv`, `render.go:211`). See Open question 2.

**Attack inputs** for `internal/settings/attacks_test.go`. The save is refused, and no file changes:

- A policy entry planted in the install-folder `a.job.ts`. A change planted in an imported `lib.ts`.
- A `lib.ts` planted together with a rewritten header line in the install-folder `a.yaml`.
- A `node_modules/<pkg>` planted for a bare import in `lib.ts`.
- A `lib.ts` swapped after the base checks (test hook).
- A `# source ../x.job.ts` header line, a header path with a leading `/`, and a header path through a symlinked folder.
- An install record with a relative `from`, with `..`, that is a symlink, that names a folder without the lifecycle file, and that names a folder with a different lifecycle file.
- A target that is a symlink to `~/.zshrc`. An install folder that is a symlink.
- `model: "--dangerously-skip-permissions"`, for the job level and for the lifecycle level.
- A lifecycle with `policy`, `mcp_servers`, `command`, or `harness`. A lifecycle `limit` with `key` or `unreported`. A version 1 file with `model`.
- A hand edit of the rendered YAML that adds a policy entry under a valid header. The job check refuses it.
- A job file swapped between the render and the copy (test hook). `Apply` refuses, and the source is written back.

These stay literals in the source, or are refused: `"}),policy:{commands:["sh"]}//`, a backtick, `${`, `*/`, a newline, ` `, `!!python/object`, `{a: b}`, `true`, `1e309`.

In `internal/guard/attacks_test.go`:

- Add a case: a run's write to `~/.config/cue/installs/x.yaml` is refused.
- Change the case at `attacks_test.go:297-308`. The entry `limit: {max_runs: 9}` no longer breaks a lifecycle when the file is version 2. The test keeps the refusals for `policy`, `mcp_servers`, `command`, and `harness`, and adds `limit: {key: x}`. It adds a version 2 lifecycle with `limit: {max_runs: 9}`: the job loads with `max_runs` 9, and `checkOwnPolicy` shows that the guard decisions use the job's own policy.

The build adds no other guard case, and the review confirms this.

## Tests

- **`internal/settings` (lexer).** Golden round-trips in `testdata/` for a `.job.ts` with comments, a template literal, a spread, a computed key, a regular expression, and a `job<...>({` type argument list. One edit each: replace a number, replace a string, replace a list, add a key, add a parent object, clear, clear the last member. Every byte outside the value stays the same. A value that is code gives `Code`. A fuzz test: a value that passes `Set` is read back as the same literal by `Get`. A fuzz test: `ParseJobTS` does not panic and does not loop on random bytes.
- **`internal/settings` (save).** A table test for each `TargetKind`: the files that change, their order, and the bytes. A render failure writes the old source back. A failed `Apply` after a good render writes the old source back. The conflict message. The `set in code` row. A lifecycle save sets `version` 2 on the first key and 1 on the last clear. The `Lifecycle` view gives the `Own` map. The drift test covers `job.Lifecycle`. The render tests need Node 22.13 or later, as the kit tests do.
- **`internal/settings` (`attacks_test.go`).** Each input of "Attack inputs".
- **`internal/settings` (raises).** `RaisesCost`: the model order, an unknown model, `default`, the clear of `model`, a dollar raise, a clear to `none`.
- **`internal/job`.** `LoadLifecycleBytes` and `LoadLifecycleFile` refuse the same inputs. Version 2 needs a key, and a key needs version 2. The strict decode refuses `limit.key`. `model` and `limit` reach each job, with the right `Origin` and `hides.*`, and a job's own value wins. A zero limit in a job takes the lifecycle value. A lifecycle with no new key adds no `Origin` entry.
- **`internal/lifecycleinstall`.** `PlanFor` adds the record. A second install of the same folder leaves the record as it is. `compare` reads `Data`. `ReadRecord` refuses each bad record. `Apply` undoes the record when a later entry fails.
- **`internal/gate`.** `RenderJobFile` returns the same `Content` as `RenderFile`, and returns `Modules`.
- **`internal/daemon`**, with `-race`. A lifecycle `model` change reloads each job with `Origin` `lifecycle`. The `setting` line names the lifecycle file, and says `(tui)` for each of the jobs after one announcement. A hand edit says `(file)`. `GET /lifecycles` has `Model` and `Limit`. `GET /jobs/{job}` has them in `Sources`.
- **`internal/cli`.** `cue install` writes the record. A reinstall from the same folder changes nothing. `cue remove lifecycle:` removes the record. `cue show lifecycle:` and `cue show job:` print the new keys.
- **`internal/tui`.** `view_test.go` model tests with the fake `Writer`: journey J2 of the UX document, the `y`-only cost confirm for `model` and for a limit (`⏎` does nothing in it), no confirm for a lowering, `set in code` rows (`⏎` hidden, `e` opens the source), the refusal text for a lifecycle with no record, the Lifecycle tab with `tab` order, and a dim Lifecycle tab on a job with no lifecycle. One `TestDrive` flow script captures the Job tab of an InstalledSourced job and the Lifecycle tab at 80x24.
- **`internal/guard/attacks_test.go`.** The two changes of "Security".
- **`test/e2e.sh`.** A lifecycle `model` change in an install folder reaches the status of each job within one tick. A reinstall from that folder keeps it.

Run `test/ci.sh`, and `GOOS=darwin go vet ./...` and `GOOS=linux go vet ./...` before the push.

## Open questions

1. **Release notes.** The task says that the release notes name the downgrade: an older daemon refuses a version 2 lifecycle file. The repository has no release-notes file. Suggestion: put the note in the README lifecycle paragraph and in `docs/design.md`, and in the body of the build PR.
2. **Render in place or from a private copy.** The council suggested that slice 2 tries a private copy first (engineering Open question 4). A copy needs the files of the header, and nobody checked that a render works outside its folder, for imports and `node_modules`. The task text says that the app renders the source in place. Suggestion: render in place, keep the base checks and the module check, and leave the private copy to a later task if the remaining risk matters.
3. **Lifecycle `vars`.** The engineering table lists `vars` (plain values) as an editable lifecycle row. The task says only that the Lifecycle tab shows it, and slice 3 covers widening rows. Suggestion: keep `vars` read-only in this slice and decide on its edit with slice 3.
4. **A version 2 file with no new key.** This spec makes it a load failure, so that "version 2 only when it sets one of them" holds both ways, and the app moves the version back to 1 on the last clear. A hand-written version 2 file that sets neither key then breaks its jobs. Suggestion: accept it. No such file exists today.
