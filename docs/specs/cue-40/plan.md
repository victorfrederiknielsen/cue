---
size: simple
stages: []
---

# Plan for CUE-40: Say why an item does not move

## Why this size
No reason for a council applies.

- Reach: the command only reads state. It does not change what a run can reach or do.
- State: the new gate field is optional, so old gates and job files keep working. The command adds no store schema change.
- Platform: no new platform, install path, or service manager.
- Journey: one command and one detail block show the same text. This is not a flow across screens.
- Product: the task lists the causes, the evidence, and the action. The open questions are about the code, and the spec can answer them.

## spec
The spec must cover:

- The fixed list of causes, one name each, with the evidence and the action that each one shows.
- The order in which the checks run, so that one cause wins when several apply.
- One function that builds the text. `cue why` and the TUI detail block both call it, so the text stays the same.
- The case of a job with no items: when the gate last ran, what started it, and what it returned.
- Answer to open question 2: which causes the daemon can know from its own tables (`runs`, `gate_checks`, the limits, the model limit) and which need the gate.
- Answer to open question 1: whether the gate answer gets an optional reason field for work that it sees and does not list. The field must be optional, so that old gates still work. If it is too large, split it into a second slice.
- How the CUE-3 hook failure reason and the secret read errors reach the text.
- Tests: one test for each cause, and a TUI screen capture at 80x24.

Suggested slices:

1. `cue why` and the TUI block, with the causes that the daemon knows without the gate.
2. The optional gate reason field, and the "gate does not list it" cause that uses it.
