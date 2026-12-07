# CUE-43.2: Run analytics: the record type and the Claude Code adapter

## Decision page

Nothing changes for a user. This slice adds a harness-neutral record of what a run did
(`runrec.Record`) and the Claude Code code that fills it (`ClaudeCode.Record`). It writes
nothing to the store, and `cue stats` shows the same numbers as before. Slice 3 stores the
record.

Decisions, each with a suggestion. Merging the PR accepts them.

1. **The run input has a sixth field, `Attach`.** The task lists five fields for
   `RecordInput`. An attach run has no `events.jsonl` and reads the transcript part between
   its start and end, as `readUsage` does today. Without `Attach`, a run whose journal was
   pruned would read the transcript by accident. Suggestion: add `Attach bool`.
2. **`usage.Usage` becomes an alias of `runrec.Tokens`.** The store, the CLI, and the stats
   keep compiling with no change. Slice 3 replaces the alias and deletes `internal/usage`.
   Suggestion: use the alias.
3. **The price table and the parse code move into `internal/harness`** (the adapter).
   Pricing names Claude models, so it belongs to the adapter. Suggestion: move them.
4. **The daemon's `readUsage` calls `ClaudeCode{}.Record` and keeps its output.** The old
   parse code goes away, so there is one copy. Suggestion: do it.
5. **Transcript fallback for subagents (Spike 1 is open).** The adapter reads subagent
   turns from `events.jsonl` first. For a run whose events started a subagent but hold no
   subagent usage, it reads the `isSidechain` lines of the transcript, for any run kind.
   Then it adds that usage to `Usage` too, so `Sub` stays a part of `Usage`. Suggestion: add
   it. Say so if the result event already counts subagents.
6. **Error classes come from a fixed list of text markers.** The adapter matches the
   result text to pick a class, and never keeps the text. The markers are a guess: see the
   open question under Design. Suggestion: ship them, and fix them when real events show
   the true text.

Not in scope: the store, the `run_tools` table, the backfill, `cue stats`, the TUI, the
`egress_log` copy, and any change to the daemon's run-end transaction. These are slices 3
to 5.

What the guard still refuses: No change. The adapter reads files that the daemon already
reads, outside the sandbox. No run gets a new tool, command, or path.

## Build appendix

### Problem

CUE-43 wants to show where runs spend turns, tokens, and errors. Today the only parse code
is `internal/usage` (`usage.go:128` `FromEvents`, `usage.go:176` `FromTranscript`). It
counts tokens and a total of tool calls. It does not name the tools, does not read tool
results, and does not split subagent tokens. It names Claude Code fields, but sits outside
the `Harness` interface, so a second harness would need changes in the daemon.

### Goal

- `runrec.Record`, `runrec.Call`, `runrec.ErrClass`, and `runrec.Tokens` exist, with no
  Claude Code field name in them.
- `Harness` has the method `Record(in RecordInput) (runrec.Record, error)`.
  `ClaudeCode.Record` returns calls by agent, tool, and shape, error classes, and subagent
  tokens. `Exec.Record` returns `Detail: "none"`.
- The usage numbers in the daemon stay the same for every fixture of `usage_test.go`.
- A fixture test covers each case in the task: main and subagent turns, an `is_error`
  result, an unknown tool, unknown lines, and a transcript with `isSidechain` lines.

### Design

Slice 1 landed `runrec.Shape`, `NewShape(tool, main string, w Where)`, `Tool`, and
`CallHead` in `internal/runrec/shape.go`. This slice follows them. Note that `NewShape`
takes a `Where` (root and home), not the bare `root` string of the engineering document.

**`internal/runrec/record.go` (new).** The package keeps no dependency on the store, the
stats, or the harness.

```go
type Tokens struct { /* the fields of usage.Usage today, with the same JSON tags */ }

type ErrClass string
const (
    ErrError       ErrClass = "error"
    ErrUnknownTool ErrClass = "unknown-tool"
    ErrDenied      ErrClass = "denied"
    ErrTimeout     ErrClass = "timeout"
)

type Call struct {
    Agent  string // "main" or "sub"
    Tool   string // from Tool()
    Shape  Shape
    Calls  int
    Errors map[ErrClass]int
}

type Record struct {
    Usage   Tokens // everything the run used, subagents included
    Sub     Tokens // the part of Usage that subagents used
    Calls   []Call // one per (agent, tool, shape), sorted by agent, tool, shape
    Parser  int    // the adapter's parser version
    Detail  string // "events", "transcript", or "none"
    Skipped int    // lines that the adapter did not know
}
```

`Tokens.Source` holds the same value as `Record.Detail`, as `Usage.Source` does today.
`Calls` is sorted so that a test and a later diff stay stable.

**`internal/harness/harness.go`.** Add `Record(in RecordInput) (runrec.Record, error)` to
the `Harness` interface (line 70). Add:

```go
type RecordInput struct {
    Dir     string        // the run folder; it holds events.jsonl
    Session string        // the Claude Code session
    Start   time.Time
    End     time.Time
    Where   runrec.Where  // the root for shapes, and the home for transcripts
    Resumed bool          // the run resumed a session (Run.Parent is set)
    Attach  bool          // the run is an attach: read the transcript, not events.jsonl
}
```

`Exec.Record` returns `runrec.Record{Detail: "none", Usage: runrec.Tokens{Source: "none"}}`
and a nil error. No other type implements `Harness` (a search of `internal/` finds none),
so no fake needs the new method.

**`internal/harness/claude_record.go` (new).** `ClaudeCode.Record` holds the code that
moves out of `internal/usage`: `scan`, `tally`, `FromEvents`, `FromTranscript`,
`TranscriptPath`, and the price table (`rates`, `rate`, `price`). The behavior of the
moved code does not change, except where this section says so. Add `const parserVersion = 1`,
returned as `Record.Parser`.

- **Source.** For `Attach`, find the transcript with `TranscriptPath(in.Where.Home,
  in.Session)`. Read the lines between `Start` and `End`, as `FromTranscript` does. Set
  `Detail: "transcript"`. A missing transcript returns an error. For any other run, read
  `Dir/events.jsonl`, with `Detail: "events"`. A missing file returns an error.
- **Agent.** A line is `sub` when its `parent_tool_use_id` is not empty (events), or its
  `isSidechain` is true (transcript). Any other line is `main`.
- **Tool calls.** For each `tool_use` block of an assistant line, take the tool name and
  the main field of its input: `command` for `Bash`, `file_path` for `Read`, `Write`,
  `Edit`, and `NotebookEdit`, `pattern` for `Grep` and `Glob`, `url` for `WebFetch`, and
  `skill` for `Skill`. Make the key with `runrec.Tool(name)` and
  `runrec.NewShape(name, main, in.Where)`. The main field never leaves this function. Add 1
  to the `Call` of the key. Count a block once by its `id`; a block with no `id` counts each
  time it appears, as `Usage.Tools` does today. `Usage.Tools` keeps its current rule.
- **Tool results.** A `tool_result` block of a user line carries `tool_use_id` and
  `is_error`. Look the id up in a map from `tool_use_id` to its `Call` key. When the flag is
  true, pick an `ErrClass` and add 1 to `Errors`. An id with no match is skipped, not
  counted. The class comes from the result `content`, which is a string or a list of text
  blocks:
  - contains `cue guard refused` → `denied` (the marker that `runview.go:96` uses);
  - contains `No such tool available` → `unknown-tool`;
  - contains `timed out` → `timeout`;
  - anything else → `error`.

  The text is read in memory and dropped. No test may find it in a `Record`.
- **Tokens.** The assistant-message rule stays: one message counts once by `message.id`.
  `Usage` follows today's rule, including the result event and the resumed-run price. `Sub`
  adds the same fields (input, cache write, cache read, output, turns, tools, cost) over
  the `sub` messages. When the result event replaces `Usage`, clamp each `Sub` field to the
  `Usage` field, so that `Sub` never exceeds `Usage`.
- **Subagent fallback.** After the events pass, when the run has a `tool_use` named `Task`
  or `Agent`, no `sub` assistant line with usage, `Session` is set, and the transcript
  exists, read the `isSidechain` lines of the transcript. Add their tokens and calls to
  `Sub`, `Usage`, and `Calls`, and set `Detail: "events"` still (the main data came from
  events). A missing transcript is not an error: the record keeps `Sub` at zero. The
  fixtures cover both inputs, so the build waits for no spike.
- **Skipped.** Count a line that is not valid JSON, and a line whose `type` is not
  `assistant`, `user`, `result`, `system`, `summary`, `file-history-snapshot`, or
  `queue-operation`. Do not fail. The list is a guess, marked in the open question below.

**`internal/daemon/usage.go`.** `readUsage` (line 16) builds a `RecordInput` and calls
`harness.ClaudeCode{}.Record`. It keeps the signature and returns `rec.Usage`; on an error
it returns `usage.Usage{Source: "none"}`. It passes `Attach: r.Kind == store.KindAttach`,
`Resumed: r.Parent != ""`, the run folder from `paths.RunDir`, the session, `Start` from
`r.Started`, and `End` as the caller gave it plus 2 seconds for an attach. `Where.Home` is
`os.UserHomeDir()`; `Where.Root` is empty in this slice, because nothing keeps shapes yet.
`ClaudeCode` is the choice for every run, as the old code was: an `exec` run has no
`events.jsonl` and reads as `none`, the same as before.

**`internal/usage/usage.go`.** Delete all code and keep `type Usage = runrec.Tokens`. The
store, the CLI, and the tests keep their imports. Slice 3 removes the package.

**docs/design.md.** No change in this slice. Slice 3 describes the record when it stores it.

**Open question that stays with the build.** The error markers and the `Skipped` type list
come from the task and from `runview.go`, not from a sample of real events. Spike 1 could not
read a run folder. The fixtures write the markers as above. When a real stream differs, only
`classify` and the type list change.

### Security

No change. The guard, the policy, and the secrets do not change. The adapter runs in the
daemon, outside the sandbox, on files that the daemon already reads.

The record keeps only counts, names, and shapes. Tool inputs and result text never leave
`ClaudeCode.Record`. A test proves it for this slice (see Tests). The canary test of the
whole path is in slice 3. The `~/.claude/projects` denial and its attack inputs for
`internal/guard/attacks_test.go` belong to slice 1.

### Tests

Move `internal/usage/usage_test.go` to `internal/harness/claude_record_test.go`. The tests
`TestFromEvents`, `TestFromTranscript`, and `TestTranscriptPath` keep their fixtures and
assertions; they call the moved functions or `Record`.

Add to `internal/harness/claude_record_test.go`:

- `TestRecordEvents`: a fixture `events.jsonl` with main turns, subagent turns
  (`parent_tool_use_id` set), a `Bash` call, a `Read` call with an absolute path, one
  `is_error` result for each class, a tool named `Frobnicate`, and a result event. Check the
  calls by agent, tool, shape, and count, the `Errors` map, `Sub`, `Usage`, and
  `Detail == "events"`.
- `TestRecordUnknownLines`: lines that are not JSON, lines of an unknown `type`, and a
  valid run. Check `Skipped` and that `Record` returns no error and the same `Usage`.
- `TestRecordTranscriptSidechain`: an attach run, a transcript with `isSidechain` lines in
  and out of the `Start`-`End` window. Check `Sub`, `Calls` with `sub`, and
  `Detail == "transcript"`.
- `TestRecordSubagentFallback`: events with a `Task` call and no subagent usage, plus a
  transcript at `Where.Home/.claude/projects/x/<session>.jsonl`. Check that `Sub` fills
  from the transcript and that `Usage` includes it. A second case has no transcript and
  expects `Sub` zero and no error.
- `TestRecordNoSecrets`: a fixture with `ghp_`, `AKIA`, `Bearer`, and `.env` text in a
  command, a path, a result, and a pattern. Marshal the `Record` to JSON and check that no
  canary appears.
- `TestRecordSubClamp`: a result event with totals below the subagent sum. Check that no
  `Sub` field exceeds its `Usage` field.

Add to `internal/harness/harness_test.go`: `TestExecRecord` checks `Detail == "none"` and
a nil error, and a compile check that `ClaudeCode` and `Exec` satisfy `Harness`.

Check in `internal/daemon` (`run_usage_api_test.go`, `prune_test.go`): they must pass
unchanged. That shows the daemon numbers stay the same. Run `go build ./...`,
`go vet ./...`, and `go test ./...`.
