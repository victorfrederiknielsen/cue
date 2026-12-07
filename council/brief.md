# cue design council: brief

cue is a local daemon that starts agent skills (Claude Code) when a trigger fires. Its TUI
is where one developer watches jobs, answers questions that runs ask, and fixes what is stuck.
The main job of the TUI: **show what needs me, and let me act on it in one or two keys.**

Concepts the screens use:
- **job**: a YAML file. A trigger (every 10m, cron, manual) runs a **gate**, which reports
  work **items**. cue starts a **run** of the skill for the ready items.
- **item** states: ready, in_flight, started, waiting (asked a question), unsure, stuck
  (used up its tries), done, gone, dismissed.
- **job** state: active, paused (your pause), a **hold** (automatic stop: harness, budget,
  failures), a **condition** (invalid, failing, cwd).
- **inbox**: everything that needs the user (waiting questions, stuck and unsure items,
  invalid jobs, harness problems).
- **mode·N↗**: the permission mode and the number of egress rules (outbound commands).
- **guard decisions**: allow/deny of each tool call in a run.

## What the council values (from the user)

1. No unnecessary information on screen.
2. Progressive disclosure: details appear when you select or open something.
3. Few, clear actions visible.
4. Readable, aligned information (columns, truncation, scanning).
5. Colour and iconography used well and consistently.

## The council

- **Mara, information architect.** Hunts noise and redundancy. Asks of every element:
  does the user need this now, here? Wants one primary action per state, everything else
  one level deeper.
- **Theo, terminal typographer.** Grids, column widths, alignment, truncation, wrapping,
  narrow terminals (80x24), what the eye scans first, ID noise.
- **Ines, colour and iconography.** A small semantic palette, glyphs that mean one thing
  everywhere, colour never the only signal, contrast of dim text and the selection bar,
  what deserves to be bold.

## Material

- Screens: `council/shots/round-<N>/NN-name.txt` (plain, exact alignment) and
  `NN-name.tags.txt` (same text, styled runs written as `{amber,bold:text}`). Colours:
  dim=#808080, green=#87d787, amber=#d7af5f, red=#d78787, blue=#87afd7, violet=#af87d7,
  selbg=#303030 background of the selected row. Shots are in flow order; `council/flows.txt`
  lists the keys pressed between them.
- Code: `internal/tui/view.go` (rendering), `internal/tui/tui.go` (keys, actions, styles).
- You can drive the app yourself: write a script in the `council/flows.txt` format to
  `/tmp/cue-council-<yourname>.txt` and run, from the repository root:

      CUE_HOME=/tmp/cue-council/s CUE_CONFIG=/tmp/cue-council/c \
      CUE_DRIVE_SCRIPT=/tmp/cue-council-<yourname>.txt CUE_DRIVE_OUT=/tmp/cue-council-<yourname> \
      go test ./internal/tui -run TestDrive -count=1

  Use only navigation keys (j k up down enter esc tab i / ? and opening then esc-ing a form,
  plus "size W H", "idle"). Do not press n c p u P U h R x d D e g ctrl+s: two other
  reviewers share this daemon.

## What to return

Plain text, at most 600 words:

1. `SCORE: <1-10>` for the TUI as it stands, against the five values above, and one line why.
2. From round 2 on: one line per change from the last round: kept, or what is still wrong.
3. `FINDINGS:` at most 6, most important first. Each: severity (high/med/low), the shot
   or screen, what is wrong in one sentence, and a concrete fix. An ASCII mockup of a row
   or a block is welcome when it makes the fix exact.

Judge only what a user sees and does. Do not edit files.
