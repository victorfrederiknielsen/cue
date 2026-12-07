SCORE: 7.5

The width fix holds: at 110 (12-runs) and 80 (14-runs), COST is whole (`$0.12`) and the header ends in `COST`. WHEN, TOOK and COST are right-aligned and line up.

Three things:
1. **At 160 wide, WHAT is a desert.** In 15-runs-160x44, `attach · QA deploy-11: 0015` is followed by 85 spaces before `running`. The eye loses the row between title and status. Cap WHAT at 72 columns, the length of a long title, and let the spare width stay at the right edge. The Message tab does the same at 100.
2. **The key bar wraps at 80.** In 14-runs and 02-jobs, the key bar takes two lines (`[⏎] open [R] retry [a] attach` / `tab jobs / filter i inbox …`), which costs a list row on a 24-line screen. `i inbox` is on the header's right already (`◆ 5 in inbox  i`). Drop it from these two key bars, and both fit on one line at 80.
3. The tab line still ends with two spaces when no filter is set (`[Runs · 2 running]  `). Small, but it shows in a selection copy.
