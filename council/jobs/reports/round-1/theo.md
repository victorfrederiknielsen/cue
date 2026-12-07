SCORE: 6

The new grid has the right order (glyph, WHEN, JOB, WHAT, STATUS, TOOK, COST), and WHEN right-aligned reads well: `11s ago` over `43s ago`, aligned on `ago`. But:

1. **The rows are one column too wide.** In 02-runs at 110 columns, the header ends in `CO…` and every cost is cut to `$0.…`. The row helper adds one column for the selection bar that the width sum does not count. At 80×24 (04) the same happens. A cost that you can't read is worse than no cost column.
2. **WHAT truncates late.** At 80×24 the WHAT column is 33 wide, and `Show the move count on the car…` is cut while TOOK and COST still have their full width. That is the right trade (WHAT keeps at least 24), but it will look better once the cut cost frees its column.
3. **The dock's meta line is long** (`run a3zcc · qa-long · attach · started 22:48 · took 7s`). It is all useful, and it fits at 80 columns. Keep it, but drop `qa-long` on the Job screen, where the job is already the title of the screen.
4. The tab line ` [Jobs]   Runs · 1 running ` has a stray trailing space and a two-space indent that is one more than the rest of the screen's left edge. Line it up with the column header.
