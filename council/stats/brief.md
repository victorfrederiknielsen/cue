# cue design council: stats

cue is a local daemon that starts agent skills (Claude Code) when a trigger fires. Its TUI
is where one developer watches jobs, answers questions that runs ask, and fixes what is stuck.
This round of work adds **stats**: a `cue stats` command and a Stats page in the TUI.

## What stats are for

The user runs cue jobs and tests them on real work, and wants to analyse those runs:

- **What does it cost, and where does the money go?** Per job, per work item (a card on a
  kanban board), per run, and over time (trends, a bad day, a job that got more expensive).
- **Where is the waste?** Every run writes 30–50k tokens to the prompt cache before it does
  any work (the **start-up** overhead), and replies with only 4–6k output tokens. Runs that
  fail, retries (attempts) and guard refusals (tool calls the guard denied) are waste too.
- **Drill down.** From a total to a job, to an item, to one run, and from there to the
  existing Run screen (session, guard decisions).

Real numbers: a groom run costs about $0.01, a build run $0.20–0.37, a review run
$0.15–0.27. A card passes groom → build → review, each a separate job with its own item and
runs; the runs share the card's **key** (`card:0002`).

Concepts the stats use:
- **run** kinds: run (a normal run), reply (the run resumed with your answer), attach (you
  opened the session yourself). Status: done, failed, canceled.
- **tokens** per run: cache write (start-up and new context), cache read, output; turns
  (API calls) and tool calls. **start-up** is the cache write of the first API call.
- **refusals**: guard decisions that denied a tool call.
- **item roll-up**: per key: runs, attempts, cost, time from the first check to done, refusals.

## What the council values (from the user)

1. No unnecessary information on screen.
2. Progressive disclosure: details appear when you select or open something.
3. Few, clear actions visible.
4. Readable, aligned information (columns, truncation, scanning).
5. Colour and iconography used well and consistently.

**Graphs are welcome** where a terminal draws them well: sparklines (▁▂▃▄▅▆▇█), horizontal
bars with eighth blocks (▏▎▍▌▋▊▉█), braille or block charts. A graph must earn its place: it
shows a trend or a share that a number alone does not.

The TUI conventions from the last council stay: a glyph plus one-meaning colours (amber waits
for you, red is broken, violet is unsure, blue is working, green is active, dim is settled);
colour is never the only signal; only keys that do something appear in the key bar, the
first one bold; a docked detail block of the selection at the bottom; relative times
("2h ago"); NO_COLOR keeps every meaning. Charts therefore cannot colour each job
differently: a job colour would clash with the state colours.

## The council

- **Mara, information architect.** Hunts noise and redundancy. Asks of every element:
  does the user need this now, here? Wants one primary action per state, everything else
  one level deeper.
- **Theo, terminal typographer.** Grids, column widths, alignment, truncation, wrapping,
  narrow terminals (50/64/80/110 columns, heights 16/24/32), what the eye scans first, ID noise,
  number formatting (units, decimals, right alignment).
- **Ines, colour and iconography.** A small semantic palette, glyphs that mean one thing
  everywhere, colour never the only signal, contrast of dim text and the selection bar,
  what deserves to be bold, how charts read with NO_COLOR and on a light terminal.

## Material

- Round 0: ASCII mockups in `council/stats/mockups/` (TUI alternatives A, B, C at 110x32
  and 80x24; CLI alternatives A and B).
- Rounds 1–3: screens in `council/stats/shots/round-<N>/NN-name.txt` (plain, exact
  alignment) and `NN-name.tags.txt` (same text, styled runs written as `{amber,bold:text}`).
  Colours: dim=#808080, green=#87d787, amber=#d7af5f, red=#d78787, blue=#87afd7,
  violet=#af87d7, selbg=#303030 background of the selected row. `council/stats/flows.txt`
  lists the keys pressed between them. CLI output is in `council/stats/shots/round-<N>/cli-*.txt`.
- Code: `internal/tui/stats.go` (the Stats page), `internal/tui/view.go`, `internal/tui/tui.go`,
  `internal/cli/stats.go`, `internal/stats/`.
- You can drive the app yourself against the sample daemon (it must be running; the
  orchestrator starts it). Write a script in the flows.txt format to
  `/tmp/cue-council-<yourname>.txt` and run, from the repository root:

      CUE_HOME=/tmp/cue-stats-sample/s CUE_CONFIG=/tmp/cue-stats-sample/c \
      CUE_DRIVE_SCRIPT=/tmp/cue-council-<yourname>.txt CUE_DRIVE_OUT=/tmp/cue-council-<yourname> \
      go test ./internal/tui -run TestDrive -count=1

  And the CLI: `CUE_HOME=/tmp/cue-stats-sample/s CUE_CONFIG=/tmp/cue-stats-sample/c go run ./cmd/cue stats …`.
  Use only navigation keys (j k up down enter esc tab s i / ? and "size W H", "idle").
  Do not press n c p u P U h R x d D e g T a ctrl+s.

## What to return

Plain text, at most 600 words:

1. `SCORE: <1-10>` for the stats as they stand, against the five values above, and one line why.
2. From round 2 on: one line per change from the last round: kept, or what is still wrong.
3. `FINDINGS:` at most 6, most important first. Each: severity (high/med/low), the shot
   or screen, what is wrong in one sentence, and a concrete fix. An ASCII mockup of a row
   or a block is welcome when it makes the fix exact.

Judge only what a user sees and does. Do not edit files.
