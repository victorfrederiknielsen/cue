---
id: CUE-35
title: 'Specs that a person can approve in two minutes'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

Merging a spec PR approves the spec. The specs are too long for that: 36 specs have 11,579
lines, with a median of 310 and a maximum of 687. The 55 stage documents add 8,145 lines.
The user said on 2026-11-09: "jobs and specs are very large and not easy for a human to
read". The user merges many spec PRs with "just merge", so the approval is often not a
read.

What the measurements show:

- **Decisions are a small part.** In six specs, "Open questions" is 3 to 7% of the lines.
  Design and tests, which the build run needs, are 54 to 71%.

  | Spec | Lines | Problem, goal, scope | Design | Open questions |
  |---|---|---|---|---|
  | cue-4 | 686 | 67 | 381 | 46 |
  | cue-7.2 | 610 | 82 | 432 | 37 |
  | cue-16.3 | 600 | 50 | 401 | 18 |
  | cue-13.2 | 249 | 38 | 135 | 11 |

- **No summary in the document.** The format (`docs/specs/README.md`) has no summary
  section. The short summary exists only in the PR body (`contrib/dev-cue/SUMMARY.md`) and
  is not kept in the repository.
- **The spec restates the engineering document.** In CUE-6, 66% of the spec's code
  identifiers and 19% of its 6-word sequences are also in `cue-6/engineering.md`, and the
  spec repeats its headings. For CUE-4: 51% and 16%.
- **Nothing enforces the limits.** The stage guides say 1,500 words (PRD), 2,000 (UX), and
  2,500 (engineering). `cue-7/prd.md` has 3,272, `cue-4/engineering.md` 6,144,
  `cue-7/engineering.md` 6,936. The gates check only bytes (64 KB, 128 KB).
- **Ideas grow 6 to 43 times.** CUE-4: 184 words to 6,217. CUE-7.2: 126 to 5,393.

Change the format and the gates:

1. **A decision page first.** At most about 40 lines at the top of the spec: what changes
   for the user, the decisions with a suggestion each, what is out of scope, and what the
   guard still refuses. Merging the PR approves this page.
2. **A build appendix.** Design by package and the tests by file go below the page or in
   `docs/specs/<id>/build.md`. It is for the build run and the reviewer.
3. **Refer, do not restate.** For a task with an engineering stage, the spec holds the
   scope of the slice, the differences from the engineering document, and the settled
   questions, with references to its sections.
4. **Limits that hold.** The ended hooks of `council.gate.ts` and `spec.gate.ts` count
   words and refuse a document over its limit, and the decision page over its line limit.

## Open questions

- The build run reads two documents after change 3. Does it miss detail? Test with one
  task before the format changes for all.
- What happens to the 36 existing specs: leave them, or add a decision page to the open
  ones?
- Do the limits scale with the size that triage gave the task?

## Source

Audit of `docs/specs` and `contrib/dev-cue`, and the user's sessions, 2026-11-09. The
shares per section are measured; the split into "decisions" and "detail" is an estimate.
