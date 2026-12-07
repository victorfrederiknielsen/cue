---
size: medium
stages: ux
rounds: 2
---

# Plan for CUE-16: Group jobs into a lifecycle

## Why this size
- **journey**: a lifecycle adds a path across several commands and screens. These are `cue jobs`, the TUI graph, and whole-lifecycle pause, resume, and install.
- **reach** does not apply: a lifecycle shares `vars` and setup. Each job keeps its own policy and guard. The spec must state this rule, and the reviewer can add a reach stage if the plan changes it.
- **state** does not apply: a lifecycle is additive, and job files without one keep working. The spec checks this.
- **product** does not apply: the task names its users and its scope.
- The open questions (where to declare, derive or declare handovers) are design choices. The UX stage settles what the user sees. The spec settles the rest from the code.

## ux
- Personas: ux-designer, operator, maintainer
- Focus:
  - How does a person read the flow, its order, and where an item waits, in `cue jobs` and the TUI?
  - Which commands act on a whole lifecycle, and what does each print?
  - How does a person declare a lifecycle, and what must the declaration hold to draw the graph?
  - What does a person see when a job overrides a shared value?
  - Does a job that is outside any lifecycle look the same as today?
- Scores:
  - flow-legibility: a person sees the stages, their order, and the waiting items. 10: one screen at 80x24 shows all of it with no docs.
  - group-control: a person controls a lifecycle as one unit. 10: pause, resume, and install each take one command, and the output lists every job touched.
  - override-clarity: a person sees which value a job uses and where it comes from. 10: the output names the source of each shared or overridden value.
  - graph-readiness: the declaration holds enough to draw the graph later. 10: stages, handovers, and gates all come from the declaration, with no guessing.
  - no-regression: a job without a lifecycle behaves as before. 10: the output of `cue jobs` for such a job does not change.

## spec
The spec covers:
- where a lifecycle is declared, with CUE-15 in view;
- whether cue derives the handovers or the lifecycle declares them;
- the merge rule for shared and overridden `vars`, secrets, `cwd`, and policy, and the rule that policy never widens by sharing;
- the commands that act on a lifecycle;
- the data that the graph needs, with the graph itself left to a later task.

Split the work into slices: (1) declare a lifecycle and share its values; (2) show it in `cue jobs`; (3) commands for the whole lifecycle; (4) the TUI graph, as a later task.
