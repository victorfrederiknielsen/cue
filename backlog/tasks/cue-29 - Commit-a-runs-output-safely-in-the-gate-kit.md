---
id: CUE-29
title: "Commit a run's output safely, in the gate kit"
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-28]
---

## Description

No dev-cue run commits or opens a PR. The run writes files, and the ended hook of the gate
checks them and commits them. This is the safe pattern for any job that writes to a
repository, and the code for it is in one job's library:

| Part of `contrib/dev-cue/lib.ts` | Lines |
|---|---|
| A run's files: `walk`, `diffTrees`, `refuse`, `commitRunTree` | about 175 |
| Output checks: secrets, remote images, Markdown code ranges, `cleanText` | about 260 |

The checks do real work. In five days the ended hook refused output 15 times: a test file
with a line that looks like a secret (5), and documents with an image from a remote host
(10). The user saw the first as an inbox item, "the ended hook failed 5 times … looks like
a secret", and had to ask what it meant.

Move the pattern into the kit as one primitive: take the tree that the run wrote, compare
it with the base, refuse what is not allowed, and commit the rest.

- The gate names the allowed paths and the size limits. The kit does the walk, the diff,
  and the checks.
- A refusal has a fixed shape: the file, the line, the rule, and what the run must change.
  A run that gets the refusal can fix it without a person.
- The tests and attack inputs of these functions move with them.
- `internal/initaudit/assets/gates/init-lib.ts` uses the same `cleanText`.

## Open questions

- A build that adds a test for the secret check must write text that looks like a secret.
  How does it pass (a marker, or secrets made at run time in the test)?
- Which checks are on by default, and can a gate turn one off?

## Source

Audit of `contrib/dev-cue`, the `gate_checks` table, and the user's sessions, 2026-11-09.
