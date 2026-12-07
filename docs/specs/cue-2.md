# CUE-2: Add a description to jobs

## Problem

A job file has no field that says what the job does. Authors write the purpose in YAML
comments, such as the header of `contrib/dev-cue/build.yaml:1-3`. cue does not show these
comments anywhere:

- `cue jobs` shows the name, trigger, gate, mode, state, runs, queue, and cost
  (`internal/cli/cli.go:303`).
- `cue show job:<name>` shows the state, error, trigger, gate, harness, and cost
  (`internal/cli/cli.go:591-595`).
- `cue validate` shows the prompt, harness, and policy (`internal/cli/cli.go:1134-1153`).
- The TUI's job detail block shows the trigger, gate, egress, last check, priority, queue,
  and holds (`internal/tui/view.go:957-992`).

A person who has many jobs, or jobs from a teammate, must open each file to learn what
it does.

## Goal

- A job file accepts an optional `description`: one line of plain text, at most 200
  characters.
- `cue validate` refuses a description that is too long or that has a control character
  such as a newline.
- `cue show job:<name>`, `cue validate`, and the TUI's job detail block show the
  description when the job has one.
- `cue jobs` keeps its columns. `cue jobs --wide` adds a DESCRIPTION column.
- `--json` output of `cue jobs` and `cue show job:<name>` has a `description` field.
- `schema/job.v1.json` declares `description` with the same limits.
- The three jobs in `contrib/` have a description.

## Not in scope

- Gates get no description field. A gate belongs to one job, so the job's description
  covers it. `Gate` (`internal/job/job.go:70-86`) does not change.
- The Jobs list in the TUI gets no new column. The TUI rules in `README.md:133-143` stay:
  the detail block shows only what the row does not.
- Markdown or multi-line text in a description. A description is plain text.
- The job file version stays 1. The field is optional, so old files stay valid.

## Design

### Job file

Add a field to `Job` in `internal/job/job.go:18`, after `Version`:

```go
// Description says in one sentence what the job does. cue shows it; it has no effect
// on a run.
Description string `yaml:"description" json:"description,omitempty"`
```

`LoadFile` decodes with `KnownFields(true)` (`internal/job/job.go:205`). Today it refuses a
`description` key as an unknown field. After the change it accepts it.

In `applyDefaults` (`internal/job/job.go:219`), trim the surrounding white space with
`strings.TrimSpace`. A YAML block scalar (`description: >`) ends with a newline, and the
trim removes it.

In `Validate` (`internal/job/job.go:274`), add two checks, in the style of the existing
ones:

- `description must be at most 200 characters` when `utf8.RuneCountInString` is more
  than 200.
- `description must be one line of plain text` when the description has a rune for which
  `unicode.IsControl` is true. This refuses newlines, tabs, and terminal escape sequences.

The second check matters because the TUI and the CLI print the text into a terminal. An
escape sequence in a job file must not change what the terminal shows.

### API

Add `Description string \`json:"description,omitempty"\`` to `JobView` in
`internal/daemon/api.go:60`. Fill it in `jobView` (`internal/daemon/api.go:96-127`) from
`j.Description`, next to `v.Harness`. A job that does not load has no description; the
TUI and the CLI already show its error instead.

### `cue show job:<name>`

In `cmdShow` (`internal/cli/cli.go:590`), print the description on the line after the
header, before `error` and `trigger`:

```
job:spec-draft  active
about    Writes a spec for each Backlog.md task with the status Idea, and opens a PR.
trigger  every 5m · gate kit · claude-code dontAsk · $0.00 of $3.00 today
```

Leave out the line when the description is empty. The label `about` fits the existing
eight-column labels (`error   `, `trigger `, `hold    `).

### `cue validate`

In `cmdValidate` (`internal/cli/cli.go:1134`), print the description after `✓ job:<name>
is valid` and before `prompt`, with the same ten-column label:

```
✓ job:spec-draft is valid
    about     Writes a spec for each Backlog.md task with the status Idea, and opens a PR.
    prompt    /spec-draft
```

### `cue jobs --wide`

`cmdJobs` (`internal/cli/cli.go:292`) takes no arguments today, and the dispatch at
`internal/cli/cli.go:150-151` does not pass `rest`. Change it to
`cmdJobs(c, o, rest)`, and parse `--wide` the way `cmdStats` does
(`internal/cli/stats.go:279-302`). Refuse other arguments with a usage error.

With `--wide`, add `DESCRIPTION` as the last column. Show `—` for a job without one, as the
RUNNING and QUEUED columns do (`internal/cli/cli.go:305-312`). Without `--wide`, the output
does not change. Update the usage line at `internal/cli/cli.go:45` to
`cue jobs [--wide]`.

### TUI

In `jobDetail` (`internal/tui/view.go:957`), add the description as a body line of the
block. `block` (`internal/tui/view.go:760`) wraps it to the width.

Put it after the queue, gate note, hold, and condition lines. `layout`
(`internal/tui/view.go:581-602`) drops the meta line first, then the last body line. So
when the screen is short, the description gives way before the reason why a job stops,
which keeps the rule "the title and the reason stay". When the job has no other body
lines, the description is the first body line and stays.

### Schema

Add to `properties` in `schema/job.v1.json`, after `version`:

```json
"description": {
  "type": "string",
  "maxLength": 200,
  "pattern": "^[^\\u0000-\\u001f\\u007f-\\u009f]*$",
  "description": "One sentence that says what the job does. cue shows it in cue show, cue validate, cue jobs --wide, and the TUI."
}
```

JSON Schema counts `maxLength` in code points, as `utf8.RuneCountInString` does. The
pattern matches the C0 and C1 control characters, which are the ones that `unicode.IsControl`
reports.

### Job files

Add a `description` to each job in `contrib/`. Proposed text, from each file's header
comment:

- `contrib/dev-cue/spec-draft.yaml`: "Writes a spec for each Backlog.md task with the
  status Idea, and opens a PR that moves the task to Ready."
- `contrib/dev-cue/build.yaml`: "Builds each Ready task that has a spec, opens a PR that
  moves it to Done, and fixes the PR's CI."
- `contrib/dev-listen/listen-team-review.yaml`: "Reviews the PRs that teammates post in
  #team-review, and reviews them again when the author asks."

Keep the header comments; they also hold install notes.

### Docs

- `docs/design.md:182-199`: add `description:` to the example job, under `version: 1`.
- `README.md`, "Write a job" (`README.md:201`): one sentence that says what the field is
  and where cue shows it.

## Security

No change. The field does not change the guard, the policy, or the secrets. It has no
effect on a run. The control-character check in `Validate` stops a job file from putting
terminal escape sequences into the CLI and TUI output.

## Tests

- `internal/job/job_test.go`, `TestValidate` (line 17): add cases.
  - `description` of 200 characters: valid.
  - `description` of 201 characters: error contains `at most 200`.
  - `description` with `\n` inside the text (a quoted YAML string): error contains `one line`.
  - `description` with `\x1b[31m`: error contains `one line`.
  - `description: >` block scalar of one line: valid, and the loaded value has no trailing
    newline.
- `internal/daemon`: a test that `jobView` copies the description, next to the existing
  API tests.
- `internal/cli`: a test that `cue jobs` without `--wide` prints the same header as today,
  that `--wide` adds `DESCRIPTION`, and that an unknown argument is refused.
- `internal/tui/view_test.go`: a test that the job detail block shows the description,
  and that a short screen drops the description before a hold line, in the style of
  `TestDetailGivesWayInOrder` (line 216).
- A test that loads each job file in `contrib/` and checks that it has a description. The
  dev-cue jobs are already loaded in `TestContribDevCueGates`
  (`internal/gate/contrib_test.go:51`); the dev-listen job in `TestContribListenGate`
  (line 17).

## Open questions

1. **The length limit.** This spec proposes 200 characters. A shorter limit, such as 120,
   fits `cue jobs --wide` on one terminal line; a longer one gives room for a full
   sentence. Which limit?
2. **The label `about`.** `cue show` and `cue validate` align their labels in eight and ten
   columns, and `description` is eleven characters. This spec uses `about`. Is a different
   label, or a wider label column, better?
3. **The jobs that cue writes.** `cue init <name>` writes `exampleJob`
   (`internal/cli/cli.go:1194`), and cue also writes `AuditJobYAML`
   (`internal/initaudit/workspace.go:112`) and `canaryJob` (`internal/cli/system.go:345`).
   The task names only `contrib/`. Should these templates get a description too? This
   spec proposes yes for `exampleJob`, so that new authors see the field, and leaves the
   other two as they are.
4. **The TUI position.** This spec puts the description after the hold lines, so that it
   gives way first. A reviewer who prefers it first in the block, at the cost of the
   rule above, must say so.

## Decisions

The reviewer leaves the open questions to the build. For each one, the build takes this
spec's proposal: a limit of 200 characters, the label `about`, a description in
`exampleJob` only, and the description after the hold lines. The build may choose
differently when the code shows a better choice. The build PR's summary states each
choice and its reason.
