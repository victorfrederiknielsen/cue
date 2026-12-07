---
size: simple
stages: []
---

# Plan for CUE-43.2: Run analytics: the record type and the Claude Code adapter

## Why this size
A slice of CUE-43, whose design is approved in `docs/specs/cue-43/` and `docs/specs/cue-43.md`. It needs no council.

## spec
Slice 2 of CUE-43. It adds the harness-neutral record and the code that fills it. It writes
nothing to the store.

Add `runrec.Record`, `Call`, and `ErrClass` to `internal/runrec` (the package that slice 1
adds with `Shape`). Add the method `Record(in RecordInput) (runrec.Record, error)` to the
`Harness` interface (`internal/harness/harness.go`). `RecordInput` holds the run folder, the
session, the start and end times, the root for shapes, and whether the run resumed a
session. `ClaudeCode.Record` moves the parse code of `internal/usage` (`FromEvents`,
`FromTranscript`) behind this method. It adds the tool calls from `tool_use` blocks, the
error class from `tool_result` blocks with `is_error`, and the subagent tokens. `Exec.Record`
returns `Detail: none`. `internal/usage` keeps only the price table, or moves into the
adapter.

Covers these sections of `docs/specs/cue-43/engineering.md`: "`internal/runrec`" (the record
and its rules), "`internal/harness`", and the first two rows of its test table that name
`harness`.

The engineering document's Spike 1 is not answered: it is not known whether `events.jsonl`
holds subagent turns. The build must read subagent tokens from `events.jsonl` first. When
those events lack subagent usage, it reads the transcript's `isSidechain` lines for every
run, and the spec of slice 3 must then write the record at run end without fail. The build
for this slice must handle both inputs with fixtures, and must not wait for a spike.

Tests: a fixture `events.jsonl` with main and subagent turns, an `is_error` result, and an
unknown tool; a fixture with unknown lines (counted in `Skipped`, no failure); a fixture
transcript with `isSidechain` lines.
