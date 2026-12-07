# CUE-20.3: Confirms for settings that widen a run

This is slice 3 of 3 of CUE-20. Slice 1 built the write layer, the Global tab, and the Job tab for hand-written jobs. Slice 2 added sources, install folders, and the Lifecycle tab. This slice makes the rows under **Widens a run** editable, and makes each change deliberate. The design is in `docs/specs/cue-20/ux.md`, `docs/specs/cue-20/engineering.md`, and `docs/specs/cue-20.md`. This spec follows all three. It builds on the code of slices 1 and 2 as it is on main.

## Problem

Five rows change what a run can reach: `permission`, `policy`, `cwd`, `gate.env`, and `mcp_servers`. Today they show `edit in file` (`internal/settings/store.go:350`, `widensRows`; `internal/settings/table.go:157-162`). To change one, the user edits YAML by hand, and nothing says what the change allows. A hand edit of a rendered or installed job is lost at the next render or install.

Three gaps follow:

- **No deliberate step.** A policy entry, a secret name, a `cwd`, or an MCP server gives a run more power. Hooks in the project settings of a `cwd` even run outside the guard (README "Limits"). The user should see what grows and type a name before the write.
- **No way back.** After a wrong save, the user must find the old value and type it again.
- **A raise leaves the job held.** When a job hits its `limit.daily_cost`, the daemon sets a budget hold (`internal/daemon/runs.go:334-340`). A raise of the limit does not clear it. The user presses `h` in another screen. `POST /jobs/{job}/resume` (`internal/daemon/api.go:490`) would clear the hold with `over_budget=1`, but it also unpauses a job that the user paused.

## Goal

When this slice is done:

1. `permission`, `policy`, `cwd`, `gate.env`, and `mcp_servers` are editable at the levels where they exist (see "The rows"). They pass the loader of `cue job` load. A policy and a secret name also pass the checks that `cue validate` runs. The edit form shows the reason, in those words, when a value fails.
2. A change that widens a run opens the danger form of `D`. It shows what is added, one plain sentence about what runs can now do, and the `writes` lines. On the Lifecycle tab, it names the jobs that change. The user types the job name, the lifecycle name, or `global`. A wrong name keeps the confirm open with `✗ the name does not match`. `esc` goes back to the edit form with the edits kept.
3. A change that only removes needs no confirm.
4. `Store.Save` enforces the typed name. A caller that does not send the right name writes nothing, so the TUI is not the only guard.
5. `z` undoes the last change of the TUI session through the same path and the same confirm. It keeps no state on disk. It shows in the key bar only after a change.
6. A raise of a job's `limit.daily_cost` clears the job's budget hold when the new limit is above today's spend. The edit form names the hold. The flash says that the hold cleared. A job that the user paused stays paused.
7. The attack inputs of the engineering document ("Attack inputs") hold for a widening save: planted source and install-folder inputs cannot ride along with it.
8. The README and `docs/design.md` describe the confirms, `z`, and the hold clear.

## Not in scope

- `policy.egress`, `policy.spike`, `policy.system_tls`, and `policy.max_egress`. They stay `edit in file`. An egress rule is an object, and a spike or a TLS flag is not a list of names. The detail block of the `policy` row says so.
- `mcp_servers` of a job that a `.job.ts` source renders. It is an object in the source, so the lexer reads it as code. The row shows `edit in file` with the reason. The other four rows work for a source.
- `vars` and `secrets` of a lifecycle. They stay `edit in file`.
- A budget-hold clear for a change on the Lifecycle tab, and for the global `daily_cost`. Only a change of one job's own `limit.daily_cost` clears a hold. The user presses `h` for the others.
- A redo, and an undo that goes back more than one change.
- A CLI command for settings. The task decides that the app is enough.
- The gate check that `cue validate` runs for a kit gate (`printGateCheck`, `internal/cli/gatecmd.go:180`). It runs the gate code, and the save must not run code beyond the render.
- A change to the guard, the policy rules, or `config.yaml` keys.

## Design

### The rows

The table (`internal/settings/table.go:63`) gets five rows, and `Other` (`table.go:156`) loses its five "widens (slice 3)" entries. `Row` gets a bool `Widens`.

| Row | Levels | Kind | The value |
|---|---|---|---|
| `permission` | job | `KindChoice`: `auto`, `ask`, `plan`, `dontAsk` | one of the four names |
| `policy` | job | `KindPolicy` | ten lists, named by the new field `Row.Group` |
| `cwd` | job, lifecycle | `KindPath` | a folder |
| `gate.env` | job | `KindList` | secret names |
| `mcp_servers` | job | `KindServers` | one server for each line |

`Row.Group` for `policy` is `read`, `write`, `commands`, `skills`, `agents`, `mcp`, `repos`, `web`, `hosts`, `env`. These are the string lists of `job.Policy` (`internal/job/job.go:103-123`). A test reads the fields of `job.Policy` with reflection, and fails when a field is in neither `Row.Group` nor `Other` (`policy.egress`, `policy.spike`, `policy.system_tls`, `policy.max_egress`).

`Parse` (`table.go:239`) checks the one-line kinds:

- **`KindChoice`.** One of the four names. `bypassPermissions` gets `permission bypassPermissions is refused`, the words of `Job.Validate` (`job.go:388-389`). Another word gets `type one of auto, ask, plan, dontAsk`.
- **`KindPath`.** One line. It starts with `/` or `~/`, and names an existing folder. The check follows `expandHome` (`job.go:286-287`). A clear is allowed.

A list kind has no one-line `Parse`. The form of "The list form" makes its `Value`.

`Value` (`table.go:231`) gets three fields. Each is used only by its kind:

```go
List    []string            // KindList: the entries, in order
Lists   map[string][]string // KindPolicy: the lists that changed, by name
Servers []Server            // KindServers: the servers that the user wants
```

`Server` has `Name`, `Command`, and `Args`. A line of the servers form is `name command arg…`, split on spaces. An argument that has a space is not possible in the form. The row then shows `edit in file` for a server that has one.

### The YAML writer gets lists and blocks

The writer changes only scalars today. `valueSpan` refuses a value that is not a scalar (`internal/settings/yamlwrite.go:212`), and `Set` refuses it too (`yamlwrite.go:394`). The widening rows need three changes in `yamlwrite.go`:

- **`SetNode(raw []byte, path []string, n *yaml.Node) ([]byte, error)`.** It replaces the value of the key at `path` with a list or a mapping. When the old value is a flow list on one line, the new list is a flow list on one line. Otherwise it is a block. A missing key goes at the end of its block, as `Set` does (`yamlwrite.go:390`). An entry is made as `StringScalar` makes it (`yamlwrite.go:38`), so `true`, `{a: b}`, and `- x` stay strings.
- **`Clear` takes a list or a mapping.** It removes the key line and the lines of its block. It finds the end with `blockEnd` (`yamlwrite.go:312`). A parent mapping with no child left goes too, as today (`yamlwrite.go:512-517`).
- **The refusals.** `SetNode` and `Clear` refuse, with `ErrCannotSplice`, a value that has an anchor, an alias, or a tag; a block that has a comment line inside it; or a value that is not at the root of a block mapping. The row then shows `edit in file: <reason>`. A comment above the key stays. The refusal keeps the rule of slice 1: every byte outside the value stays as it was.

`verify` (`yamlwrite.go:534`) already decodes the old and the new bytes and requires that only the target changed. It works for a list or a mapping, because `setPath` takes any value. A servers write passes the decoded `map[string]any`.

The lexer needs no new function. `JobTS.SetList` (`internal/settings/jobts.go:705`) writes a list of strings, and `Set` writes a string. `sourcePath` (`internal/settings/target.go:242`) already maps `gate.env` to `env`. `permission`, `cwd`, `gate.env`, and the ten `policy.*` lists have these paths in a source: `permission`, `cwd`, `env`, and `policy.<list>`. `CanSet` (`jobts.go:665`) returns `ErrSetInCode` for `mcp_servers`, which is an object. `sourceRow` (`store.go:328`) then shows `set in code` for a computed value, and the new `edit in file` reason for the servers row.

### The checks before a save

A new value passes three checks, in this order:

1. **The loader.** `job.LoadBytesIn` runs `Job.Validate` (`job.go:356`). `Validate` already calls `ValidatePolicy` (`job.go:449`, `internal/job/policy.go:225`), `validateMCPServers` (`job.go:532`), and `Gate.validate` (`job.go:627`). So the policy checks of `cue validate` are in the loader. The words are the same: `policy.commands "gh" is a wildcard verb; list each verb, such as "gh pr view"`.
2. **The secret names.** `cue validate` also checks that each secret name has a source (`internal/cli/cli.go:1345-1358`). The check moves to two new functions, and both commands call them:
   - `(*job.Job).SecretNames()` takes the body of `secretNames` (`internal/cli/gatecmd.go:212`): `policy.env`, the gate `env`, and the webhook secret.
   - `config.CheckJobSecrets(j *job.Job, secrets map[string]config.SecretSource) []error` calls `config.CheckSource` for each name. `config` imports `job`, so the function lives in `config`.

   The save reads `config.yaml` with `config.ParseChecked` (`store.go:591`) for the secrets. It shows the error as `cue validate` does, such as `secret GH_TOKEN has no source`.
3. **The expected job.** See "The widening".

A failure of check 1 or 2 keeps the edit form open and shows the words under the input (see "The list form"). A failure at save time, after the form has closed, shows as `not saved: …` as in slice 1.

### The widening

A new file, `internal/settings/widen.go`, holds the one rule for "widens". It compares two loaded jobs. This works for every file kind and level, and it does not depend on the key that the user edited.

```go
type Widening struct {
    Items  []WideItem // what is added, in a stable order
    Jobs   []string   // Lifecycle tab: the jobs that change
    Expect string     // the name that the user types
}
type WideItem struct {
    Text string // "+ policy.commands: gh pr view"
    Says string // "Runs of board-build can now run gh pr view with no prompt."
}
func Widens(old, new *job.Job) []WideItem
```

`Widens` returns an item for each of these differences, and nothing else:

| Difference | `Text` | `Says` |
|---|---|---|
| an entry in a `policy` list of `new` that `old` lacks | `+ policy.<list>: <entry>` | by list, see below |
| a name in `Gate.Env` of `new` that `old` lacks | `+ gate.env: <name>` | `The gate of <job> can now read the secret <name>.` |
| a server in `MCPServers` of `new` that `old` lacks | `+ mcp_servers.<name>: <command> <args>` | `Runs of <job> now start the MCP server <name>, which runs <command> on this machine.` |
| `old` has servers and `new` has none | `− mcp_servers: all servers` | `Runs of <job> now get every MCP server of your Claude Code setup.` |
| `Cwd` differs | `~ cwd: <old> → <new>` | `Runs of <job> now start in <new>. A run loads the Claude Code project settings of its folder, and their hooks run outside the guard.` |
| `Permission` ranks higher in `new` | `~ permission: <old> → <new>` | `Runs of <job> now ask less: <new>.` |

A list entry has one sentence for each list: `read` says `can now read <entry>`, `write` says `can now write <entry>`, `commands` says `can now run <entry> with no prompt`, `skills` says `can now use the skill <entry>`, `agents` says `can now start the subagent <entry>`, `mcp` says `can now call the MCP tool <entry>`, `repos` says `can now reach the repository <entry>`, `web` says `can now fetch <entry>`, `hosts` says `can now connect to <entry>`, and `env` says `can now ask for the secret <entry>`. A secret shows by name only.

The rank of a permission is `plan` 0, `ask` 1, `dontAsk` 2, `auto` 3. See Open question 1. A clear of `permission` goes to `auto`, so it widens from any other mode. A change of `cwd` always widens, also a clear, because a clear moves the run to another folder. A removal of an entry, a server, or a name is not a difference that `Widens` reports.

`Says` is one sentence for each kind of item. When a save adds several items of one kind, the form shows each `Text` line and one `Says` line for the kind, with the entries joined by commas.

**Who calls it.**

- **Job tab.** `Widens(oldJob, newJob)`.
- **Lifecycle tab.** The save loads each job of the lifecycle twice, with the old lifecycle and with the new one. It collects the items of each job. `Jobs` names each job that has an item. A job that sets its own `cwd` has no difference, so it is not named. When `Jobs` is empty, the change does not widen.
- **A source.** `newJob` is the expected job of "The write" below. It is not the render. The render check (`checkRenderJob`, `target.go:318`) then requires that the render equals the expected job, so the confirm lists what the render writes.

`Expect` is the job name for the Job tab and the lifecycle name for the Lifecycle tab. It is `global` for a change that has no job and no lifecycle. No widening row exists at the global level in this slice, so `global` is for the form of a later row, and the Words table of the UX document lists it.

### The store API

```go
type Change struct {
    …                  // slice 1 and 2 fields
    Confirm string     // the name that the user typed, for a widening change
}
type NeedsConfirm struct{ W Widening }  // implements error

func (s *Store) Check(c Change) (*Widening, error) // no write, no render, no announce
```

`Check` runs steps 1 to 6 of the write of slice 2 ("The write" in `docs/specs/cue-20.2.md`), and the secret check above. It stops before a render. For a source, it builds the expected job from the old YAML with the target value set, as the first half of `checkRenderJob` does. It returns the `Widening`, or `nil` when the change does not widen. The TUI calls it from the form check, so the user sees a failure under the input and the confirm before any write.

`Save` runs the same steps. Before its first write it calls the same code, and it returns `*NeedsConfirm` when the change widens and `c.Confirm` is not `Widening.Expect`. The comparison is exact. The TUI trims the typed text; `Save` does not. A refusal writes no file, runs no render, and calls neither `Announce` nor `Reload`. The `Writer` interface (`store.go:108`) gets `Check`; the fake of `view_test.go` follows.

`saveJob` changes at one point. Today `newJob` is known only after a render for a source (`store.go:726`). The expected job is made earlier, from `oldYAML` and the new value, with the code that `checkRenderJob` has. That code splits into `expectedJob(...)` and the comparison. `checkRenderJob` takes `want any` in place of `v Scalar`, so that it takes a list or a mapping.

`saveLifecycle` (`store.go:753`) already loads each job with the new lifecycle (`store.go:799-812`). It also loads each job with the old one, and calls `Widens` for each.

### The undo value

`Result` (`store.go:96`) gets `Undo *Change`. `Save` builds it from the old bytes:

- When the file set the key at this level, `Undo` carries the old value. A list or a mapping comes from the decoded old file.
- When it did not, `Undo` is a clear.
- `Hash` and `Hashes` are the hashes of the files after the write. A later hand edit then makes the undo fail with the conflict message of slice 1.
- `Confirm` is empty. An undo that widens (it puts back an entry that the user removed) needs its own confirm, from the same code.

### The list form

The forms of slice 1 have one input (`newForm`, `internal/tui/tui.go:544`) and show the info lines after each input (`overlayForm`, `internal/tui/view.go:1833-1845`). The list kinds need a form with one input for each entry. The form has these parts:

- **`listForm(title, groups []listGroup, …)`** in `internal/tui/settings.go`. A `listGroup` has a label (`commands`, `gate.env`, `mcp_servers`) and its entries. The form makes one input for each entry, and one empty input at the end of each group. Typing in the last input of a group adds a new empty input below it. An empty input is dropped when the form is saved. So an entry is added by typing in the empty input, and removed by clearing its input.
- **Keys.** `tab` and `down` move to the next input. `shift+tab` and `up` move back. `ctrl+s` saves, and `⏎` also moves to the next input. These are the keys of the existing multi-input form (`tui.go:488-531`).
- **View.** The overlay shows a dim label line before the first input of a group. It shows at most 8 inputs, and scrolls to keep the focus in view. It shows the red error line, then the dim info lines once, at the end. This is a new branch in `overlayForm` for a form with more than one input and `info`.
- **The policy form** has one group for each list of `Row.Group`, in that order. A list with no entries shows one empty input. The `servers` form has one group, `mcp_servers`, with a line `name command arg…` for each server.
- **The check.** `form.check` (`tui.go:211`) calls `Writer.Check`. A failure shows under the inputs as `✗ <reason>`. The form stays open, and the entries stay.
- **An entry with a newline or a control character** cannot be typed in one line, so no extra rule is needed. A comma has no meaning in an entry.

An entry that `StringScalar` cannot write as one line, or that the lexer refuses, shows the reason from the writer.

### The confirm form

A widening change opens the danger form. It reuses the `form` type with `danger` and `confirmText` (`tui.go:202-204`, the `D` case at `tui.go:1082-1112`). Three changes make it fit this use:

- **`form.back *form`.** `esc` returns to `back` and not to the screen. The edit form is the same object, so its inputs keep the edits. The key line reads `[esc] back to the edit`.
- **A check on the name.** `D` closes the form on a wrong name and shows a flash (`tui.go:1098-1100`). The widen confirm uses `check` and `errLine` (`tui.go:497-502`), so a wrong name keeps the form open and shows `✗ the name does not match` in red. The `D` form does not change.
- **The key line.** `overlayForm` shows `[⏎] delete` for a `confirmText` form (`view.go:1855-1859`). It shows `form.verb` when that is set, and `delete` when it is not. The widen confirm sets `verb` to `confirm`.

The form shows, in this order:

1. The title: `Widen job:board-build?` or `Widen lifecycle:dev-cue?`.
2. The `Text` line of each item.
3. One `Says` line for each kind of item.
4. On the Lifecycle tab, `4 jobs change: board-build, … ` (the names that `Widening.Jobs` holds).
5. The `writes` lines of the Settings screen (`m.writesLines`, `settings.go:262`).
6. `type board-build to confirm`, the input, and the red error line.

The confirm calls `Save` with `Confirm` set to the trimmed text. `Save` checks it again.

### Undo

`model` gets `undo *undoState`. It holds the `Change` of `Result.Undo`, the text for the flash, and the name of the file. It lives in memory only. `settingSaved` (`settings.go:461`) sets it after a good save and after a good undo. A save of another row replaces it. A failed save leaves it as it was.

- **`z`** (a new case in `settingsKey`, `settings.go:204`) runs the undo. It sends the stored `Change` through `settingEdit`'s own path: the form check, the widening confirm, `Save`. An undo of a removal that puts an entry back opens the widen confirm. An undo of an addition needs none.
- **After an undo** the slot is empty, so a second `z` does nothing and says `nothing to undo`. A second `z` therefore never redoes. See Decisions made in the summary.
- **The key bar.** `settingsKeys` (`settings.go:655`) adds `z undo` only when `m.undo` is set. The help overlay lists `z`.
- **The flash** of an undo reads `undid: <key> <new> → <old> in <file>`.
- **No state on disk.** Leaving the TUI drops the slot. `u` keeps its meaning, resume.

### The budget hold

**The daemon call.** The new call is `POST /jobs/{job}/holds/budget/release`. It is separate from `resume`, and it never changes the paused flag. A new method `Daemon.ReleaseBudgetHold(name)` in `internal/daemon/actions.go`, beside `ClearHold` (`actions.go:419`):

1. Return `released: false` when the job is not loaded or has no budget hold.
2. Read the loaded job's `Limit.DailyCost` and `Store.CostToday(name)`. These are the values that `dispatch` compares (`runs.go:334`).
3. When the limit is 0 (no limit), or `CostToday` is below the limit, call `Store.SetHold(name, "budget", "")`. Return `released: true`.
4. Otherwise leave the hold. Return `released: false` with `limit` and `spent`.
5. Call `poke` and publish `jobs`, as the clear route does (`api.go:527-528`).

The response is `{"released": bool, "limit": 10, "spent": 4.98}`. The check is in the daemon, so the daemon decides with the spend of that moment, and the TUI has no race with a run that ends. The condition is the opposite of the one that sets the hold (`CostToday >= DailyCost`). A hold that the daemon does not release would come back at the next dispatch anyway.

**The TUI.**

- **The form.** For `limit.daily_cost` on the Job tab, when `m.data.jobs` shows a `budget` hold for the job, `valueInfo` (`settings.go:283`) adds the line `board-build has a budget hold · the save clears it when the limit is above today's spend`. It wraps in 78 columns.
- **After the save.** When the key is `limit.daily_cost`, the job has a budget hold, and the change raised the limit (a higher value, or a clear to `none`), the TUI calls the release route after `Save` and its reload. It reads `released`.
- **The flash.** `limit.daily_cost $5 → $10 in board-build.job.ts · applies at the next check; running runs keep $5 · cleared the budget hold`. When the daemon keeps the hold: `… · the budget hold stays: $4.98 is spent and the limit is $5`. With no daemon, the save flash is the slice 1 text, and no call runs.
- **Undo.** `z` writes the old limit back. The daemon sets the hold again at its next dispatch when the spend is at the old limit or above (`runs.go:334-340`). So undo restores both with no extra call. A test shows it.

### Screens (80x24)

The Job tab shows the five rows as editable. The rows under **Widens a run** now show their values and FROM, as the UX document draws them. `⏎` and `⌫` show in the key bar as for any editable row. The `policy` row shows `12 entries`. The detail block says which lists the form edits, and names `policy.egress`, `policy.spike`, `policy.system_tls`, and `policy.max_egress` as edited in the file:

```
cue  6 jobs                                                      inbox empty
──────────────────────────────────────────────────────────────────────────────
 board-build › settings        [Job]   Lifecycle   Global

   SETTING              VALUE                 FROM
   limit.timeout        30m                   lifecycle
   model                sonnet                lifecycle
   trigger.every        10m                   job
   gate.model           haiku                 job
   Widens a run
   permission           auto                  default
▌  policy               12 entries            job
   cwd                  cue-board             lifecycle
   gate.env             2 names               job
   mcp_servers          none                  default
 policy · what a run may read, write, run, and reach · widens what a run may do
 lists: read write commands skills agents mcp repos web hosts env
 egress, spike, system_tls, max_egress: edit in the file
 writes board-build.job.ts (dev-cue install folder)
──────────────────────────────────────────────────────────────────────────────
[⏎] change  [⌫] clear  [e] open file    [z] undo   tab level  esc back  ? keys
```

The policy form, with one group for each list and one input for each entry (shown here for `commands`, scrolled):

```
 Change policy of job:board-build
 commands
 › gh pr view
 › gh pr diff
 › gh
 › 
 ✗ policy.commands "gh" is a wildcard verb; list each verb, such as "gh pr view"
 was 12 entries
 writes board-build.job.ts (dev-cue install folder)
──────────────────────────────────────────────────────────────────────────────
[ctrl+s] save  tab next field  esc cancel
```

The widen confirm. The wrong name keeps the form open:

```
 Widen job:board-build?
 + policy.commands: gh pr view
 Runs of board-build can now run gh pr view with no prompt.
 writes board-build.job.ts (dev-cue install folder)
 type board-build to confirm
 › board-bild
 ✗ the name does not match
──────────────────────────────────────────────────────────────────────────────
[⏎] confirm  [esc] back to the edit
```

The Lifecycle tab shows `cwd` as an editable row under **Widens a run**. `vars` and `secrets` stay under **From the lifecycle file**. The confirm there adds the line `2 jobs change: board-build, board-test` and asks for `dev-cue`.

No line is wider than 78 columns. At 100x30 the layout is the same, with longer values.

### The flash and the log

- **Flash.** `permission ask → auto in board-build.job.ts · applies at the next run; a running run keeps ask`. A row of this slice applies to the next run, because a run's policy is fixed when the run starts. The `policy` row shows `12 entries → 13 entries`.
- **Log line.** A count hides a swap of two entries, so the `setting` line for these rows shows the entries. The daemon compares a full text for each of the five rows (`settings.JobLogValues`, new) and prints `+entry` and `−entry` for a list: `setting policy.commands +gh pr view in board-build.job.ts (tui)`. A secret shows by name. A hand edit logs the same line with `(file)`. This changes `logSettings` (`internal/daemon/settings.go:128`) for these five keys only. The other rows keep `old → new`.

### The files

| File | Change |
|---|---|
| `internal/settings/table.go` | five rows, `Row.Widens`, `Row.Group`, the kinds, `Parse` for choice and path, `Value` fields, `JobValues`, `JobLogValues`; `Other` loses five entries |
| `internal/settings/widen.go` (new) | `Widening`, `Widens`, the permission rank, the sentences |
| `internal/settings/store.go` | `Check`, `Confirm`, `NeedsConfirm`, `Result.Undo`, `expectedJob`, the editable widening rows in `jobView` and `Lifecycle`, `saveJob` and `saveLifecycle` call `Widens` |
| `internal/settings/target.go` | `checkRenderJob` takes `want any`; the `expectedJob` split |
| `internal/settings/yamlwrite.go` | `SetNode`, `Clear` for a list or a mapping, the refusals |
| `internal/job/job.go` | `(*Job).SecretNames()` |
| `internal/config/secrets.go` | `CheckJobSecrets` |
| `internal/cli/gatecmd.go`, `cli.go` | `cue validate` calls `SecretNames` and `CheckJobSecrets` |
| `internal/daemon/actions.go`, `api.go` | `ReleaseBudgetHold` and its route; the log line for the five rows (`settings.go`) |
| `internal/tui/settings.go`, `tui.go`, `view.go` | the list form, the confirm form, `back`, `verb`, `z`, the hold line and the release call, the key bar |
| `test/drive/widen.txt` (new) | the `TestDrive` script |

### What changes in the docs

- **README.** The "Settings" section (line 698-704) lists the five rows as editable, and says that a widening change asks for the typed name. It describes the list form, `policy.egress` and the others that stay in the file, `z`, and the budget hold clear. It names the confirm that `Save` enforces. The sentence "Rows that widen a run … show as `edit in file`" goes. The sentence about `gate.model` of a source stays.
- **`docs/design.md`.** The "Settings screen" paragraph (line 300-317) names `Widens`, the typed name in `Save`, and the undo. The API table (line 1458 and after) gets a row for `POST /jobs/{job}/holds/budget/release`: no CLI command, and the TUI key `,` (Settings). The text on the daemon states why the call is not `resume`. The text on the guard and the hold names the new call.
- **`AGENTS.md`.** The `internal/settings` row adds `widen.go`. The `internal/daemon` row adds the release call.

## Security

**What is new.** The TUI can write five settings that widen what a run can reach. Before this slice, only a hand edit could. The guard, the policy rules (`AlwaysDeniedWrites`, `egressCommands`, `refusedCommands`), and the secrets do not change. A run gets no new command and no new path. A run may still run only `cue report` (`internal/guard/bash.go:49`), so it cannot call the new daemon route.

**What the change allows that was refused before.** The app now adds a policy entry, a secret name, an MCP server, a `cwd`, or a higher permission. Each such write needs the exact name of the job or the lifecycle. `Save` enforces this, not only the TUI. The rules that decide what a policy may hold stay in `ValidatePolicy`, and the app cannot go around them: the loader refuses a wildcard verb, a shell, an interpreter, a nested agent, an egress command in `policy.commands`, and `bypassPermissions`.

**The main risk: a widening that arrives unseen.** Two inputs can add a widening that the user did not type:

- **A planted change in the install folder or the source.** The base checks of slice 2 refuse a file that is not the installed copy or the last render. The expected-job check refuses a render that changes more than the target. This slice runs `Widens` on the expected job, which is made from the checked bytes. The render check then requires the render to equal it. So the confirm lists what the render writes, and nothing else.
- **A caller that skips the TUI.** `Save` refuses without the typed name. The name must be the job name or the lifecycle name that the widening affects. The name of another job does not match.

**Other rules.**

- A list entry, a server line, and a `cwd` stay literals: `StringScalar` and `json.Marshal` quote them, and `verify` and the lexer read the file back. An entry cannot break out of its field.
- The confirm and the form show secret names, never values.
- `cwd` must be an absolute or `~/` path to an existing folder. A change of `cwd` always asks.
- A server change drops the `env` of a server whose line changed. The confirm lists that server as a removal and an addition.
- The release route never changes the paused flag. It clears a hold only when the limit is above today's spend, or is none.
- The undo keeps no `Confirm`. An undo that widens asks again.

**Remaining risk.** The same as slice 2: a run that is active in the install folder can swap a file during the render. The module check refuses the save, but the swapped code ran once.

**Attack inputs** for `internal/settings/attacks_test.go`. The save is refused, and no file changes, no render runs, and no announce goes out:

- A widening save with an empty `Confirm`, with a wrong name, with the name of another job, with the lifecycle name on the Job tab, with `global`, with the name plus a space, and with the right name in other case.
- A planted `policy.commands` entry in the install-folder `a.job.ts`, in an imported `lib.ts`, and in `a.yaml`, while the user adds a different entry with the right name. The base checks refuse it.
- A `lib.ts` planted together with a rewritten header line in `a.yaml`, during a `permission` change.
- A `node_modules/<pkg>` planted for a bare import in `lib.ts`, during a `cwd` change.
- A source that adds `policy.commands: ["sh"]` on its own when the target is `permission`. The render check refuses it, and the old source is written back, also when the user typed the right name.
- A `lib.ts` swapped after the base checks (test hook), during a widening save.
- A target that is a symlink to `~/.zshrc`, for each of the five rows.
- `permission: bypassPermissions`, `permission: "auto\nx"`, and an unknown mode.
- `policy.commands` entries `gh`, `sh`, `bash -c x`, `curl https://x`, `gh pr comment`, `go test`, and `* *`. `policy.repos` with `*`. A policy with `gh pr view` and no `policy.repos`. Each gets the `cue validate` words.
- A `policy.env` or `gate.env` name that has no source in `config.yaml`, and a lowercase `gate.env` name.
- An `mcp_servers` line with a name that has `/`, `..`, or a space, an empty command, and a policy `mcp` tool of a server that is not in the list.
- A `cwd` that is relative, has `..`, has a newline, names a file, or does not exist.
- A lifecycle `cwd` change with the job name as `Confirm`. It needs the lifecycle name. A job that sets its own `cwd` is not in `Widening.Jobs`.
- An undo whose files changed on disk. It writes nothing and shows the conflict message.
- An undo that puts a removed entry back, with no `Confirm`.

These stay literals in a YAML list and in a source list, or are refused: `"}),policy:{commands:["sh"]}//`, a backtick, `${`, `*/`, a newline, a tab, `!!python/object`, `{a: b}`, `true`, `1e309`, `- x`, `# x`, `a: b`, `&a`, `*a`, and U+2028.

In `internal/daemon` tests: the release route does not unpause a paused job, and it keeps the hold when the spend is at or above the limit.

No change is needed in `internal/guard/attacks_test.go`. The review confirms this.

## Tests

- **`internal/settings` (widen).** `Widens` for each row of the table of "The widening": an added entry in each of the ten lists, an added secret name, an added server, a cleared `mcp_servers`, a `cwd` change and a `cwd` clear, and each permission pair. A removal gives no item. A permission clear. The sentences by list. The lifecycle case: the jobs that change, and a job with its own `cwd`.
- **`internal/settings` (yaml writer).** Golden round-trips in `testdata/` for `SetNode` and `Clear` on a block list, a flow list, a missing key, a list with a comment inside (refused), an anchor (refused), and a servers mapping. Every byte outside the value stays equal. `verify` fails on a splice that moves another key. A fuzz test: a list that passes `SetNode` decodes to the same list.
- **`internal/settings` (save).** A table test for each row and each `TargetKind` that supports it: the files, their order, and the bytes. `Save` without `Confirm` refuses and writes nothing. `Save` with the right name writes. `Check` returns the same `Widening` as `Save`. `Result.Undo` for a set key, an unset key, a list, and a servers map. A servers edit keeps the `env` of an unchanged server. The `mcp_servers` row of a source shows `edit in file`. The drift test covers `Row.Group` and the `job.Policy` fields. The render tests need Node 22.13 or later, as the kit tests do.
- **`internal/settings` (`attacks_test.go`).** Each input of "Attack inputs".
- **`internal/job`.** `SecretNames` returns the names in the order that `secretNames` did. A refactored `cue validate` prints the same secret words.
- **`internal/config`.** `CheckJobSecrets` for a missing source, a good source, and no name.
- **`internal/daemon`**, with `-race`. `ReleaseBudgetHold` releases when the limit is above the spend and when there is no limit. It keeps the hold when the spend is at the limit. It does not unpause a paused job. The `setting` log line for a policy change shows `+entry` and `−entry`, and ends in `(tui)` after an announce and `(file)` after a hand edit. A raise, an undo, and a dispatch set the hold again.
- **`internal/tui`.** `view_test.go` model tests with the fake `Writer`: journey J3 (the `policy` form, `ctrl+s`, the confirm, the right name); a wrong name keeps the confirm open with the red line; `esc` returns to the edit form with the entries; a removal saves with no confirm; the failure under the form for `gh`; the list form adds and drops entries, and scrolls; the servers form; `permission` and `cwd` forms; the Lifecycle tab confirm with the jobs line; `z` after each kind of change, the key bar showing `z` only after a change, a second `z` doing nothing, and an undo that widens opening the confirm; the hold line in the form, the release call after a raise, the flash for a cleared hold and for a kept hold, and no call when the daemon is down. The 80x24 and 100x30 widths fit.
- **`TestDrive`.** The new script `test/drive/widen.txt` captures the Job tab with the five rows, the policy form with a failing entry, the widen confirm with a wrong name, and the Lifecycle tab confirm, at 80x24. The summary of the build PR carries the captures.
- **`test/e2e.sh`.** A `permission` change in a hand-written job, saved with the typed name, shows in `cue show job:<name>` after one tick. A save without the name changes nothing.

Run `test/ci.sh`, and `GOOS=darwin go vet ./...` and `GOOS=linux go vet ./...` before the push.

## Open questions

1. **The order of permission modes.** The approved text says "a mode that asks less" and the code does not rank the modes. Only `plan` differs in the harness (`internal/harness/claude.go:110-113`); `auto`, `ask`, and `dontAsk` all run as `dontAsk`. Suggestion: rank `plan` 0, `ask` 1, `dontAsk` 2, `auto` 3, so a move to a higher number widens. `auto` is the default and the most open mode. The reviewer can change the order in one table.
2. **A comment inside a list or a servers block.** The writer refuses it, so the row shows `edit in file`. This keeps the rule that every byte outside the value stays as it was. Real policies often have a comment between entries. Suggestion: refuse in this slice, and measure how often it happens before a later task keeps comments.
3. **`mcp_servers` of a source.** The row shows `edit in file` for a job that a `.job.ts` source renders. The lexer reads only numbers, strings, and lists of strings. Suggestion: accept this. A lexer for objects is a task of its own.
4. **A server edit drops its `env`.** The form has only `name command arg…`. Suggestion: accept this, and name the dropped `env` in the confirm. The alternative is a form field for `env`, which can hold a secret value.
5. **Release of a budget hold for the lifecycle level.** A raise of a lifecycle `limit.daily_cost` does not clear the holds of its jobs. Suggestion: leave it, and let the user press `h`. UX decision 10 speaks of one job's limit.
6. **J3 uses `gh`.** The UX journey adds `gh` to `commands`. `ValidatePolicy` refuses `gh` as a wildcard verb (`policy.go:235`). This spec uses `gh pr view` with `policy.repos` in the tests, and keeps `gh` as the failing example. Suggestion: change the journey text when the build edits the docs.
