SCORE: 7. The drill path from total to job to item to run to the Run screen works, ⏎ is the one clear primary action, and the strip answers the cost question. But `tab` inside a drill, and the strip under a filter, both show numbers for a different set of rows than the ones you are looking at.

ROUND-0 FINDINGS:
1. Strip above the table: kept. It is still wrong in two places. Under `/` (15) the strip shows all-jobs totals above 5 filtered rows. At 64 and 50 columns (22, 24) the truncation cuts off the start-up share, which is the waste number.
2. Job-only rows with the whole item in the detail: half kept. Rows count only the drilled job (03: 2 runs, $0.60), but the detail's first line mixes scopes. 04 says `done in 10m24s` for sample:0147 (build only), while 09 shows the same item as `? open`.
3. "item" everywhere: kept in the TUI and CLI words. JSON breaks the rule: it says `"status":"waiting"` where the TUI says `question` (cli-7).
4. SHARE bar dropped from rows: kept. But by-day (10, 20) adds an unlabelled bar column that repeats COST and the strip's sparkline.
5. Run row trimmed, tokens in the detail: kept. The run detail is good: it shows only what the row does not.
6. CLI summary first, sorted, `--by`: kept.

FINDINGS:

1. high, 05, 06, 11 (`[tab] by job` inside a drill): `tab` still offers every pivot inside a drill. In `board-build › sample:0147` it would show "by job" (one row) or "by day" (one row), so two navigation axes compete and most of what `tab` reaches is a one-row table. Fix: inside a drill, offer only the pivots below the scope, and hide `tab` when only one is left:
   ```
    Stats  board-build › item  day  run            last 30 days      (job scope: tab = item/day/run)
    Stats  board-build › sample:0147 › runs         last 30 days      (item scope: no tab)
   ```
   Drop the `by job [item] day run` bar once a scope is set; the breadcrumb is the header.

2. high, 01, 02, 17 (job detail): the job detail repeats the row. `$0.27 a run` is PER RUN and `start-up 49%` is START-UP. Nothing on the page says where board-build's 78 refusals come from, and the round-0 mockup's "most refused" line is gone. Fix:
   ```
    board-build
    58% of all cost · 10 failed cost $1.84 · 1m55s a run
      ██████████▓▓▓▓▓▓▓▓▓▓  start-up 49% · the rest 51%
      most refused  Bash git commit (31) · Bash curl (22) · Bash rm -rf (9)
   ```

3. med, 03, 04, 18 (item detail in a job scope): the first line uses the job's numbers, and the lines below it use the whole item's, with no label. Fix: label both scopes.
   ```
    Filter cards by label
    sample:0147 · in board-build: done in 10m24s, 1 retry · whole item: ? question
      board-groom   $0.01  ✓
      board-build   $0.60  ✗ ✓
      board-review  $0.38  ✓
   ```

4. med, 15 (filtered): the strip and the "↓ N more" count ignore the filter, so `$26.79 in 148 runs` sits above 5 rows. Fix: compute the strip from the filtered rows and mark it with the filter, for example `sample:0129 · $0.93 in 5 runs · 1 failed · 4 refused`. If that is too costly, hide the strip while a filter is on.

5. med, 22, 24, 25 (narrow): the strip's least important words survive and the most important ones are cut (`· s…`). At 50 columns the job detail drops the share line and keeps only the bar. Fix: order the strip by need and shorten it before you truncate:
   ```
    $26.79 · 148 runs · start-up 52% · 10 failed       (64 cols)
    $26.79 · start-up 52% · 10 failed                  (50 cols)
   ```

6. low, 10, 20 (by day) and the key bar: the bar column has no header and repeats COST. The day detail lists jobs unsorted ($1.03 before $1.27). The key bar shows three bracketed actions (`[⏎] [tab] [f]`), but only ⏎ acts on the selection. Fix: drop the day bar, or head it `COST` and drop the number. Sort the day's jobs by cost. Move `f` to the navigation group as `f period`, so only `[⏎]` and `[tab]` remain as actions.

Also noticed, outside stats: the Run screen (07), where the drill ends, shows an empty `ITEM STATUS TITLE SOURCE` header with no rows. Hide a table that has no rows.
