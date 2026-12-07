# The PR summary

Every dev-cue job ends in a PR, and a person reviews it to decide: merge to approve, close
to reject. While the job `auto-merge` runs, a merge does not show that a person read the PR.
For a job that supports revisions (every dev-cue job, when its job file sets `app_id`), there is a third answer:
request changes, and the job runs again with the comments (`REVISION.md`). A run writes `<dir>/out/summary.md` as the briefing for that decision. The gate
puts it at the top of the PR body, and adds "How to answer" and a footer with the job, the
item, and the last run with its cost, such as
`_Written by the cue job spec-draft for item CUE-5:spec · run:rat36 · $1.87._`. After more
than one run, the footer adds the count and the total cost. For a council, the gate also
adds "Scores", a table that it builds from the personas' SCORES blocks; do not write one
yourself. Write for a reviewer who has one minute.

## The outcome

Before `cue report done`, a run reports its outcome with `cue report summary`. The outcome
is short, and it is not the PR summary. cue shows its first line in the run lists. It has
this shape, and only the first line is required:

```
<what the run did, at most 100 characters>
result: <link, such as a PR URL>
not done: <what the run could not do>
waits: <the decisions that wait for a person>
```

`out/summary.md` is the briefing that follows the outcome. It does not repeat the first line.

## Sections

Use these headings, in this order. Leave out a section that would be empty, except the
first.

```markdown
## What you need to know
- 3 to 5 bullets: what this PR does, and what is surprising, risky, or new.

## Decisions for you
1. Each open question that only the reviewer can answer, with your suggestion and its
   reason. Merging the PR accepts the suggestions.

## Decisions made
- Each choice that you made yourself, with its reason in one line.

## Screenshots
Captures of what a person sees, as text in code blocks, at 80x24: TUI screens
(`TestDrive` in `internal/tui/drive_test.go`), CLI output, or ASCII mock-ups.

## Details
<details><summary>More</summary>

What a careful reviewer may want: council rounds and each persona's verdict, dissent,
the files changed, the tests, and what you could not check.

</details>
```

## Rules

- At most 12,000 characters. Put long material under Details.
- Plain language: short sentences, active voice, one term for each concept.
- No secrets, tokens, or private paths outside the repository.
- Say what you did not check, such as "the tests did not run here; CI runs them".
