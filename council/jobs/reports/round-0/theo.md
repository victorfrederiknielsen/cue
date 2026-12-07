SCORE: 5

The Jobs grid is tidy: four columns, left-aligned, and the TODAY cost lines up. At 80×24 (02-jobs) the dock wraps its hold reason over three lines, and that is fine. Two problems:

1. **Empty space.** At 110×32 (01-jobs), six job rows are followed by 17 blank lines and then the dock. The screen has room for a run history and shows none. At 160×44 (03-jobs) the blank block is 30 lines.
2. **The Job screen's Runs grid leads with noise.** `RUN STATUS STARTED TOOK COST SUMMARY` starts with a 5-character ID that is the least useful thing on the row, and ends with SUMMARY, the most useful, which gets whatever width is left and is cut at `gets…` in 04-job-broken-runs. In 06-job-runs at 80×24, SUMMARY is empty for both rows, and KIND appears as `reply`/`run` in a column of its own for two rows.

For the new Runs list:
- Column order by what the eye needs: glyph, WHEN (relative, right-aligned so `12s ago` and `1h ago` line up), JOB, WHAT (the item's title, taking the spare width), STATUS, TOOK, COST.
- WHEN first, because it is the sort key. Then the eye reads down a monotonic column.
- No ID column. No KIND column: a reply or an attach is a dim prefix in WHAT (`reply · QA deploy-6`). That saves 9 columns at 80×24.
- At 80×24, COST goes first, then TOOK, so WHAT keeps at least 24 columns.
- The dock holds the ID, the exact start time and the reason or summary, wrapped like the Jobs dock.
- The selection must stay on the same run when new runs arrive at the top. Otherwise a list sorted newest first moves the cursor under the user every 2 seconds while a run streams.
