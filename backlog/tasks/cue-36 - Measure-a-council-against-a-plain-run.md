---
id: CUE-36
title: 'Measure a council against a plain run'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

The council jobs cost the most for each run, and nobody has measured what they add.

| Job | Runs | Cost | Average per run |
|---|---|---|---|
| council-engineering | 17 | $102 | $6.00 (max $11.30) |
| council-ux | 5 | $20 | $4.02 |
| council-prd | 3 | $14 | $4.82 |
| build, for comparison | 101 | $135 | $1.34 |
| spec-draft, for comparison | 39 | $34 | $0.88 |

The councils are 40% of the total cost of $345 with 25 of 327 runs. In
`council-engineering`, the subagents use more tokens than the main thread (76 million
input tokens against 66 million; 142 Agent calls in 17 runs). The council runs also poll:
`wc -w doc.md` 26 times and `ls out/council` 22 times. Their documents are the longest
(engineering: 328 lines median, 576 at most), and the spec then restates them (CUE-35).

On 2026-11-06 the user asked: "Can you summarize our councils and reason if they've
significantly improved what a simple query would've done", and for councils that are "more
strict about iterations and when to summon them". The comparison was planned and never
run.

Run the comparison, then act on it:

- Take 3 finished tasks with an engineering stage. Write the engineering document again
  with one plain run on the same model and input.
- Compare cost, length, and quality. For quality, list the decisions and risks that the
  council found and the plain run missed, and the reverse. A person judges the list.
- From the result, set the rule for triage: which tasks get a council, how many personas,
  and how many rounds.

## Open questions

- Is one comparison per stage (PRD, UX, engineering) needed, or only engineering, which
  has 75% of the council cost?
- Can a cheaper model run the personas, with the stronger model only as editor?

## Source

The `runs` and `run_usage` tables, analysis of 228 run transcripts, and the user's
sessions, 2026-11-04 to 2026-11-09.
