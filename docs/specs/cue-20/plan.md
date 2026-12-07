---
size: large
stages: ux, engineering
rounds: 2
---

# Plan for CUE-20: Change settings quickly, globally and per job

## Why this size
- **reach**: the task puts `permission`, `policy`, and `gate.env` in scope. A change in the app can widen what a run can reach. The design must make that change deliberate.
- **journey**: the user changes settings at three levels (global, lifecycle, job) across several TUI screens. The app must also show where each value comes from.
- **Not state**: the app writes to the same YAML and source files as today. The task rules out an override store.
- **Not product**: the task answers who it is for and what is in scope. The only open question, how to show sources, is a UX question.
- Two reasons give size large. The `prd` stage is left out because the task already answers its questions.

## ux
- Personas: ux-designer, user, operator
- Focus:
  - How does the user reach and edit a setting at each of the three levels?
  - How does the app show where each value comes from: global, lifecycle, job, or default?
  - How does the app make a change to `permission`, `policy`, or `gate.env` deliberate?
  - How does the app show that a job comes from a `.job.ts` source or a lifecycle, and which file it edits?
  - How does the app report an invalid value or a failed write?
- Scores:
  - source-clarity: the user sees where each value comes from. 10: every value shows its level, and the user can predict which file a change edits.
  - speed: a common change is quick. 10: raising a job's daily budget takes at most 4 keypresses plus the new value.
  - deliberate-widening: a change that widens a run is hard to make by accident. 10: the app names the widening and asks for a clear confirmation.
  - write-target: the user knows which file changes. 10: the app names the file before it writes, including `.job.ts` and lifecycle sources.

## engineering
- Personas: go-engineer, security, maintainer
- Focus:
  - How does the app write a value to `config.yaml`, a lifecycle file, a job file, or a `.job.ts` source without losing comments, order, or other fields?
  - How does the app edit a `.job.ts` source or a lifecycle job safely, given that the daemon never runs source code and `job()` rejects `gate.env`?
  - Which settings can the app not edit, and what does the app do for them?
  - How does a change take effect for the next check or run with no reload, and what if two writers edit one file?
  - Which guard and policy checks does a write run before it saves, and which attack tests cover them?
- Scores:
  - fidelity: a write changes only the target value. 10: a round-trip test shows that comments, order, and other fields stay the same.
  - containment: the app adds no new way to widen a run unseen. 10: every widening write passes the same validation as `cue job` load, with tests for refusals.
  - apply-at-once: the next check or run uses the new value. 10: no reload step, and a test shows that a running job keeps a consistent view.
  - source-safety: a write to a source file cannot run or inject code. 10: the app never evaluates a source, and a hostile value cannot break out of its field.
  - testability: the write path has tests without a terminal. 10: a `TestDrive` flow and unit tests cover each level.

## spec
The spec must cover:
- the settings table: each setting, its level, its type, its limits, and whether the app can edit it;
- the write path for each target (`config.yaml`, lifecycle file, job file, `.job.ts` source);
- the confirmation flow for settings that widen a run;
- the source display and its 80x24 screens;
- the tests: write round-trips, the guard checks, and `TestDrive` flows.

Split the work into slices: (1) a write layer with the global and job levels, (2) the lifecycle level and source editing, (3) the confirmation flow for widening settings.
