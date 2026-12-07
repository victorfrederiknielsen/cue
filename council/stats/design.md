# Stats: the design chosen in round 0

All three designers picked TUI C (pivot and drill down) with the summary strip of A. Two
picked CLI B (summary first) with the pivot words of C; Ines picked CLI A. The CLI follows
the majority, and keeps A's pipe-friendly tables behind `--by`.

## Words

- **item** everywhere: pivot `item`, flag `--by item`, filter `item:<key>`, column KEY.
  A card is an item whose key is `card:0002`.
- **start-up**: the cache write of a run's first API call, before any work.
- **refused**: guard decisions that denied a tool call. In a detail line, the red word
  `denied` and the call; no glyph.
- **retries**: attempts that cue charged to the item.

## TUI: the Stats page (`s`)

```
 Stats  by [job] item day run                                        last 30 days
 $41.27 in 212 runs · 9 failed · 38 refused · start-up 34% of the cost
 cost a day  ▁▃·▃▅▅▂▁·▃▇█▆▄▂▁▃▄▅▃▂▁▄▄▆▅▄▃▅▄  max $3.40 · 16 Oct

   JOB            RUNS  FAILED    COST  PER RUN  START-UP  REFUSED  COST A DAY
▌● board-build      71       5  $22.10    $0.31       38%       21  ▄▇▆▃▁·▄█·▇▄▃▁▃▆▇▄▃▁▄▅█▇▅▃▆▅▃▄
```

- The strip (two lines) is scoped to the current drill and period. `·` (dim) marks a day
  without cost. One cell per day; the scale is shared by every row's sparkline.
- `tab` changes what a row is: job → item → day → run. `⏎` drills down: a job opens its
  items, an item opens its runs, a day opens its runs, a run opens the Run screen.
  `esc` goes back up the drill path. `f` cycles the period: 7 days, 30 days, 90 days, all.
- Rows keep the default foreground; only the glyph carries state. Job rows: the job's
  glyph. Item rows: the live item glyph (`? ~ ! ○ ✓`). Run rows: the run glyph. Headers,
  axes, `·` and the "↓ N more" line are dim. Bold: the total, the active pivot, the detail
  title, the first key.
- Detail block of a job: its share of all cost, and a two-glyph bar of start-up (█) against
  the rest (▓) with the percentages in words.
- Detail block of an item: when drilled from a job, the row counts only that job; the
  detail lists the whole item, one job a line, with run glyphs and cost.
- Detail block of a run: cache read, turns, tool calls, start-up, and its refused calls
  (`denied` in red, then the call).
- Durations as `1m04s`, dates as `16 Oct`, money as `$0.31`, tokens as `38.0k`/`8.1M`.
- Items sort by cost, highest first. Jobs by cost. Days newest first. Runs newest first.
- Short heights: the table keeps its rows; the detail block gives way first.

## CLI: `cue stats`

```
$ cue stats
last 30 days · $41.27 in 212 runs · $1.38 a day · 9 failed · 38 refused
cost a day  ▁▃·▃▅▅▂▁·▃▇█▆▄▂▁▃▄▅▃▂▁▄▄▆▅▄▃▅▄  max $3.40 · 16 Oct
start-up    34% of the cost: 8.1M tokens written to the cache before any work

JOB            RUNS  FAILED     COST  PER RUN  START-UP  REFUSED  SHARE
board-build      71       5   $22.10    $0.31       38%       21  54% ██████████▊

ITEM       TITLE                                COST  RUNS  TO DONE
card:0001  Board TUI lists the columns and …   $1.12     7      26m

--by run|item|job|day · --json · --csv
```

- Fits 80 columns. `--by run|item|job|day` prints that table alone (all rows). `--wide`
  adds the columns that do not fit 80 (cache read, turns, tool calls).
- Filters: `job:<name>`, `item:<key>`, `--since 7d` (default 30d; `all`).
- `--json` prints one object per row (JSONL) of the chosen table (runs by default);
  `--csv` the same as CSV with a header. Both carry every field, ISO times, no colour.

## Data

- The daemon stores token use per run in `run_usage` when a run ends, read from
  events.jsonl, or for an attach from the session transcript. At start it backfills the
  runs that have none. `GET /stats` builds the report; the CLI and the TUI both use it.
- A reply resumes a session: its result event reports the cost of the whole session, so
  cue prices a reply from its own token use.
