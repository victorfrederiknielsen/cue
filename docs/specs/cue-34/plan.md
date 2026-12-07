---
size: simple
stages: []
---

# Plan for CUE-34: A one-screen card for each job

## Why this size
- reach: no. The card only reads and shows data. It does not change what a run can read, write, or call.
- state: no. The new declarations are typed data in the kit, not stored state. No store schema, protocol, or job file changes, so old jobs still work.
- platform: no. No new platform, install path, or service manager.
- journey: no. The card is one view of one object. The CLI and the TUI show the same text.
- product: no. The task names the audience (a person who must understand a job) and the success test (answer "what does this job do, and when does an item pass?" from one place). The two open questions are design choices that the spec can settle.

## spec
The spec must cover:

- The source of each card part: the job file, a typed declaration in the gate, or the author's text. Give a table with one row for each part (items, run, pass, limits, hand-over).
- The type of the gate declarations (item kinds, what starts each kind, what the ended hook refuses) and a check that fails when the declaration and the code disagree.
- One card renderer shared by `cue show job:x`, `cue job render`, and the TUI Jobs tab, so the three outputs cannot differ.
- The 24-line rule: one screen for every job, with the detail behind a key, and what happens when a job has more parts than fit.
- A fallback for a job whose gate has no declarations yet.
- Tests: a golden card for `build`, and a 80x24 TUI capture.

Do not split the work. One slice is enough: declarations, renderer, and the three views depend on each other. If the spec finds that the migration of all gates is large, it may move the other gates to a later task.
