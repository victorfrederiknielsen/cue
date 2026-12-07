# Round 0: alternatives for the stats page and the stats CLI

The numbers are invented; the shape is what is up for review. All TUI pages open with `s`
from any screen, and `esc` goes back. The Run screen (session, guard decisions) already
exists; a run row opens it with ⏎.

## TUI

- **A. One page** (`tui-A-110x32.txt`, `tui-A-80x24.txt`). Totals line, a sparkline of the
  cost a day, the start-up share, a job table with a share bar, then a scrollable run list
  with a docked detail block. Everything on one screen; no tabs.
- **B. Tabs** (`tui-B-110x32.txt`, `tui-B-80x24.txt`, `tui-B-cards-110x32.txt`). Overview /
  Jobs / Cards / Runs, like the Job screen's tabs. Overview has a block chart of the cost a
  day and sparklines for runs, failed runs, refusals and start-up. Cards is the per-item
  roll-up with a docked detail block that lists the card's runs by job.
- **C. Pivot and drill down** (`tui-C-110x32.txt`, `tui-C-80x24.txt`,
  `tui-C-drill-card-110x32.txt`). One table; `tab` changes what a row is (job → card → day →
  run). ⏎ drills down: a job opens its cards, a card opens its runs, a run opens the Run
  screen. Each row has its own sparkline of the cost a day and a share bar.

`f` in A and B cycles the period (30 days, 7 days, all).

## CLI

- **A. Runs by default** (`cli-A.txt`). `cue stats` prints one row per run and a totals
  line. `--by item|job|day` pivots. Filters: `job:<name>`, `item:<key>`, `--since 7d`.
  `--json` prints one JSON object per row (JSONL); `--csv` prints CSV.
- **B. Summary by default** (`cli-B.txt`). `cue stats` prints the totals, a sparkline,
  the jobs with share bars and the three most expensive items. `cue stats runs` and
  `cue stats items` print the tables. Same filters and `--json`/`--csv`.
