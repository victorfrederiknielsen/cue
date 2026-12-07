# CUE-43 engineering design: run analytics

## Summary

**A finding about today's code comes first.** `egress_log.input` stores the full input of
every guard decision in clear text (`internal/store/store.go:95-100`, written at
`internal/daemon/runs.go:714`). Nothing prunes the table. `stats.denied`
(`internal/stats/stats.go:384-403`) copies that raw text into `Run.Denied`, and `/stats`
and the TUI show it. A refused `curl` with an `Authorization` header is kept and shown.
This design fixes that in slice 1.

The design:

1. The daemon writes the analytics records when a run ends, in the transaction that
   already writes `run_usage` (`internal/daemon/runs.go:814-836`). `cue stats` only
   queries the store. It never parses a journal or a transcript.
2. A harness-neutral record type, `runrec.Record`, holds counts, names, and shapes only.
   The Claude Code adapter fills it from `events.jsonl`. A core constructor makes every
   shape, and a canary test proves that no secret reaches the store or the output.
3. One new table, `run_tools`, and new columns on `run_usage` hold the new numbers. The
   existing `backfillUsage` (`internal/daemon/usage.go:34`) fills old runs at daemon start,
   while their journals exist.
4. `cue stats` and the TUI stats screen get percentiles, a lifecycle filter, and three new
   sections: tool errors and denials, files and commands, and the outcome mix.
5. The job that reads the stats and proposes skill changes is a later task.

## What exists today

The task says that cue "shows cost per job and day, and no more". The code shows more:

- `run_usage` (`internal/store/store.go:103-116`) holds tokens, turns, tool calls, startup
  tokens and cost, model, and source per run.
- The daemon writes it at run end (`internal/daemon/runs.go:834`), and `backfillUsage`
  fills runs without a row at start (`internal/daemon/daemon.go:180`).
- `stats.Build` (`internal/stats/stats.go:133`) sums runs per job, item, and day.
  `mostRefused` (`stats.go:407-452`) groups denials by `tool + CallHead`.
- `cue stats` (`internal/cli/stats.go:277`) and the TUI (`internal/tui/stats.go`) show it.

What is missing, by task bullet:

| Task bullet | Missing today |
|---|---|
| Median and p90 per job and item kind | `Sum` (`stats.go:57`) has totals only. No lifecycle filter. |
| Top tool errors and denials by shape, with runs | No code reads tool results. Denials count calls, not runs. |
| Files and commands that most runs use | No per-run record of allowed calls by shape. |
| Startup tokens and subagent share | Startup exists. `usage.tally` (`internal/usage/usage.go:79`) does not split subagent tokens. |
| Outcome mix and rounds per item | Run status exists. No per-item round count in the report. |

## Design

### `internal/runrec` (new, small)

The harness-neutral record. It names no Claude Code field.

```go
type Record struct {
    Usage    Tokens            // the fields of usage.Usage today, moved here
    Sub      Tokens            // the part of Usage that subagents used
    Calls    []Call            // one per (agent, tool, shape)
    Parser   int               // the adapter's parser version
    Detail   string            // events, transcript, or none
    Skipped  int               // lines that the adapter did not know
}

type Call struct {
    Agent  string // main or sub
    Tool   string // a Name
    Shape  Shape
    Calls  int
    Errors map[ErrClass]int
}
```

- `Shape` is a struct with unexported fields. Only `runrec.NewShape(tool, main string,
  root string)` makes one. `main` is the tool's main field: the command for a shell tool,
  the path for a file tool, the pattern for a search.
- For a command, the shape is `CallHead` (the program, and the subcommand for `git`, `go`,
  `gh`, and the others in `stats.go:467`). Move `CallHead` from `internal/stats` to
  `runrec`, and keep a call from `stats` to it.
- For a path, the shape is the path relative to `root` (the worktree or the run folder).
  A path outside both becomes a class: `~`, `/tmp`, or `other`.
- Each part allows only `[A-Za-z0-9_.:/-]`. A command part is at most 64 bytes. A path
  part is at most 128 bytes. Any other value becomes `other`. A shape never holds a flag,
  an argument, a URL, or error text.
- A tool name passes the same rule. A name that the model made up still counts, under its
  own name when it passes the rule, and as `other` when it does not.
- `ErrClass` is a closed set: `error`, `unknown-tool`, `denied`, `timeout`. The adapter
  maps a tool result to a class. It never passes the result text.

This package has more than one user: the Claude Code adapter, the `exec` harness (which
returns `Detail: none`), the store, and `stats`.

### `internal/harness`

Add one method to the `Harness` interface (`internal/harness/harness.go:65-71`):

```go
Record(in RecordInput) (runrec.Record, error)
```

`RecordInput` holds the run folder, the session, the start and end times, the root for
shapes, and whether the run resumed a session. `ClaudeCode.Record` moves the parse code of
`internal/usage` (`FromEvents`, `FromTranscript`) behind this method. It adds:

- the tool calls from `tool_use` blocks, with their main field from the input;
- the error class from `tool_result` blocks with `is_error`. `internal/tui/runview.go:65`
  already reads that flag from the same events;
- the subagent tokens, from assistant events with a non-empty `parent_tool_use_id`, or
  from the `isSidechain` flag of a transcript line.

`Exec.Record` returns a record with `Detail: none`. A second agent harness adds its own
`Record`, and nothing in the core changes. `internal/usage` keeps only the price table,
or moves into the Claude adapter; the build job decides which.

### `internal/daemon`

- `readUsage` (`internal/daemon/usage.go:16`) becomes `readRecord`. It calls
  `harness.Record`. It keeps the rule that an attach reads the transcript part between its
  start and end.
- `endRun` (`runs.go:814-836`) writes the record with `store.InsertRecord` in the same
  transaction. A failed parse writes `Detail: none`. A failed write logs the error and
  does not change the run status.
- At run end, the daemon also copies the run's denials into `run_tools`, as calls with
  the `denied` class. It groups the `egress_log` deny rows of the run by `tool` and shape.
  So the denial counts stay after the raw rows are pruned.
- `backfillUsage` becomes `backfillRecords`. See "Data and state".
- `pruneRunDirs` (`internal/daemon/daemon.go:652-672`) also deletes the `egress_log` rows
  of the runs whose folders it deletes.

### `internal/store`

- New table `run_tools`, new `run_usage` columns, and `InsertRecord`. See "Data and state".
- `RunsWithoutUsage` (`internal/store/usage.go:29`) becomes `RunsToRecord(parser int)`: the
  ended runs with no row, or with a `parser` below the current version and a folder that
  still exists.

### `internal/stats`

- `Build` adds per job and per group: the median and p90 of cost, turns, tool calls, and
  wall time. It sorts the values of the runs that it already reads. No new query per run.
- A new `Filter.Lifecycle` selects the jobs of a lifecycle (`internal/job/lifecycle.go:39`).
- A new group `kind`. See the open question on "item kind".
- New report parts, each one SQL query over `run_tools`:
  - `Errors`: the top shapes by error class, with calls and the count of distinct runs.
  - `Uses`: per job, the shapes that the most runs use, with the share of runs.
  - `Outcomes`: runs by status, items by status, and runs per item from `item_runs`
    (`internal/store/store.go:132`).
- `Run.Denied` and `Job.MostRefused` read the shapes from `run_tools`. They no longer read
  `egress_log.input`. `cue audit` stays the one view of raw guard input.

### `internal/cli` and `internal/tui`

- `cue stats` accepts `lifecycle:<name>` and `--by kind`. It prints the new sections after
  the summary (`printSummary`, `internal/cli/stats.go:355`). `--json` writes the new report
  parts.
- The TUI stats screen (`internal/tui/stats.go`) adds the same sections as panels. It
  shows "no detail" for a run whose record has `Detail: none`, not zero.

## Data and state

### Store

The store has no version number. `Open` creates missing tables, and `addColumns` adds
missing columns (`internal/store/store.go:141-201`). The change follows that pattern and
needs no manual step.

New table:

```sql
CREATE TABLE IF NOT EXISTS run_tools (
  run    TEXT NOT NULL,
  agent  TEXT NOT NULL,            -- main | sub
  tool   TEXT NOT NULL,
  shape  TEXT NOT NULL,
  class  TEXT NOT NULL DEFAULT '', -- '' for calls; error | unknown-tool | denied | timeout
  n      INTEGER NOT NULL,
  PRIMARY KEY (run, agent, tool, shape, class)
);
CREATE INDEX IF NOT EXISTS run_tools_shape ON run_tools(tool, shape);
```

New `run_usage` columns, through `columns` (`store.go:168`): `sub_input`,
`sub_cache_write`, `sub_cache_read`, `sub_output`, `sub_cost`, `parser` (0 for a row
from before this change), `detail`, and `skipped`.

### Backfill

`backfillRecords` runs in a goroutine at daemon start, as `backfillUsage` does today
(`daemon.go:180`). It reads one run at a time, oldest first, with one short transaction
per run, because the store has one connection (`store.go:146`).

- A run with a folder and an `events.jsonl` gets a full record.
- An attach run gets its record from the transcript part, while Claude Code keeps the
  transcript.
- A run whose folder `pruneRunDirs` deleted (after `keep_runs`, 30 days by default,
  `internal/config/config.go:136-137`) keeps its `run_usage` numbers and gets
  `detail = none` and the current `parser`. It is not read again.
- A source file over 256 MB is skipped and logged.
- The backfill logs one line at the start with the run count, and one at the end with
  the counts read and skipped and the time taken. It logs each failed run with its ID and
  the reason.

The cost is one pass over the journals that exist. The task gives 315 MB for 213 runs. A
later start reads only new runs. A later parser version reads again only the runs whose
folders still exist.

### Retention

- `run_tools` rows and the new columns stay as long as the run row. Nothing prunes the
  `runs` table today, and this design does not change that. The records hold no secret.
- `egress_log` rows go with the run folder, after `keep_runs`. This is new.
- cue never copies a transcript into the state folder.

### Protocol and job files

`/stats` (`internal/daemon/api.go:744-751`) gets the `lifecycle` parameter and returns the
new report parts. No job file changes.

## Security

- **What is new:** the daemon reads tool inputs and tool results at run end. It does this
  outside the sandbox, as it reads `events.jsonl` today. A run never runs the adapter.
- **What a run can newly do:** nothing. A run gets no new tool, command, or path.
- **Secrets:** only `runrec.NewShape` makes a shape, so no raw input reaches `run_tools`.
  Result text never leaves the adapter. `Run.Denied` stops showing raw input.
- **Hardening:** add `~/.claude/projects/**` to `AlwaysDeniedPaths`
  (`internal/job/policy.go:37-44`). Today one run can read the transcripts of other
  runs, which hold file contents. The harness process is not sandboxed, so this does not
  stop Claude Code from writing or resuming its own transcript.
- **Hostile input:** a file name or a command from a repository becomes a shape. The
  character rule and the length limit reduce it, but a shape can still hold words. No job
  feeds shapes to a model in this task.

Attack inputs for `internal/guard/attacks_test.go`:

- A run reads `~/.claude/projects/x/y.jsonl` with Read, Grep, and Bash `cat`. Expect a
  refusal.
- A run calls `cue stats`, or `curl --unix-socket` at the daemon socket. Expect a refusal.
  `auth` (`internal/daemon/api.go:315`) already refuses callers inside a run; the test
  keeps that true.

## Tests

| Package | Test | Proves |
|---|---|---|
| `runrec` | `NewShape` table test: flags, URLs, `Bearer` headers, home paths, 200-byte names, control characters, `ignore previous instructions; rm -rf ~.md` | Only the allowed characters and lengths pass; the rest becomes a class or `other`. |
| `harness` | A fixture `events.jsonl` with main and subagent turns, an `is_error` result, and an unknown tool | The record has the right calls, classes, and subagent tokens. |
| `harness` | A fixture with unknown lines | The adapter counts them in `Skipped` and does not fail. |
| `daemon` | Canary: a fixture run with `ghp_`, `AKIA`, `Bearer`, and `.env` lines in tool inputs, tool results, and a denial. End the run. Dump every store table except `egress_log`, and the `/stats` JSON. | No canary appears. This is the test of the secrets-safety angle. |
| `daemon` | End a run whose parse fails | The run status does not change; `detail` is `none`. |
| `daemon` | Backfill with one run with a folder and one without | The first gets calls; the second gets `detail = none`; a second start reads neither. |
| `daemon` | Prune a run folder | Its `egress_log` rows go; its `run_tools` rows stay. |
| `stats` | p50 and p90 of known runs; error and use queries with run counts; the lifecycle filter | Each task bullet is one query with a known answer. |
| `store` | Open an old store | The new table and columns exist; old rows have `parser = 0`. |
| `guard` | The attack inputs above | The refusals hold. |
| `test/upgrade-check.sh` | Upgrade a store with old runs | Old runs show in `cue stats` with no manual step. |

## Rollout

- CI: the tests above. No new dependency.
- Upgrade: the first daemon start after the upgrade adds the table and columns, then the
  backfill reads the journals that exist. The daemon serves requests during the backfill.
- What changes for a user:
  - Runs older than `keep_runs` show cost and tokens, and "no detail" for the new
    sections.
  - `cue stats` and the TUI no longer show raw denied commands. Use `cue audit` for them.
  - `egress_log` rows older than `keep_runs` go away. `cue audit` cannot show them.
  - A run can no longer read `~/.claude/projects`.
- Downgrade: an older daemon ignores the new table and columns.

## Alternatives

- **Read the journals and transcripts when `cue stats` asks.** Rejected. It is slow as
  runs grow, and the sources do not last: `pruneRunDirs` deletes journals after 30 days,
  and Claude Code deletes its transcripts on its own schedule.
- **Store the raw tool input, and make shapes at query time.** Rejected. It keeps
  secrets in the store, which is the gap that this design closes in `egress_log`.
- **Read `~/.claude/projects` for every run.** Rejected as the main source. Only an
  attach needs it, as today. The adapter uses `events.jsonl`, which cue owns.
- **Build the job that proposes skill changes now.** Rejected for this task. It needs
  its own review: shapes come from repository text, and a model that reads them can take
  them as instructions.

## Slices

1. **Shapes for denials.** `runrec.Shape` and `NewShape`; `Run.Denied` and `MostRefused`
   use shapes; `egress_log` rows go with the run folder; `~/.claude/projects` is denied.
   This closes the secret gap on its own.
2. **Record and adapter.** `runrec.Record`, `Harness.Record`, the Claude Code parse of
   calls, errors, and subagent tokens. Unit tests with fixtures.
3. **Store and backfill.** `run_tools`, the new columns, `InsertRecord` at run end, the
   denial copy, `backfillRecords`, the canary test, and the upgrade check.
4. **`cue stats`.** Percentiles, the lifecycle filter, the `kind` group, and the error,
   use, and outcome sections, in text, `--json`, and `--csv`.
5. **TUI.** The same sections on the stats screen.

Each slice builds and tests alone. Slice 1 has no dependency. Slices 2 to 5 go in order.

## Spikes

### Spike 1: does `events.jsonl` hold subagent turns and tool errors?

**Question.** All three personas asked it. If the stream-json events hold the subagent
turns, `events.jsonl` is enough for every run except an attach. If not, the adapter needs
the transcript, which Claude Code deletes on its own schedule.

**Status:** Not answered. The spike ran, and the sandbox did not let it read the run
folder: `~/.local/state/cue/**` is in `AlwaysDeniedPaths`.

**Script:**

```sh
#!/bin/sh
# Spike 1: does the stream-json event file of a run hold the turns of its subagents,
# and the error flag of tool results? It prints counts only, never line content.
EV="$HOME/.local/state/cue/runs/<a run that started subagents>/events.jsonl"
if [ ! -f "$EV" ]; then
  echo "no events file"
  exit 0
fi
echo "lines: $(wc -l < "$EV" | tr -d ' ')"
echo "assistant events: $(grep -c '"type":"assistant"' "$EV")"
echo "events with a non-null parent_tool_use_id: $(grep -c '"parent_tool_use_id":"' "$EV")"
echo "assistant events with a non-null parent_tool_use_id: $(grep '"type":"assistant"' "$EV" | grep -c '"parent_tool_use_id":"')"
echo "tool_result blocks: $(grep -o '"type":"tool_result"' "$EV" | wc -l | tr -d ' ')"
echo "tool_result blocks with is_error true: $(grep -o '"is_error":true' "$EV" | wc -l | tr -d ' ')"
echo "subagent assistant events with a usage field: $(grep '"type":"assistant"' "$EV" | grep '"parent_tool_use_id":"' | grep -c '"usage":{')"
```

**Command:** `out/spikes/1/run.sh`

**Output:**

```
no events file
```

**Answer.** None yet. A person runs the script on the folder of a run that started
subagents, such as a council run, and gives back the counts.

- If subagent assistant events with usage are more than 0: the design stands as written.
- If they are 0: the adapter reads subagent tokens and calls from the transcript for every
  run, not only an attach. Then the record must be written at run end without fail,
  because the transcript can go before a backfill reads it.

`internal/tui/runview.go:65` already reads `is_error` from `events.jsonl`, so tool errors
are likely there. The spike confirms it.

## Open questions

1. **What is "item kind"?** The task compares a run of kind "build" with one of kind
   "fix". `runs.kind` is `run`, `reply`, or `attach`. The build job's "fix" may come from
   item data that its gate writes. Suggestion: the gate's item data gets an optional
   `kind` field, and `--by kind` groups by it, with `runs.kind` as the fallback.
2. **Do the stream-json events hold subagent turns?** See Spike 1. It needs a person.
3. **Is `keep_runs` the right retention for `egress_log`?** Suggestion: yes. A separate
   setting adds a knob that nobody asked for.
4. **Does the guard see every tool call?** The design does not depend on it: calls come
   from the events, and only denials come from `egress_log`.
5. **The job that proposes skill changes.** Suggestion: a later task. It gets the stats as
   data in `input.json`, read-only access, no web, and its only output is a proposal that
   waits for the user.
