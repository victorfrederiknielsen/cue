# CUE-35: Specs that a person can approve in two minutes

## Decision page

**What changes.** A spec starts with a decision page of at most 40 lines. The page holds
the goal, the decisions, what is out of scope, and what the guard still refuses. The
design and the tests move under a `## Build appendix` heading in the same file. Merging
the PR approves the page. The build run and the reviewer read the appendix.

**What the gate does.** `spec.gate.ts` refuses a spec whose page has more than 40
non-blank lines. The page is every line before `## Build appendix`. A spec with no such
heading is all page. The check runs on a first run and on a revision.

**Decisions** (merging accepts each suggestion):

1. The appendix sits in the same file, not in `docs/specs/<id>/build.md`. The build gate
   watches one blob, `docs/specs/<id>.md`, and reopens a build when it changes
   (`build.gate.ts:172`). A revision commits one file (`reviseDocument`, `lib.ts:2049`).
2. The limit is 40 non-blank lines, for every task. The task says "about 40", and a fixed
   number is easy to check. No scaling by the size that triage gave.
3. The 36 existing specs stay as they are. The check applies to a spec that a run writes
   or revises after this lands.
4. Slice 1 changes the format and the page limit only. Slice 2 adds the word limits for the
   stage documents and the "refer, do not restate" rule. A person tests that rule on one
   finished task before it applies to all (task open question 1).
5. The PR summary stays as it is. The page is its copy in the repository.

**Not in scope.** The guard, the sandbox, and the build job's checks. The PR summary format.
The stage documents (slice 2). A rewrite of any existing spec.

**What the guard still refuses.** No change. The gate check reads the text of the spec and
returns line counts. It adds no tool, path, or network access for a run.

## Build appendix

### Problem

The task measures it: 36 specs have 11,579 lines, with a median of 310. Open questions are
3 to 7% of six audited specs, and design and tests are 54 to 71%. The format
(`docs/specs/README.md`) has no summary, and no gate check limits a spec. The size cap is
`MAX_SPEC = 64 * 1024` bytes (`spec.gate.ts:33`). A reviewer who merges with "just merge"
approves text that nobody read.

### Goal

- `docs/specs/README.md` describes the decision page and the build appendix.
- A spec with more than 40 non-blank lines before `## Build appendix` is refused, with an
  error that says how to fix it.
- The spec-draft skill tells the run the format and the limit.
- Specs that run before this lands stay valid.

### Design

**Format.** Replace the "Format" section of `docs/specs/README.md` with this layout.

```markdown
# CUE-12: <the task title>

## Decision page
What changes for the user, in a short paragraph. Then the decisions, each with a
suggestion. Then what is out of scope. Then what the guard still refuses (write
"No change" when nothing changes). At most 40 non-blank lines.

## Build appendix
### Problem
### Goal
### Design
### Security
### Tests
```

The appendix holds Problem, Goal, Design, Security, and Tests, as today, in that order.
The page holds "Not in scope" and the open questions. Security keeps its full form in the
appendix: a change to the guard, the policy, or secrets names the attack inputs for
`internal/guard/attacks_test.go` there. The page says only what the guard still refuses.
The README says that merging approves the page, and that the appendix is for the build and
the review. It states the limit and the gate's error text.

**The check.** Add to `lib.ts`, next to `checkMarkdown` (`lib.ts:1797`):

```ts
export const MAX_PAGE_LINES = 40;
export const APPENDIX = "## Build appendix";
/** The non-blank lines before the appendix heading. The heading in a fenced block does not count. */
export function pageLines(text: string): number;
/** null when the page fits; else the reason, without any text of the spec. */
export function checkPage(text: string): string | null;
```

`pageLines` reads the text line by line. It tracks fenced blocks, opened by a line that
starts with three backticks or three tildes. It stops at the first line outside a fence
that equals `## Build appendix`, after trimming trailing space. It counts the non-blank
lines before it, the title line included.

`checkPage` returns one of these reasons:

- `the decision page has 52 lines; the limit is 40. Move the design and the tests under "## Build appendix"`
- `the spec has no "## Build appendix" heading and has 310 lines; the limit for the page is 40. Put a decision page first, and the design and the tests under "## Build appendix"`

Both texts hold numbers only, never a line of the spec.

**Where it runs.** In `spec.gate.ts`:

- `ended`, first run: call `checkPage(spec)` after the empty check (`spec.gate.ts:256`), and
  before the slices are read. Throw `refused: out/spec.md: <reason>. Fix <dir>/out/spec.md
  and retry the item`. This is the form of the existing refusals (`spec.gate.ts:292`).
- `revise`: pass `validate` to `reviseDocument` (`spec.gate.ts:320`). It calls `checkPage`
  and throws `refused: <reason>`. `reviseDocument` already posts `failed` on a refusal
  (`lib.ts:2091`). A revision of an old spec with no page is refused until the run adds a page.

**The skill.** `contrib/dev-cue/skills/spec-draft/SKILL.md`: in step 5, name the format,
the page limit, and the rule "the page holds decisions, the appendix holds detail". In
"Rules for the spec", add: "Count the lines of the page before you report done. The gate
refuses a page over 40 non-blank lines." In "A revision", say the revised spec keeps the
format. The skill text at the end of step 6 stays: the PR summary is separate.

**The build skill.** `contrib/dev-cue/skills/build/SKILL.md:74`: say that the spec's
"Tests" and "Design" sections are in the appendix, and that "Not in scope" is on the page.
The build run already gets the whole file as `files.spec` (`build.gate.ts:432`).

**Other documents.** `contrib/dev-cue/README.md` (the `spec-draft` row, line 16, and the
checks list near line 148): add the page limit. `docs/design.md` line 1649: add "a decision
page, then a build appendix" to the `spec-draft` row. No other change to `docs/design.md`.

### Security

No change. The check reads `out/spec.md`, which the gate already reads and cleans. The
error text holds counts, so a spec cannot put its text into a log or a PR comment through
it. No attack input for `internal/guard/attacks_test.go`: the guard, the policy, and the
secrets do not change.

### Tests

`contrib/dev-cue/lib.test.ts`, a test for `pageLines` and `checkPage`:

- A spec with a 10-line page and a long appendix passes.
- A page of exactly 40 non-blank lines passes. A page of 41 is refused.
- Blank lines do not count.
- A `## Build appendix` line inside a fenced block (backticks and tildes) does not end the
  page.
- A spec with no appendix heading and 41 lines is refused with the "no heading" reason.
  A 5-line spec with no heading passes (the existing tests write such specs).
- The reason holds the counts and no text of the spec.

`contrib/dev-cue/spec.test.ts`:

- `ended` refuses a spec with a 45-line page: it throws `/decision page has 45 lines/`,
  and the branch `cue/cue-1-spec` does not exist.
- `ended` accepts a spec with a short page and a long appendix.
- A revision with an over-long page posts `failed` and pushes nothing (follow the test at
  `spec.test.ts:530`).
- The existing tests keep passing: their specs are under 40 lines.

`contrib/dev-cue/skills.test.ts`, with the `flat()` helper (`skills.test.ts:49`): the
spec-draft skill names `## Build appendix` and the 40-line limit. `docs/specs/README.md`
holds the same two strings.
