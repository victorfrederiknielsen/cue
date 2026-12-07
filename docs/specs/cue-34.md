# CUE-34: A one-screen card for each job

## Problem

A person who wants to know "what does this job do, and when does an item pass?" must read
many files. For `build`, that is 8 files and about 3,700 lines: `contrib/dev-cue/build.yaml`,
`build.gate.ts` (741 lines), the part of `lib.ts` that it reaches, `skills/build/SKILL.md`,
`REVISION.md`, `SUMMARY.md`, `dev-cue.lifecycle.yaml`, and the README. The pass rule is
spread over three places: the run reports done, the `ended` hook does not refuse, and a
person merges.

On 2026-11-05 the user needed four requests to understand one job. The `description` field
(CUE-2) is one line. The best summary today is the 48-line comment at the top of
`contrib/dev-cue/build.gate.ts`. Nothing checks that comment against the code, so it can
drift.

## Goal

- `cue show job:x`, `cue job render`, and the TUI Jobs tab show the same card for a job.
  One Go function builds its text.
- The card fits 80x24 for every job. A key (TUI) or a flag (CLI) shows the full detail.
- The card has five parts: Items, Run, Pass, Limits, Hand-over.
- A gate declares its item kinds and its `ended` refusals as typed data. A test and a
  runtime check fail when the declaration and the code disagree.
- A job whose gate has no declaration still gets a card. It shows the parts that cue can
  read, and says which parts are not declared.
- The `build` gate declares its card. A golden file holds the card of `build`.

## Not in scope

- No change to the guard, the policy, the job file schema (`schema/job.v1.json`), the
  store, or the protocol between the daemon and the gate.
- No change to how a run, a gate hook, or a lifecycle handover works. The card only reads.
- No card for a lifecycle. `cue show lifecycle:x` stays as it is.
- The other dev-cue gates (`triage`, `council`, `spec`, `review`, `auto-merge`) get the
  fallback card. A later task adds their declarations. This spec declares only `build`,
  and `spec.gate.ts` as a second example (see Design, step 6).
- The 48-line comment at the top of `build.gate.ts` stays. The card replaces its
  summary role, not its detail.

## Design

### 1. Where each part comes from

Answer to the open question "which parts come from where": cue reads what it can from the
job file and the lifecycle, the gate declares only what code alone knows, and the author
writes nothing new.

| Part | Content | Source |
|---|---|---|
| Header | name, description, lifecycle stage | job file `description`; `daemon.JobView.Lifecycle` and `Stage` (`internal/daemon/api.go:92`) |
| Items | each kind of item and what starts it | gate declaration `card.kinds` (new) |
| Run | skill, model, permission mode | job file `skill`, `model`, `permission` |
| Run | policy in short: counts of read and write globs, commands, web hosts, egress rules, spike | job file `policy` (`internal/job/job.go:103`) |
| Pass | what the `ended` hook refuses | gate declaration `card.refuses` (new) |
| Pass | who approves the result | lifecycle stage `approve`: `merge`, `review`, or `none` (`internal/job/lifecycle.go:63`) |
| Limits | parallel runs, items, attempts, timeout, cost per item, cost per day | job file `limit` (`internal/job/job.go:150`) |
| Hand-over | the next job or jobs | lifecycle stage `then` |

A part with no source shows one line, such as `Items: the gate does not declare its kinds`.
No part uses free text from the author.

### 2. The declaration

In `internal/gate/kit/gate.ts`, `Hooks` and `JobHooks` (lines 222 and 293) get an optional
`card` value:

```ts
export type Card = {
  /** One entry for each kind of item that check reports. */
  kinds: { name: string; match: string; starts: string }[];
  /** One entry for each reason that ended refuses a result. */
  refuses: { id: string; prefix: string; text: string }[];
};
```

- `name` is the kind, such as `build`, `fix`, `revise`, `merge`.
- `match` is a regular expression source that the item's source ID must match, such as
  `^[^:]+:fix@[0-9a-f]{12}$`.
- `starts` is one sentence in plain language: `CI failed on the open PR, at that head`.
- `prefix` is the start of the error message that `ended` throws. `build.gate.ts` and
  `lib.ts` already start each refusal with `refused:` (`contrib/dev-cue/lib.ts:52`).
- `text` is one sentence for the card: `a file outside the allowed paths`.

`describe()` (`internal/gate/kit/gate.ts:237` and `:264`) adds `card` to its result.
`internal/gate/v2.go` `Types` (line 44) gets `Card *CardDecl json:"card,omitempty"`. Go
checks the declaration when it parses the describe output: a kind or refusal with an empty
field, a duplicate name, or a `match` that does not compile makes `Describe` fail with a
message that names the field. An old gate that declares no card still parses.

Bump `KIT` (`gate.ts:16`) to 9, because the describe output has a new field. `cue install`
and the kit's tests already follow this rule for other kit changes.

### 3. The drift checks

Two checks make the card follow the code.

1. **Runtime, kinds.** In `run()` for the `check` hook, when the gate has a `card`, the kit
   tests each reported item's source ID against the `match` of every kind. An item that
   matches no kind fails the check with
   `item <id> matches no declared kind in card.kinds`. A check that fails this way shows in
   the gate log, and no item is created. This makes a new item kind impossible to add
   without a card entry.
2. **Tests, refusals.** `contrib/dev-cue/build.test.ts` runs each `refuse` path of `ended`
   with a fixture and checks that the error message starts with a declared `prefix`. It
   also checks that every declared `id` has at least one fixture. A new refusal in
   `lib.ts` fails the first check until it has a `card.refuses` entry.

The runtime check covers kinds only. Refusals are thrown deep in `lib.ts` helpers, so a
runtime check would need a wrapper around every throw. See Open questions.

### 4. One renderer

New package `internal/card`:

```go
type Card struct { ... }                       // plain data, JSON-ready
func Build(j *job.Job, decl *gate.CardDecl, st *job.Stage, lc *job.Lifecycle) Card
func (c Card) Lines(width int, full bool) []string
```

- `Build` combines the three sources in the table above. `decl` is nil for a gate with no
  declaration, for a job with no gate, and when `Describe` fails.
- `Lines` returns plain text, no ANSI codes. At `full` false, it returns at most 22 lines
  at any width of 80 or more. At `full` true, it returns every line.
- The TUI adds colour by line prefix only. It never changes the words.

Wiring:

- `internal/daemon/api.go`: `JobView` gets `Card *card.Card json:"card,omitempty"`. Only
  `GET /jobs/{job}` sets it, like `Sources` (`api.go:96`). The daemon calls
  `gate.Describe` (`internal/daemon/gate2.go:35`), which caches by file, so the card adds
  no new gate run on a normal request.
- `internal/cli/cli.go` `cmdShow`, `case "job"` (line 711): print `Card.Lines(80, full)`
  first, then a blank line, then the existing lines (state, holds, counts, gate log). The
  flag `--full` prints the full card. `--json` adds the `card` object to the existing
  output.
- `internal/cli/jobcmd.go` `cmdJob` (line 21): after `wrote <file> (<n> sources)`, print
  the card of the job that it wrote. It builds the card from the new job file and runs
  `Describe` on the job's gate. A `Describe` failure prints the card without gate parts
  and one line `card: gate not described: <reason>`. It never fails the render.
- `internal/tui/view.go` `jobDetail` (line 1013): the detail block is short by design and
  stays as it is. A new key opens the card as a full-screen view of the selected job, and
  `esc` closes it. The key is `i` if the Jobs tab does not use it; `c` is taken
  (`internal/tui/tui.go:998`, check now). The key bar shows the key only on a job row that
  has a card. The view has the scroll keys of the other full-screen views for the full
  card. Add the key to the keys of `internal/tui/jobrows.go` `headKeys` (line 469) only
  for job rows, not for lifecycle heading rows.

### 5. The 24-line rule

Answer to the second open question: yes. The card is 22 lines or fewer (the TUI adds a
title line and a key bar to make 24). The screen of the card at 80x24 has this shape:

```
job:build  Builds each Ready task that has a spec…  (stage 5 of 6, dev-cue)
ITEMS      what starts each
  build    the task is Ready on main and has a spec
  fix      CI failed on the PR; at most 3 rounds
  revise   a reviewer requested changes
  merge    main conflicts with the PR in text files
  +2 more kinds (full)
RUN        skill build · sonnet · auto
  policy   read 2 · write 0 · 18 commands · 12 web hosts · egress max 20 · spike 1x5m
PASS       the run reports done, then ended must not refuse:
  refuses  a path outside the allowed files · a secret-like line · a symlink change
  approve  review (the review job reads the PR)
LIMITS     2 runs · 1 item · 2 attempts · 60m · $100.00 each · $300.00 a day
HAND-OVER  none: build is the last stage
```

Rules when a job has more parts than fit:

- Items: show up to 5 kinds. When there are more, show 4 and one line `+N more kinds`.
- Pass refusals: join the `text` values with ` · ` and cut at the width with `…`. Show
  at most 2 lines.
- A long description cuts at the width with `…`.
- `full` shows every kind and every refusal on its own line, then the full lists of
  the policy (each glob, command, and host), then the limits one to a line.
- Long lines cut at the width. No line is wider than the screen (AGENTS.md TUI rules).

### 6. Declarations for `build` and `spec`

`contrib/dev-cue/build.gate.ts` declares `card.kinds` for `build`, `fix`, `ask`, `revise`,
`conflict`, and `merge`, with the wording of the comment at the top of the file. It
declares `card.refuses` for each message that `refuse` (`lib.ts`) and `endedOutcome` can
throw: a forbidden path, a secret-like line, a symlink change, a file over the limit
(`LIMITS`, `lib.ts:21`), and a push over a commit that cue did not make. The build reads
the exact list from `lib.ts` and `FORBIDDEN` (`lib.ts:24`).

`contrib/dev-cue/spec.gate.ts` declares its own card the same way. It shows that the type
suits a second gate with different kinds (`spec`, `revise`).

The other gates keep the fallback card.

### 7. docs

- `docs/design.md`: add a short section "The job card" that names the three sources, the
  runtime check, and the 22-line rule. Add the `card` field to the describe output where
  the kit is described, and the `--full` flag to the `cue show job:<name>` line (line 538).
- `README.md`: add the key and the command where the Jobs tab and `cue show` are
  described.
- `contrib/dev-cue/README.md`: add a "Declare the card" paragraph for gate authors.

## Security

No change. The card is read-only text. It does not change the guard, the policy, the
secrets, or any file that a run can write.

- The card shows the policy as counts and, in the full view, as the globs and commands
  that the job file already holds. It shows no secret value. `policy.env` and `gate.env`
  show names only, or are left out.
- `Describe` runs the gate with `--describe`, as the daemon does today. `cue job render`
  now also calls it on the new job. That runs the gate file on the user's machine at the
  time of the render, after the user chose to render it. A source that the user does not
  trust is already refused without `--trust-source` (`internal/cli/jobcmd.go:30`); the
  card call follows the same option and never runs a gate when the render ran no source.
- A declaration is data that a gate author writes. The card prints it as plain text:
  strip control characters and ANSI escape sequences from every declared string in
  `card.Build`, and cut each string at 200 characters. A test covers this (see Tests).

## Tests

- `internal/card/card_test.go` (new):
  - golden card of the `build` job from its job file and its declaration (golden file in
    `internal/card/testdata/build.card`), at width 80, plain and full;
  - fallback card for a job with no declaration, and for a job with no gate;
  - more than 5 kinds gives `+N more kinds` and no more than 22 lines;
  - a 200-character description and a very long refusal cut at the width;
  - control characters and `\x1b[` in a declared string do not reach the output.
- `internal/gate/v2_test.go`: `Describe` accepts a gate with no `card`, and rejects an
  empty `starts`, a duplicate kind name, and a `match` that does not compile.
- `internal/gate/kit/testdata/kit.test.ts`: `describe()` returns `card`; `run("check")`
  fails with the named message for an item that matches no kind, and passes for items that
  match.
- `contrib/dev-cue/build.test.ts`: every `card.kinds` entry matches at least one fixture
  item ID from the existing tests, and every ID that `check` reports matches one kind;
  every refusal message in the existing `ended` refusal tests starts with a declared
  `prefix`; every declared refusal `id` has a fixture.
- `contrib/dev-cue/spec.test.ts`: the same two checks for `spec.gate.ts`.
- `internal/cli/jobs_test.go` and `jobcmd_test.go`: `cmdShow` prints the card above the
  existing lines; `--full` prints the full card; `--json` has `card`; `cue job render`
  prints the card after the `wrote` line and survives a `Describe` failure.
- `internal/daemon/api_test.go`: `GET /jobs/{job}` returns `card`; `GET /jobs` does not.
- `internal/tui/view_test.go` and `jobrows_test.go`: the key opens the card, `esc` closes
  it, the key shows only on a job row with a card, and no line is wider than the screen.
- `internal/tui/drive_test.go`: an 80x24 capture of the `build` card, for the PR summary.
- `internal/job/contrib_test.go`: the contrib jobs still load, and `build` has a non-empty
  declaration.

## Open questions

1. **Refusals at runtime.** The spec checks kinds at runtime and refusals only in tests.
   A runtime check for refusals needs a wrapper around each throw in `lib.ts`. Suggestion:
   test only, for this task. A refusal without a card entry fails CI.
2. **`cue show job:x` keeps its old lines.** The spec prints the card first and the
   state, holds, counts, and gate log below it. The whole output is then longer than one
   screen. Suggestion: keep them, because they answer "what is it doing now", and the card
   answers "what does it do". The card alone fits one screen.
3. **Card in `cue job render`.** The spec runs `Describe` on the job's gate after a
   render. Suggestion: yes, so that an author sees the card of a new job at once. The
   alternative is a card without gate parts at render time.
4. **TUI key.** `c` is taken by the gate check. Suggestion: `i`, if no Jobs-tab binding
   uses it. The build confirms this in `tui.go`.
5. **Other gates.** Only `build` and `spec` get declarations here. Suggestion: add the
   rest in a later task, one PR for each gate, since each needs a read of its code.
