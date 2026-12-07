SCORES: TUI-A 5, TUI-B 6, TUI-C 7, CLI-A 5, CLI-B 7
SCORE: 7

PICK: TUI C, with A's totals line and one cost-a-day sparkline as its header. CLI B as the default, with A's `--by item|job|day` pivot in place of the `runs`/`items` subcommands.
Why: C is the only layout that still holds at 80x24 and at 16 rows (one table plus a docked detail), and its tab pivot matches the Job screen's tabs. B is the only CLI that fits 80 columns and leads with the answer. A's run table needs 110 columns and still drops the status.

FINDINGS:
1. high, TUI-C 110/80: each per-row sparkline uses its own maximum, so board-groom ($3.57) draws █ as tall as board-build ($22.10). The rows cannot be compared. The sparklines are also 26–27 cells long, not 30 days, and the length differs between 110 and 80. Fix: give every row one shared scale and one cell per day, and blank a day with no runs:
   `  board-build   ▄▇▆▃▁ ▄█ ▇▄▃▁▃▆▇▄▃▁▄▅█▇▅▃▆▅▃▄`
   `  board-groom   ▁▁▁▁▁ ▁▁ ▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁`
   If a flat ▁ row looks useless, drop the column and keep the share bar.

2. high, TUI-A, CLI-B, TUI-C: the SHARE bars are scaled to the largest job, so build (54% of the cost) fills the whole bar. Fix: scale each bar to the total, and print the percentage so the bar is not the only signal:
   `board-build   $22.10  54% █████████████▏          `
   `board-groom    $3.57   9% ██▏                     `

3. high, TUI-A run table and CLI-A: the run rows have no status and no kind, so failed runs and attach runs look like normal runs. This breaks the round-4 rule of a glyph column after ▌ (`▌? r29uw`). Fix: add the glyph column and drop CACHE R and TURNS from the TUI row, because they belong in the docked detail block:
   `▌✗ s4k2m  board-build  card:0019  1d ago   2m04s  $0.00  38.0k  0.4k  3`

4. med, CLI-A (119 columns, JSON line 236) and CLI-B (rows 83–85 columns): both wrap in an 80-column terminal. The headers also mix three styles: CACHE_W, "CACHE W" and START-UP. Fix: make the default table fit 80 columns, put the wide columns behind `--wide`, and use one header style (spaces, as in the TUI). Keep the full field set in `--json`/`--csv`.

5. med, all mockups: the number and date formats are inconsistent.
   - Durations: "54s" and "1m" have different precision, and "1m" hides up to 59 s. Fix: use `1m04s` and right-align it.
   - Dates: "16 Oct" in the TUI and "Nov 03" or "Oct 16" in the CLI. Fix: use `16 Oct` everywhere, and ISO in JSON only.
   - Column names: "TRIES" and "REF" stand for attempts and refusals, and "START" at 80 columns loses its meaning. Fix: use the brief's words, and narrow a numeric column rather than cut its header.
   - Sorting: the "most expensive items" in CLI-B and the Cards tab are not sorted by cost ($0.71, $1.12, $0.94). Fix: sort them by cost, highest first.

6. med, TUI-B Overview and TUI-A at heights 16 and 24:
   - B: the block chart takes 9 rows and the four sparklines take 4 more. At 16 rows nothing fits, and at 110x32 twelve rows stay blank. The RUNS and START-UP sparklines are the same string, because the start-up is a fixed cost per run, so one of them adds no information.
   - A: at 80x24 the run list gets 4 rows, and at 16 rows it gets none.
   Fix: show the start-up as a share in the header only (`start-up 34% of the cost`). Let the table take all the remaining rows, and collapse the docked detail block to 1 line when the height is under 20.

Low (not counted): the B-cards detail chain (`groom $0.01 ✓ · build $0.37 ✓ · … → reply $0.27 · review ready`) wraps at 64 columns. Show it as a small aligned list, one job a line:
   `  groom   $0.01  ✓`
   `  build   $0.37  ✓`
   `  review  $0.44  ○  2 runs`
At 50 columns: C should keep JOB, COST and SHARE only, and A and B do not degrade cleanly.
