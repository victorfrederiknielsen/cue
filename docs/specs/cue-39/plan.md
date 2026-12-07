---
size: medium
stages: ux
rounds: 1
---

# Plan for CUE-39: A board of tasks and what waits for you

## Why this size
- journey: the board adds one view across the TUI and the CLI, and the "waits for you" actions run across several jobs.
- state does not apply as a council reason: the shared key reads existing item data, and the spec can add an optional lifecycle field that old files do not need.
- reach does not apply: the gate checks already carry PR state, so the design can avoid a GitHub call from the daemon. The spec must state this.
- product does not apply: the task names the user, the scope, and the success test (the user stops asking the assistant for the board).

## ux
- Personas: ux-designer, user, operator, maintainer
- Focus:
  - Is the board a new tab or the Jobs tab grouped another way, within the one-meaning-per-key, glyph, and colour rules?
  - What does a row show at 80x24, and how does the "waits for you" section sort and name its one action?
  - How do `cue board` and `cue show lifecycle:x` differ, and what does each print when the board is empty or a lifecycle has no shared key?
  - When does a done row leave the board, and how does the user see it again?
- Scores:
  - glanceable: the user answers "what is stuck or waiting?" in one look. 10: no key press and no scroll at 80x24.
  - one-action: each "waits for you" entry shows the one step that moves it on. 10: the user takes it without leaving the board.
  - consistency: the board reuses the existing keys, glyphs, and colours. 10: no new meaning for an old symbol.
  - parity: the TUI and the CLI show the same facts. 10: `cue board --json` and the TUI match field for field.

## spec
The spec must cover:
- How a lifecycle states the shared key (an optional field in the lifecycle file, read from item data) and how old lifecycle files and old daemons behave.
- Where PR state comes from: the gate checks, with no new network call from the daemon.
- The API (`GET /board` or similar), the TUI view, `cue board`, and `--json`.
- The rule for how long a done row stays.

Split into two slices: (1) the shared key, the API, and `cue board`; (2) the TUI view.
