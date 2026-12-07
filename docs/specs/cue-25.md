# CUE-25: One short outcome for each run

This spec is slice 1 of 2. It covers capture: the report, the store, the gate kit, and the
skills. Slice 2 (`CUE-25.2`) covers display. Both follow `docs/specs/cue-25/plan.md`.

## Problem

A run states its outcome in three places, and none has a fixed short shape:
`out/summary.md` (22 lines median for build, 28 to 53 for spec-draft and the councils), the
last message of the session (860 to 2,450 characters), and the text of `cue report done`.

The `summary` column of the `runs` table is empty for all 327 dev-cue runs. The TUI and
`cue show` have no outcome line to show, and the user asked for status about ten times in
five days. The first sentence of the last message is usually a good outcome. The rest repeats
`out/summary.md`.

The path to the column already exists, and no skill uses it:

- `cue report summary <text>` is in `internal/cli/inrun.go:86`. The shim clips the text to
  2,000 characters (`internal/shim/shim.go:210`). The daemon stores it with
  `store.SetRunField(…, "summary", …)` (`internal/daemon/runs.go:697`).
- `docs/design.md:1507` lists the verb. `internal/tui/runs.go:194` and `internal/cli/cli.go:791`
  already print `runs.summary`.
- Only the test scripts call the verb (`test/e2e.sh:45`).

## Goal

- Each dev-cue run ends with one outcome in `runs.summary`. Its first line has at most 100
  characters (the shim refuses more than 120) and says what the run did.
- The outcome has three optional fields after the first line: the result link, what the run
  could not do, and the decisions that wait for a person.
- The ended hook of a gate receives each run's outcome, so a gate can refuse a run with none.
- The skills of `contrib/dev-cue` report the outcome with `cue report summary`. They do not
  write a second free-form summary in the last message.
- A store that holds old plain-text summaries keeps working.

## Not in scope

- Display. The TUI runs view, `cue show`, the inbox, and the PR body show the full outcome in
  slice 2. Slice 1 changes only the places that print `runs.summary` today, so that they
  print the first line.
- `cue report done`. It stays `done <item>` with no text (see "Decisions made" in the PR
  summary).
- A new column or table. The outcome is text in `runs.summary`.
- The system prompt of `internal/harness/claude.go:66`. It serves every job, not only dev-cue.
- The skills in `contrib/dev-listen`.
- The guard, the policy, and secrets.

## Design

### The outcome text

One run has one outcome. A run with several items names each item in the first line, such as
"Wrote specs for CUE-5 and CUE-6", and lists the links in the result field.

`runs.summary` holds plain text in this fixed shape. Only the first line is required:

```
<what the run did, at most 100 characters>
result: <link, such as a PR URL>
not done: <what the run could not do>
waits: <the decisions that wait for a person>
```

The label of each field is lowercase and is followed by a colon and one space. A field has
one line. The shim writes a field only when the report gave it.

Add `internal/store/outcome.go`:

```go
type Outcome struct{ Line, Result, NotDone, Waits string }
func ParseOutcome(s string) Outcome   // never fails: old text is Line
func (o Outcome) String() string      // the text above
func OutcomeLine(s string) string     // the first line of s
```

`ParseOutcome` reads the lines after the first. A line with a known label sets that field.
Any other line joins the first line with a space, so an old summary of several lines still
prints on one line. This also keeps the 327 empty and the old plain summaries valid.

### The report

`cue report summary` takes the first line as words, then optional flags:

```
cue report summary "Wrote the spec for CUE-25" --result https://github.com/org/repo/pull/9 \
  --not-done "no screenshots" --waits "refuse an empty outcome?"
```

- Change `cmdReport` (`internal/cli/inrun.go`). The words before the first flag are the first
  line. The old form, `cue report summary Reviewed the pull requests`, still works.
- A flag value that holds a newline is cut at it. An unknown flag is an error that names it.
- The CLI builds the text with `Outcome.String()` and sends it in `req.Text` as today. No
  protocol field changes.
- `reportUsage` and the help line in `internal/cli/cli.go:86` show the flags.

The shim checks the text before it writes the journal entry (`internal/shim/shim.go:210`):

- The first line is not empty and has at most 120 characters. 120 is a hard limit; the skills
  aim for 100. A longer line returns `Response{Error: "the outcome line has N characters; at most 120"}`.
- Each field has at most 300 characters. The whole text keeps the clip of 2,000.
- On an error, `cue report summary` prints the message and exits 1. It does not print
  "Stop working on this item", because the verb has no item. The skill shortens the line and
  runs the command again.

A second `cue report summary` in the same run replaces the first. The daemon needs no change
(`internal/daemon/runs.go:697`). A run that gives none leaves `runs.summary` empty, and every
screen shows what it shows today (`run <id>`).

### The ended hook

A gate must see the outcome to refuse a run that has none.

- `store.RunCost` (`internal/store/item_runs.go`) gets `Outcome string`. `ItemRuns` selects
  `r.summary`.
- `gate.RunInfo` (`internal/gate/v2.go:92`) gets `Outcome string` with the JSON name
  `outcome`. `runInfos` (`internal/daemon/hooks.go:207`) fills it.
- The kit type `EndedRun` (`internal/gate/kit/gate.ts:209`) gets `outcome: string`.
  `endedRuns` (`gate.ts:557`) reads it. A missing value is `""`, because an older cue sends
  none. A value that is not a string is a `GateError`, as for `cost`. This is the typed
  answer to the task's first question: the outcome is a field of the ended request, and the
  kit checks its type.
- Bump the kit version (`KIT 8`) as the repo does for a kit change, and update the kit's tests
  in `internal/gate/kit/testdata`.

`contrib/dev-cue/lib.ts` gets one helper:

```ts
/** "" when the last run gave an outcome; else the reason to refuse. */
export function outcomeRefusal(runs: EndedRun[]): string
```

It checks the last run of `runs`. The gate that publishes a PR calls it next to its other
output checks, and throws with the same wording as they do: `refused: the run's outcome: it
has none. Run cue report summary in the run and retry the item`. The gates are
`spec.gate.ts`, `triage.gate.ts`, `council.gate.ts`, and `build.gate.ts` (the first run and
each revision; not a `fix` or `resolve` item that opens no PR body). `review.gate.ts` does not
refuse: a review has no PR body, and its verdict comes from `out/review.json`.

### The skills

Each skill in `contrib/dev-cue/skills/` (`spec-draft`, `triage`, `dev-council`, `build`,
`review`) changes in the same way:

1. Before `cue report done <ref>`, run `cue report summary "<what the run did>"` with
   `--result`, `--not-done`, and `--waits` as they apply. State the 100-character aim.
2. The last message of the session is the first line of the outcome and nothing else. The
   skill does not repeat `out/summary.md`.
3. `out/summary.md` stays the PR briefing. The skill does not repeat the outcome line in it.

`spec-draft/SKILL.md` step 7 and the revision steps change. The `dev-council`, `triage`,
`build`, and `review` skills change at their `cue report done` steps (`dev-council/SKILL.md:126`,
`triage/SKILL.md:108`, `build/SKILL.md:100`, `review/SKILL.md:137`).

`contrib/dev-cue/SUMMARY.md` gets a short section "The outcome" before "Sections". It gives
the shape above and says that `out/summary.md` is the briefing that follows the outcome.
`contrib/dev-cue/README.md` names the new refusal where it lists what `ended` refuses
(near line 235).

### The places that print `runs.summary` today

`runs.summary` can now hold up to four lines. Each site that prints it as one line uses
`store.OutcomeLine`:

- `internal/cli/cli.go:791` (`cue show`)
- `internal/tui/runs.go:43` and `:194`, `internal/tui/view.go:1444` and `:1614`, and
  `internal/tui/runview.go:404`

Slice 2 replaces these lines with the full outcome.

### docs/design.md

Change the `report.sock` list (`docs/design.md:1499`): `summary` takes the first line and the
three flags, with the limits above. Add the `outcome` field to the ended request. Add one
paragraph on the outcome text and on the refusal of an empty outcome by the dev-cue gates.

## Security

No change. `cue report` is already allowed with any arguments (`internal/guard/bash.go:49`),
and `summary` already writes only the run's own journal. The text of the outcome is data from
a model. The gate reads it as text, never as a command, and `store.Clean` removes control
characters. The gate must still treat a PR link in `result` as a hint: it builds the PR body
from its own PR link, not from the outcome (slice 2).

## Tests

- `internal/store/outcome_test.go`: `ParseOutcome` and `String` round trip; an old
  multi-line text becomes one line; an unknown label stays in the first line; an empty text
  gives an empty outcome; `OutcomeLine`.
- `internal/cli/inrun_test.go` (`reportWith`): flags build the text; the old form works;
  an unknown flag fails with exit 1 and sends nothing; the usage line count changes
  (`inrun_test.go:120`).
- `internal/shim/shim_test.go`: an empty first line, a line of 121 characters, and a field of
  301 characters are refused and write no journal entry; a valid outcome is written.
- `internal/daemon` (the test that applies a `summary` entry): two reports in one run keep the
  second; the stored text is the whole outcome.
- `internal/store`: `ItemRuns` returns `Outcome`.
- `internal/gate/v2_test.go` and `internal/daemon/hooks_test.go`: the ended request holds
  `outcome` for each run.
- `internal/gate/kit/testdata`: `endedRuns` accepts a missing outcome, reads a string, and
  rejects a number.
- `contrib/dev-cue/lib.test.ts`: `outcomeRefusal` returns `""` for an outcome and a reason for
  none or for no runs.
- `contrib/dev-cue/spec.test.ts`, `build.test.ts`, and the triage and council tests: the
  ended hook throws the refusal for a run with no outcome and passes for one with an outcome.
- `contrib/dev-cue/skills.test.ts`: each of the five skills names `cue report summary` before
  `cue report done`.
- `internal/tui/view_test.go` and the `cue show` test: a run with a four-line outcome prints
  only the first line.
- `test/e2e.sh`: one run reports an outcome with the three flags; `cue show` prints its first
  line.

## Open questions

1. Should the four PR gates refuse a run with no outcome? Suggestion: yes. The skill steps run
   in the same session, so a missing outcome means a skipped step, and the message tells the
   person what to do. The cost: an item whose skill forgets the step waits until a person
   retries it, like the other output refusals.
2. Should the shim refuse a first line over 120 characters, or cut it? Suggestion: refuse.
   A cut line loses the end of the sentence, and the skill can shorten it at once.
