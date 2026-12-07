---
size: medium
stages: engineering
rounds: 1
---

# Plan for CUE-44: Show a lifecycle as a graph

## Why this size
One reason applies: **state**. The lifecycle file has `then` and `approve` today, but it cannot state the loops (review to revision, CI to fix) or what passes on an edge. A new field changes the file format, and the version rule (`docs/design.md`, "Lifecycles") makes an older daemon refuse the file. The council must choose the format and the upgrade path.
No other reason applies. Nothing changes what a run can reach. No platform is new. The graph is one view in two places, the TUI and `cue show`, so it is not a journey. The task and the TUI rules answer the product questions.

## engineering
- Personas: go-engineer, maintainer, ux-designer (for the line-width and glyph rules of the TUI)
- Focus:
  - Where do the edges come from: new fields in `stages`, or declarations in the gates? Which choice keeps the graph from drifting from the jobs?
  - How does the file stay valid for an older daemon? Does it need version 3, or can the fields stay optional in version 1 and 2?
  - How does a loop edge fit rule 4 ("a `then` target comes later"), which rules out a cycle?
  - Which data does the daemon serve for the count at each node, and does it reuse `GET /lifecycles`?
  - How does one renderer serve the TUI and `cue show lifecycle:x` within 80 columns?
- Scores:
  - no-drift: the graph is built from the same data that the jobs use. 10: a changed job or gate changes the graph with no second edit.
  - upgrade: an installed lifecycle and an older daemon keep working. 10: no step at upgrade, and a clear message on a downgrade.
  - fits-80: no graph line is wider than 80 columns, and each glyph and colour has one meaning. 10: the dev-cue lifecycle fits with no wrap.
  - one-renderer: the TUI and the CLI share one code path. 10: a test compares both outputs.

## spec
The spec covers:
- the file format for edges: what passes, who acts, and the loops;
- the validation rules for the new fields, with the failures that each gives;
- the API change for the item counts at each node;
- the vertical-flow renderer, with the same output in the TUI and in `cue show lifecycle:x`;
- tests, including a golden output for the `dev-cue` lifecycle.

Leave the board of CUE-39 and the image of CUE-21 out of scope. Name them as follow-ups. Split the work into two slices: (1) format, validation, and `cue show`; (2) the TUI view with live counts.
