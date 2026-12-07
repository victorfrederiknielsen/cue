# CUE-20 Engineering: Change settings quickly, globally and per job

## Summary

**Two gaps in today's code come first.** `config.Load` drops a decode error
(`internal/config/config.go:61`), so a `config.yaml` with one typo silently gets the
defaults: `daily_cost` then becomes $20. And the daemon reads `d.cfg` from several
goroutines with no lock (`queue.go:259`, `runs.go:395`, `api.go:396`). Both must close
before the daemon reloads `config.yaml`.

**A render runs code.** A render with `TrustSource` false still runs the top-level code of
the source and its modules (`internal/gate/kit/run.ts:67`). The permission model lets that
code read the source folder (`internal/gate/render.go:150-152`), and the network block is
only a JavaScript stub (`run.ts:36-50`). So the app renders a source only when every file
that the render loads is the file that the user last installed or rendered.

The design: a new package, `internal/settings`, holds one table of settings and one write
path, and the TUI process calls it. Each write replaces only the bytes of one value, and
the new bytes pass the loader of `cue job` load. A source edit renders, and the app checks
that only the target value changed. The daemon reloads `config.yaml` on an mtime change
and keeps the last good config when a load fails.

## Design

### `internal/settings` (new)

The package holds the settings table, the readers, and the writers. Unit tests drive it
with no terminal and no daemon.

**The table.** One Go slice, one row per setting: the key path (`limit.daily_cost`), the
levels (job, lifecycle, global), the type, the check, the widen class, the cost class, and
whether the app can edit it. The TUI rows, the checks, the confirms, and the `setting` log
line all read from it. A test fails when a field of `job.Job`, `job.Lifecycle`, or
`config.Config` (`config.go:14-34`) is neither in the table nor on the "edit in file" list.

| Level | The app edits | Edit in file (UX decision 17) |
|---|---|---|
| global | `daily_cost`, `max_runs`, `max_gates`, `max_runs_per_hour`, `notify`, `keep_runs` | `harnesses`, `secrets`, `webhooks`, `path` |
| lifecycle | `model`, `limit.*`, `cwd`, `vars` (plain values) | `secrets`, `jobs` |
| job | `model`, `limit.*`, `trigger.every`, `trigger.cron`, `gate.model`, `permission`, `policy.*` lists, `cwd`, `gate.env` (`env` in a source), `mcp_servers` | `command`, `trigger.webhook`, `harness`, `skill`, `prompt` |

A value that a source computes, not a plain literal, is "set in code" (UX decision 5).

**The edit** replaces the byte span of one value:

- **YAML.** A `yaml.Node` decode finds the span (line and column). The writer never
  encodes the whole document. A new key goes at the end of its block. A new scalar is
  `yaml.Marshal` of one `ScalarNode` with an explicit tag, so `true` or `{a: b}` stays a
  string.
- **`.job.ts`.** A small Go lexer reads the `job({...})` literal: strings, template
  literals, comments, brackets. It edits a number, a string, or an array of strings;
  anything else is "set in code". The new value is `json.Marshal` output. `gate.env` maps
  to the top-level `env` of `job()` (`internal/gate/kit/gate.ts:326`).

`setHarnessPin` (`internal/cli/system.go:456-475`) loses comments today through a
`map[string]any`. It moves onto the YAML writer.

**The files of a save.**

| Save | Files, in the order of the write |
|---|---|
| global | `config.yaml` |
| hand-written job | `<jobs>/<job>.yaml` |
| job with a source in the jobs folder | the `.job.ts`, then `<job>.yaml` from the render |
| lifecycle-installed job | `<from>/<job>.yaml` (or its `.job.ts`, then the render), then `<jobs>/<job>.yaml` |
| lifecycle | `<from>/<name>.lifecycle.yaml`, then `<jobs>/<name>.lifecycle.yaml` |

Sources come before the `.yaml`, so `checkStale` (`internal/daemon/daemon.go:259`,
`daemon.go:345`) never sees a job file newer than its sources.

**The write.** A failure in any step writes nothing.

1. Refuse a symlink target or a folder that resolves elsewhere.
2. Compare each file's hash with the hash read when the form opened (UX decision 15).
3. For a source or an install folder, run the base checks (see "Security"). From here on,
   the app uses only the checked bytes in memory.
4. Make the new bytes.
5. Validate them with the loader of `cue job` load. `job.LoadFileIn`
   (`internal/job/job.go:244`) and `job.LoadLifecycleFile` (`internal/job/lifecycle.go:71`)
   take a path and take the name from it, so each splits into a bytes function that the
   path function calls. A lifecycle save also loads each of its jobs.
6. For a source: render, then run the render checks.
7. Write with `lifecycleinstall.Apply` (`internal/lifecycleinstall/apply.go:30`), which
   writes all or none. An `Entry` gets `Data []byte`; with it, `Apply` writes those bytes
   and does not read `Src` again (`apply.go:168` reads it today). `Apply` checks the step 2
   hashes again before the rename.
8. Call `POST /reload` (`internal/daemon/api.go:440`). With no daemon, the row shows
   `saved · daemon not running`.

**The render checks.** `gate.Render` (`internal/gate/render.go:111`) runs with
`TrustSource` false. Then:

- `Rendered.Modules` (`render.go:49`) must equal the files of the `# source` header, each
  with its header hash. This catches a file swapped during the render (up to twice
  `RenderLimit`, `render.go:26`) and a module that a planted `node_modules` pulls in
  (`run.ts:53-58`).
- The app loads the old job and the new render with the same lifecycle and no header
  (its hashes change, `internal/job/source.go:36-43`), sets the target value on the old
  job, and requires `reflect.DeepEqual`. This catches a value that leaves its field.

These checks cannot undo what the code did while it ran; the base checks guard that.

**Undo** (UX decision 13) writes the old value through the same path. It keeps no state
on disk.

### `internal/config`

- `LoadChecked() (Config, []string, error)` returns an error for bad syntax or a bad type,
  and a warning for an unknown key, which `Load` has never refused. It fills the defaults.
  The daemon uses it at start and at reload; `Load` calls it and drops the error.
- `Live(old, new Config) Config` copies only the six live global keys. `path`
  (`daemon.go:118`), `harnesses`, `webhooks`, and `secrets` stay read at start.

### `internal/daemon`

- `d.cfg` becomes an `atomic.Pointer[config.Config]`; one dispatch takes one snapshot.
- `reloadJobs` (`daemon.go:249`) also reloads `config.yaml` on an mtime change. On a
  failure it keeps the last good config, logs the error, and the TUI shows
  `✗ not loaded: <reason>`.
- A running run keeps its view: its limits are copied at start (`runs.go:523`, `529`), and
  a job reload swaps the job pointer (`daemon.go:304`).
- **The `setting` log line.** On each load, `reloadJobs` compares the table's rows only and
  logs `setting <key> <old> → <new> in <file> (<by>)` once per change. `<by>` is `tui` when
  the TUI announced the file's hash in the body of `POST /reload` (`api.go:440-452`), and
  `file` otherwise. The TUI announces before the rename and calls again after it.

### `internal/job`

- The loaders split as step 5 says.
- `Lifecycle` (`lifecycle.go:22`) gets `Model` and `Limit`. `merge` (`lifecycle.go:372`)
  gives them to each job without its own value, with `Origin` entries for FROM.
- A lifecycle file is version 2 only when it sets `model` or `limit`
  (`lifecycle.go:94` takes 1 or 2).
- A model name check at load: letters, digits, `.-_:[]`, no leading `-`. Today the model
  goes into argv unchecked (`internal/harness/claude.go:130`).

### `internal/lifecycleinstall`

`Apply` takes `Data` entries. `cue install` also writes
`~/.config/cue/installs/<lifecycle>.yaml` with the absolute `--from` folder. A run cannot
write it (`internal/job/policy.go:53`), and an older daemon ignores it.

### `internal/tui` and `internal/gate`

The TUI gets the Settings screen of the UX document. It reads rows from `settings.Read`
and saves through a `Writer` interface, so `view_test.go` uses a fake. `internal/gate`
does not change: `Render` already returns `Modules`.

## Data and state

- Job files, sources, `config.yaml`, and the store: no new key and no change of format.
- Lifecycle files: version 2 adds `model` and `limit`; version 1 still loads.
- New file `~/.config/cue/installs/<lifecycle>.yaml`. For a lifecycle installed before,
  the app refuses to write and says how to fix it (UX "Words").
- `POST /reload` takes an optional body and also reloads the config. No new action.

## Security

**What is new.** The TUI writes settings files and renders sources. A run gets no new
command or path; it may still run only `cue report` (`internal/guard/bash.go:49`).

**The main risk: a planted change in the install folder.** That folder is often a git
checkout and a run's `cwd`, and `AlwaysDeniedWrites` (`policy.go:49-58`) does not cover
its files. `cue install` copies only the lifecycle file and each `<job>.yaml`
(`internal/lifecycleinstall/plan.go:158-164`). Without checks, raising `limit.daily_cost`
would render code that a run wrote and ship a policy entry that it added.

**The base checks**, before any render or write, in this order:

1. **The install-folder file equals the installed copy**, byte for byte, for each job or
   lifecycle file that the save reads. This anchors the `# source` header of check 2.
2. **The source matches its last render:** `job.SourceChanged`
   (`internal/job/source.go:66`) reports no change, also for imported modules.

A failure writes nothing and says `not saved: <file> changed since the last install or
render. Check it, then run cue install.`

**Widening** passes the load code and the typed-name confirm of UX decision 8, which lists
each field that the render check found changed.

**Other rules.** A broken `config.yaml` keeps the last good caps. The app shows secret
names only. It refuses a newline or control character in a scalar. A lifecycle `limit`
does not lift the global `daily_cost`.

**Remaining risk.** A run active in the install folder can swap a file during the render.
The module check refuses the save, but the swapped code ran once. See Open question 4.

**Attack inputs** in `internal/settings/attacks_test.go`. The save is refused for:

- a policy entry planted in `a.job.ts`, or a change planted in an imported `lib.ts`;
- a planted `lib.ts` with a rewritten header line in the install-folder `a.yaml`;
- a `node_modules/<pkg>` planted for a bare import in `lib.ts`;
- a `lib.ts` swapped after the base checks (test hook);
- a target that is a symlink to `~/.zshrc`;
- `model: "--dangerously-skip-permissions"` (refused at load);
- a lifecycle with `policy`, `mcp_servers`, `command`, or `harness`.

These stay literals or are refused: `"}),policy:{commands:["sh"]}//`, `` ` ``, `${`,
`*/`, a newline, `!!python/object`, `{a: b}`, `true`, `1e309`. A job file swapped between
the render and the copy (test hook) leaves the checked bytes in the installed copy. A
`config.yaml` that does not decode leaves the old caps.

In `internal/guard/attacks_test.go`: a run's write to `~/.config/cue/installs/x.yaml` is
refused, and `attacks_test.go:297` changes only to allow `limit` and `model` in a
lifecycle file.

## Tests

- **`internal/settings`.** Golden round-trips in `testdata/` for a commented `config.yaml`,
  a job file, a lifecycle file, and a `.job.ts`: one edit, and every byte outside the
  value's line stays equal. The attack inputs. A fuzz test of the lexer. The table's
  drift test.
- **`internal/job`.** The bytes and path loaders refuse the same inputs. Lifecycle `model`
  and `limit` reach each job with the right `Origin`.
- **`internal/config`.** `LoadChecked`: an error for bad syntax or type, a warning for an
  unknown key.
- **`internal/lifecycleinstall`.** `Apply` writes `Data` bytes and undoes all on a failure.
- **`internal/daemon`**, with `-race`. A tick after a `max_runs` write gives `planInput` the
  new value; a broken file keeps the old one. A running run keeps its start limits. A tick
  between the announce and the rename logs one `(tui)` line.
- **`internal/tui`.** `view_test.go` model tests with a fake `Writer` for UX journeys J1 to
  J4, the confirms, and the failure messages. One `TestDrive` flow script captures the
  screens; it needs a sample daemon (`internal/tui/drive_test.go:33-36`).
- **`test/e2e.sh`.** A `max_runs` change shows in the status within one tick.

## Rollout

- **CI.** No new job. A render test needs Node 22.13 or later, as the kit tests do.
- **Upgrade.** Existing files load as they are. An old lifecycle install needs one
  `cue install` before the app can write it.
- **Downgrade.** An older daemon refuses a version 2 lifecycle file, and its jobs stop
  (`daemon.go:271-279`). The release notes say so.
- **Docs.** README: the Settings screen, the `setting` line, the live keys, line 286.
  `docs/design.md`: lines 285, 292-330, 362-367, 376, 425. `AGENTS.md`: the
  `internal/settings` row and the `internal/config` row.

## Alternatives

| Rejected | Why |
|---|---|
| Encode the whole YAML document | the encoder changes indentation and flow style |
| A TypeScript parser for `.job.ts` | a new dependency or a Node process; the lexer and the render checks are smaller |
| Render with `TrustSource` | the install folder can hold code that a run wrote |
| The daemon writes | a launchd daemon cannot read `~/Documents` (`daemon.go:308-315`) |
| Install record in the lifecycle file or the store | a new key breaks older daemons; `cue install` has no store |
| A second all-or-none writer | `Apply` does it already |
| `POST /log/setting` | a tick between the rename and the call logs one change twice |
| A config load that refuses unknown keys | one stray key stops every reload |
| A file lock for two writers | the hash check leaves milliseconds, and a conflict writes nothing |

A bulk edit of each job file for the lifecycle level stays as the fallback (Open question 1).

## Slices

1. **Write layer, global and job levels.** `internal/settings`, the YAML writer, the bytes
   loaders, `Apply` with `Data`, the config reload, the model check, the `setting` line,
   and the Global and Job tabs, for hand-written job files. Widening rows stay "edit in
   file" until slice 3.
2. **Sources and the lifecycle level.** The lexer, the base and render checks, the install
   record, then the lifecycle keys and the Lifecycle tab.
3. **Widening and cost confirms**, and the widening rows.

Each slice updates its own docs.

## Spikes

### Spike 1: does a yaml.v3 byte splice keep a commented file the same?

**Question.** Does a `yaml.Node` encode keep comments, order, and flow style, and does a
splice at the node's position keep the file the same? The fidelity angle depends on it.

**Status.** Not answered. The Go module cache has no `gopkg.in/yaml.v3`, and a spike may
not use the network. Three runs (spike folders 1 to 3) failed at the import.

**Script.** Run it in an empty folder on a machine with Go and the network.

```sh
#!/bin/sh
# Prints the lines that differ after (A) a yaml.Node encode and (B) a byte splice.
set -e
cat > go.mod <<'EOF'
module spike

go 1.21
EOF
cat > main.go <<'EOF'
package main

import (
	"bytes"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

const input = "# cue global settings\nmax_runs: 4   # slots\ndaily_cost: 20\n\n# who to tell\nnotify: grouped\nharnesses:\n  claude-code: {binary: /usr/local/bin/claude, version: \"2.1\"}\nlimit:\n    timeout: 30m\n"

func diff(a, b string) {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(al) || i < len(bl); i++ {
		var x, y string
		if i < len(al) { x = al[i] }
		if i < len(bl) { y = bl[i] }
		if x != y { fmt.Printf("  line %d\n    - %q\n    + %q\n", i+1, x, y) }
	}
}

func main() {
	var doc yaml.Node
	yaml.Unmarshal([]byte(input), &doc)
	m := doc.Content[0]
	var v *yaml.Node
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == "max_runs" { v = m.Content[i+1] }
	}
	line, col := v.Line, v.Column
	v.Value = "6"
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	enc.Encode(&doc)
	fmt.Println("A. Node encode:")
	diff(input, buf.String())
	lines := strings.Split(input, "\n")
	lines[line-1] = lines[line-1][:col-1] + "6" + lines[line-1][col:]
	fmt.Println("B. Byte splice:")
	diff(input, strings.Join(lines, "\n"))
}
EOF
go get gopkg.in/yaml.v3@v3.0.1
go run .
```

**Command.** `out/spikes/1/run.sh`, then `out/spikes/2/run.sh` and `out/spikes/3/run.sh`,
which also checked the module cache.

**Output.**

```
go: downloading gopkg.in/yaml.v3 v3.0.1
main.go:8:2: module lookup disabled by GOPROXY=off
```

**Answer.** None. The design does not wait for it: it never encodes a whole document, and
the golden round-trip tests of slice 1 prove the splice. A person who runs the script
expects A to show changed lines (the flow mapping, the comment spacing, the `limit`
indentation) and B to show only line 2.

## Open questions

1. **Lifecycle `model` and `limit` keys, or a bulk edit** (UX open question 1). The keys
   need version 2 and break a downgrade. A bulk edit needs neither, but a new job of the
   lifecycle does not get the value. The council suggests the keys, with version 2 only
   when a file sets them.
2. **Refuse when the install folder differs from the installed copy.** This also stops a
   save after a `git pull` there, until the user runs `cue install`. The council suggests
   the refusal.
3. **The `(tui)` label by hash.** A hand edit in the same second as a TUI save gets
   `(file)`. The council suggests this is enough.
4. **Render from a private copy.** The app could copy the checked files into a new temp
   folder and render there, so that no install-folder file runs. Nobody checked that a
   render works outside its folder (imports, `node_modules`). The council suggests that
   slice 2 tries it first, and keeps the module check either way.
