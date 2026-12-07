# CUE-13: Let the engineering council run spikes

This is slice 1 of 2. It adds the guard, job, wrapper, and sandbox changes. Slice 2 turns
the grant on in `council-engineering.yaml` and teaches the council and spec-draft to use
it (`out/slices/2.md`). The design is `docs/specs/cue-13/engineering.md`: this spec follows it.

## Problem

A spike is a small experiment that answers a question that a design depends on. The
engineering council cannot run one. Its guard refuses every interpreter and every `go`
subcommand except `build`, `vet`, `version`, and `env` (`internal/job/policy.go:48-51`,
`:98-101`), and its sandbox has no network.

So the spikes come after the design. CUE-7.4 and CUE-11.2 each asked the build to wait for
a spike. On 2026-11-07 both builds stopped and asked a person.

## Goal

When this slice is done:

1. A job with `policy.spike` can run one script, `out/spikes/<n>/run.sh`, that the model
   wrote in the item's `out/` folder. Nothing else new can run.
2. The script runs in the sandbox with no network, a clean environment, a time limit, a
   size cap, and a count limit.
3. The script cannot read credential files or other items' folders, and cannot overwrite the
   council's own output files.
4. A job without `policy.spike` behaves as it does today. No job file uses the field yet.
5. Every attack input of the Security section is refused, and a test shows it.

## Not in scope

- Turning the grant on in any job file. Slice 2 does it for `council-engineering.yaml`.
- The "Spikes" section of the engineering document, the `dev-council` and `spec-draft`
  skill rules, `README.md`, and the council part of `docs/design.md`. These are slice 2.
- A spike with network, a secret, a token, a test repository, a model key, or Linux. The
  council writes such a spike and marks it "Needs a person" (engineering, "Spikes that need
  more"). A later task may add grants.
- A VM or container started by the council. A GitHub runner fallback.
- A store schema or protocol change.
- Any change to `policy.commands`, `refusedCommands`, `policy.egress`, or the secret scan.

## Design

### `internal/job`

- Add `Spike *SpikeRule` to `Policy` (`internal/job/job.go:97`, after `Egress`), with
  `yaml:"spike" json:"spike,omitempty"`. The field is a pointer, so a job without it is
  unchanged.
- `SpikeRule` has two fields:
  - `Timeout Duration`: the time limit of one spike. Default 5m.
  - `Max int`: the most spikes in one run. Default 3. Maximum 10.
- Fill the defaults where `MaxEgress` gets its default (`job.go:275`).
- Add the constant `MaxSpikeTimeout`, 10m. The engineering document asks the build to find
  the call limit of the Bash tool in Claude Code and to cap `timeout` at it. Find it, and
  lower the constant if it is below 10m (Open question 1).
- In `ValidatePolicy` (`policy.go:172`), refuse:
  - `timeout` above `MaxSpikeTimeout`, `max` above 10, and a negative value;
  - a rule where `max` times `timeout` is more than `limit.timeout`;
  - nothing else changes: `policy.commands` keeps refusing `sh`, `bash`, `python`, `node`,
    and `go run`. The grant adds no entry to the command list.
- Update `schema/job.v1.json` with the optional `spike` object.

### `internal/guard`

Add `internal/guard/spike.go` with `decideSpike(segs, ctx)`. `decideBash` calls it before
the default deny at `internal/guard/bash.go:94`, and only when `ctx.Policy.Spike != nil`.
`decideSpike` allows a call only when all of these hold:

1. The call has exactly one command segment, with exactly one word and no redirect.
   `SplitCommand` already refuses `$(...)`, backticks, and operators that make more segments
   (`shell.go`).
2. The word is a path. The base name is exactly `run.sh`, and the folder name is a number
   from 1 up. The rule `refusedCommands` still matches the word `sh`, so the exact name
   matters.
3. The resolved path, after `canon`, is within `canon(<item dir>)/out/spikes/` for one item
   in `ctx.ItemDirs`. This is the same check that `decideCueHome` makes
   (`internal/guard/guard.go:236`): the symlink is judged by its target, and an `out` folder
   that is a symlink does not count.
4. The file exists, is a regular file, and has one link (`linkCount`, `nlink.go`). A hard
   link to a file outside the folder fails here.
5. The count of spikes that have started is below `Max`. A spike has started when its folder
   holds a `pid` file. The guard counts these files, so a restart of the run does not reset
   the count. A script can delete a `pid` file, so the count limits cost and runaway loops.
   It is not a security fence (the sandbox is).

The decision is `allow("spike")` with a `Rewrite`, the way the egress grant rewrites a call
(`bash.go:130`):

```
<cue> exec --spike <timeout> -- <absolute path of run.sh>
```

`<cue>` is `ctx.CueBin`, quoted with `shellQuote`. The model never types `cue exec`. The rule
at `bash.go:55` still refuses `cue` in any call that the model writes. The rewrite happens
after the decision.

### `internal/cli`: `cue exec --spike`

Add the flag to `cmdExec` (`internal/cli/inrun.go:154`) as a separate function,
`execSpike`. The existing path ends in `syscall.Exec` (`:196`) and holds no timer, so the
spike path forks, waits, and stops the child. The `--grant` path does not change.

`execSpike` does these steps in order:

1. Parse `<timeout>` and `<path>`. Check again that the path is `run.sh` in a
   `out/spikes/<n>/` folder. The guard is the rule, but the wrapper does not trust its caller.
2. Read the `pid` files of the other spike folders. For each one that is still alive
   (`proc.Alive`), stop its tree. This cleans up after a wrapper that died.
3. Write `out/spikes/<n>/pid`, with the wrapper's pid and start time (`proc.StartTime`),
   before the script starts.
4. Start `/bin/sh <path>` in its own process group (`Setpgid`), with this environment only:
   - `HOME=out/spikes/<n>/home`, a folder that the wrapper creates;
   - `TMPDIR=out/spikes/<n>/tmp`, a folder that the wrapper creates, because the sandbox does
     not let the run write the shared temp folder;
   - `PATH`, copied from the wrapper's own environment.

   No secret, no `GH_TOKEN`, no `ANTHROPIC_API_KEY`, and no `CUE_REPORT_SOCKET` reach the
   script. The agent writes the script with the Write tool, which does not set the execute
   bit, so the wrapper calls `sh`.
5. Copy the output of the script to `out/spikes/<n>/log`, and cap the log at 1 MB.
6. Print the first 200 lines of the log to stdout, and the exit status.
7. At the time limit, or when `out/spikes/<n>/` passes 100 MB, stop the whole tree. Use
   `proc.Descendants(root, pgid)` (`internal/proc/proc.go:37`) and `proc.Kill`, so that a
   script that calls `setsid` does not escape. Send SIGTERM, wait 10 seconds, then SIGKILL,
   as `shim.reap` does (`internal/shim/shim.go:619`). Print that the limit stopped it, and
   exit with status 124.

If the wrapper dies, the child lives on. Two backstops stop it: `shim.reap` kills what is
left of the run's tree at the end of the run (the wrapper is below the harness, so its
children are in the tracked set), and `cue cancel`. Step 2 is the third.

### `internal/harness/claude.go`

For a job with `policy.spike`, `settings` (the function that builds the sandbox settings,
`claude.go:246-276`) adds three groups. For a job without it, the settings are unchanged.

- **Reads.** Add to `denyRead`: every entry of `job.AlwaysDeniedPaths` with `~` resolved to
  the home folder (the sandbox does not read the tool rules), `~/.config/gh`, and the state
  folder, `filepath.Dir(filepath.Dir(runDir))`. The script must still read its own item's
  `out/` folder. If the sandbox settings of Claude Code allow a path inside a denied one
  (the read-side exception that this sandbox report calls `allowWithinDeny`), add each item
  folder as an exception. If the settings have no such key, the build reports the item
  `needs-input` and does not guess (Open question 2).
- **Writes.** Add to `denyWrite`: `out/doc.md`, `out/summary.md`, and `out/council/` of each
  item folder. A script cannot overwrite the council's output.
- **Report socket.** No change. `allowUnixSockets` keeps `report.sock` (`claude.go:273`),
  because the settings are per run, not per call, and the chair needs the socket. The
  script's environment has no socket path. The e2e test shows what a script can do with the
  socket (Open question 3).

The sandbox, not the guard, fences the script itself. The guard sees only the one command.
`allowedDomains` is empty for the council, so a connection from the script fails in the OS.

### `docs/design.md`

Add a short subsection under the guard and policy text: what `policy.spike` is, what the
wrapper does, and the three sandbox additions. Slice 2 adds the council part.

## Security

This change allows what was refused before: a run with `policy.spike` runs shell code that
the model wrote. Its limits are:

- the one-command rule and the path rule of `decideSpike`;
- the sandbox: write to `out/` only, no network, and the extra denials above;
- a clean environment: no secret, no model key;
- a time limit, a size cap, and a count.

`policy.commands` does not change, so the spike path is the only new way to run code. The
guard stays deny by default: without `policy.spike`, `decideSpike` is not called.

Add `TestSpikeAttacks` to `internal/guard/attacks_test.go`, after `TestGoAttacks` (`:294`),
in the same style (a `Context` with a temp item folder, the `denied` list, the `allowed`
list). The guard refuses each of these:

- `sh out/spikes/1/run.sh`, `bash -c "..."`, `env sh`, `python out/x.py`
- a script path outside `out/spikes/`, one with `../`, one named other than `run.sh`, and one
  that is a symlink or a hard link to a file outside the folder
- `out/spikes/1/run.sh arg`, and a second command after `;`, `&&`, `||`, a pipe, `$(...)`,
  or backticks
- `out/spikes/1/run.sh > ~/.zshrc`, a redirect into `.github/` or `internal/`, and `-o` to
  those paths
- `printenv`, `env`, and `cat .env`
- `docker run`, `limactl`, `orb`
- the spike after `max`, and any spike path when `policy.spike` is not set
- `go test`, `go run`, `cue`, and `claude`, which the grant must still refuse
- a path in another item's folder, and a path that is a `run.sh` of a run that holds no item

Add the same list for the wrapper (`execSpike`): it refuses a path that is not `run.sh` in
`out/spikes/<n>/`, whatever the guard decided.

## Tests

| File | What it checks |
|---|---|
| `internal/job/policy_test.go` | `policy.spike` parses and gets its defaults. `timeout` above `MaxSpikeTimeout` and `max` above 10 fail. `max` times `timeout` above `limit.timeout` fails. `spike` with an interpreter in `commands` still fails. A job without `spike` is valid. |
| `internal/job/job_test.go` | A job file with `spike` round-trips through YAML and JSON. The schema accepts it. |
| `internal/guard/attacks_test.go` | `TestSpikeAttacks`, from the Security section. |
| `internal/guard/guard_test.go` | A valid path gives `Allow` and a `Rewrite` with `exec --spike <timeout> -- <path>`. The count survives a new `Context`, because it reads the `pid` files. |
| `internal/cli/inrun_test.go` | `execSpike`: a script past the limit loses its whole tree, including a `setsid` child. The environment holds only `HOME`, `PATH`, and `TMPDIR`. The log stops at 1 MB. A script that writes past 100 MB is stopped. A stale `pid` file of a dead wrapper is cleaned up by the next spike. The wrapper refuses a bad path. The `--grant` path is unchanged. |
| `internal/shim/shim_test.go` | A script that outlives a killed wrapper dies at the end-of-run sweep. |
| `internal/harness/claude_test.go` | For a job with `policy.spike`, the settings hold the extra `denyRead` and `denyWrite` paths. For a job without it, the settings are byte for byte as before. |
| `test/claude-e2e.sh` | With real Claude Code (a few cents), on a job with `policy.spike`: a spike that writes outside `out/spikes/`, reads `~/.config/gh` or a `.env` file, or opens a connection fails inside the sandbox. A spike that runs past the Bash tool's limit loses its tree. A spike that calls `cue report` through the open socket: the test records the result. |

The e2e test also answers Open question 4: whether the sandbox applies to the rewritten
call.

## Open questions

1. **The Bash tool's call limit.** The engineering reviews recalled 10m, and nobody checked
   it. Suggestion: set `MaxSpikeTimeout` to 10m, check the real value in the build, and lower
   the constant if it is lower.
2. **Read exceptions in the sandbox settings.** Denying the state folder blocks the script
   from reading its own item folder, unless the settings take an exception inside a denied
   path. Suggestion: the build checks the settings schema of the pinned Claude Code. If it has
   no exception key, the build deny-lists the other folders of the state folder one by one,
   or reports `needs-input`. It does not leave the state folder readable.
3. **Close `report.sock` to spike scripts?** A script can call `cue report` through the open
   socket if it finds the path. Suggestion: keep it open in CUE-13, because the settings are
   per run and the chair needs it. The script's environment has no socket path, and the
   state folder is unreadable to it. Security asked for it closed. The e2e test shows what a
   script can do. If it can change an item's state, the build reports `needs-input`.
4. **Does the sandbox apply to the rewritten call?** Suggestion: assume yes, as for egress
   grants. If the e2e test shows otherwise, the build stops and reports `needs-input`.
