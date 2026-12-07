# CUE-26.2: Record `started` in the shim

## Decision page

Today a skill runs `cue report started <ref>` as one of its first calls. In 223 of 228 sampled
runs it did (`docs/specs/cue-26.md`, Problem). After this change, the shim records `started`
for a run with one item, at the first allowed call that can change something. A skill that
still reports `started` keeps working: the report is a no-op. The system prompt tells the run
that cue does it.

The daemon does not record `started` at launch. A `started` item that loses its run goes to
`unsure` and waits for a person (`EndRunItems`, `internal/store/items.go:722`). An `in_flight`
item goes back to `ready`. The shim records `started` only at the first call that can change something, so a crash
in the first turn still puts the item back to `ready`.

Decisions, each with a suggestion:

1. **Ship this slice, or keep `started` as a skill call?** The maintainer suggests the skill
   call: it touches the rule "Doubt goes to you". The council suggests shipping. Suggestion:
   ship. The skills report `started` before any call that has a side effect, so the shim's
   moment is the same or later. To decline, close this PR.
2. **Which calls are read-only?** The task lists Read, Glob, Grep, Agent, ToolSearch, and a
   Bash `cue report` command. Suggestion: add Skill, TodoWrite, Task (the alias of Agent), and
   NotebookRead. They change nothing outside the session. Any Bash call that is not `cue report`
   counts as a change, even `ls`.
3. **A duplicate `started` sets `CurrentItem` again.** It writes no entry. Suggestion: keep the
   `CurrentItem` update, so a run with several items that reports `started` for an earlier item
   again still counts egress for that item.

Not in scope:

- A run with several items, a reply, an attach, an exec run, a run without a guard, a gone
  item. They keep the explicit report.
- The probe. It does not change.
- Removing the `started` steps from the skills. That is a contrib PR after the release.
- Records of `done`, `failed`, and `needs-input`. The skill still reports them.

What the guard still refuses: no change. The shim reads the guard's answer and never changes
it. A denied call does not record `started`.

## Build appendix

### Problem

Every run pays one turn for `cue report started`, and the skill text carries the step. The
sample in `docs/specs/cue-26.md` shows 223 of 228 runs doing it. The call adds no
information: the shim sees the first call that can change something, and `started` exists to
mark that point. The first slice (`CUE-26`) removed the file reads. This slice removes the
report.

### Goal

- For a run with one item, of kind run, not interactive, with a guard, and not gone, the
  journal holds a `started` entry for the item before the guard answers the first allowed call
  that is not read-only.
- `gctx.CurrentItem` is that item from the same moment, so the egress limit counts that call
  for the item.
- A read-only call, a denied call, and `cue report progress` do not record it.
- A second `started` for the item answers OK and writes no entry.
- A run with two items behaves as today.
- The system prompt of a run that qualifies says that cue records `started`.
- A run that ends before its first such call has its item at `ready`, not `unsure`.

### Design

**The condition.** The daemon decides once, in `startRun` (`internal/daemon/runs.go:533`):
`mode == harness.ModeRun`, one claimed item, that item not gone, and the launch has a guard
(`l.Guard`). It sets:

- `harness.Request.ShimStarted bool` (`internal/harness/harness.go:26`), for the prompt;
- `protocol.Spec.StartedByShim bool` with `json:"started_by_shim,omitempty"`
  (`internal/protocol/protocol.go:20`), for the shim.

The shim also checks `!spec.Interactive` and `spec.Kind == "run"`. An old shim never sees the
field, and the same binary writes and reads it.

**The shim** (`internal/shim/shim.go`, new `internal/shim/started.go`):

- New fields on `shim`: `started map[string]bool` (item IDs with a `started` entry) and
  `ended map[string]bool` (item IDs with a `done`, `failed`, or `needs-input` report).
- `handleReport` (`shim.go:204`) for the verb `started`: under `s.mu`, if `started[id]` is
  true, set `CurrentItem = id`, write no entry, and answer `OK` with `Gone`. Otherwise write the
  entry as today and set `started[id]`. The check and the write share one lock hold, so the
  skill's report and the shim's record cannot both write. For `done`, `failed`, and
  `needs-input`, set `ended[id]`.
- `handleGuard` (`shim.go:304`), for a run with `spec.StartedByShim`, while no item has been
  started:
  1. `candidate := !readOnly(call, gctx)`. `readOnly` is in `started.go`: the tools Read,
     NotebookRead, Glob, Grep, Agent, Task, ToolSearch, TodoWrite, and Skill, and a Bash command
     in which every segment is `cue report` or `<CueBin> report` (`guard.SplitCommand`, as
     `internal/guard/bash.go:54` reads it).
  2. For a candidate, when the item is not in `ended` and `goneItems()` (`shim.go:290`) does not
     list it: set `gctx.CurrentItem` to the item, then call `guard.Decide`. For any other call,
     set nothing.
  3. When `Decide` allows the candidate: write the `started` entry (`Verb: "started"`, `Item`)
     with `writeLocked`, then the guard entry, then answer. When the write fails, answer deny with
     the rule `journal`, as `shim.go:326` does. When `Decide` denies the candidate, reset
     `CurrentItem` to empty.
  4. A gone item latches: the shim never records `started` for it.

`CurrentItem` is set before `Decide` so that `countEgress` (`internal/guard/guard.go:148`)
counts the first call, for example a `WebFetch`, under the item and not under the empty key.

**The prompt** (`internal/harness/claude.go:60-92`). `systemPrompt` takes a small options
struct in place of the `bool`. `SystemPrompt` and `SystemPromptContext` keep their signatures
and output. A new `SystemPromptWith(opts, ...)` serves `Build` (`claude.go:158`). When
`ShimStarted` is true, the first bullet of the item list becomes:

> - cue records `started` for you at your first call that can change something.

The other bullets stay. The probe line stays.

**The store** (`internal/store/items.go:703`). No code change. An `in_flight` item moves to
`ready` at a harness end, and only a `started` item moves to `unsure`. A test holds this.

**Docs.** `docs/design.md`, near "Doubt goes to you" (line 164) and the context-files text from
slice 1 (about line 1519): who records `started`, the read-only list, and the one-item rule.
`AGENTS.md`, the `internal/shim` row.

### Security

No change to the guard, the policy, or the secrets. The shim adds no allow rule. It calls
`guard.Decide` as before and writes a journal entry for a call that Decide allowed.

The run cannot forge the entry: only the shim writes the journal. A run can avoid `started` by
making read-only calls only; those calls change nothing. A denied call never records it, so a
refused write cannot move the item to `started`.

The attack inputs for `internal/guard/attacks_test.go` do not change, because `Decide` does
not change. `internal/shim/started_test.go` holds these cases instead; each one must leave the
journal without a `started` entry:

- a Bash call `cue report probe; rm -rf x` (a segment that is not `cue report`): it is a
  candidate, and the guard denies it;
- a Write to `.env` that the guard denies;
- a Write after the item reported `done`: the shim writes no `started` entry for an ended item.

### Tests

- `internal/shim/started_test.go` (new; a helper builds a `shim` with `gctx`, `spec.StartedByShim`,
  one item, and a policy that allows Write to the item folder):
  - the first allowed Write writes `started` and sets `CurrentItem` before the response, and the
    `started` entry has a lower sequence number than the guard entry;
  - Read, Glob, Grep, Agent, ToolSearch, Skill, `cue report progress`, and `cue report probe`
    do not write it;
  - a denied Write does not write it and leaves `CurrentItem` empty;
  - a second allowed Write writes no second entry;
  - an explicit `started` after the shim's record answers OK, writes no entry, and sets
    `CurrentItem`; an explicit `started` first, then a Write, gives one entry;
  - a WebFetch as the first call counts its egress under the item;
  - a gone item, a run with two items, `StartedByShim` false, and `Interactive` true write no
    entry;
  - a Write after `cue report done` writes no entry;
  - the attack inputs under Security.
- `internal/harness/fields_test.go`: golden prompts for `ShimStarted` with and without context;
  the two existing goldens do not change; `Build` sets the line only when `ShimStarted` is true.
- `internal/daemon`: `StartedByShim` is true for one item in a run, false for two items, for
  a reply, and for a gone item. `spec.json` omits the field otherwise.
- `internal/store/items_test.go`: an item `in_flight` at `EndRunItems(EndHarness)` is `ready`,
  not `unsure`; a `started` item is `unsure`, as today.
- `test/upgrade-check.sh`: a run in flight during the upgrade ends as before; it has no
  `started_by_shim` and keeps its skill's report.
