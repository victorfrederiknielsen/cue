SCORE: 8. The type system is now consistent across all four widths: whole parts drop with a `+N` marker, counts use one notation, dates line up, and day rows carry a ✗. What remains is small: the TITLE column at 64 columns, a mixed glyph chain, and one state no shot shows.

ROUND-2 FINDINGS:
1. Attach rows mixed `$0.00` with `—`: resolved. A recorded zero now prints `$0.00  0  0`, and a run with no record prints `n/a` (help legend: "n/a no record"). I accept that rule. No shot and no CLI file contains an `n/a` row, so I cannot check how it aligns (finding 1).
2. CLI time column and breadcrumb date: kept. The CLI prints ` 4 Nov 19:16` and `31 Oct 08:04`, so the times line up. The breadcrumb reads `Stats  Wed 4 Nov › runs`.
3. A dropped part left no trace: kept for lists (`· +3`, `· +5`, `· +1` in 10, 20 and 25). Run details still drop parts silently (finding 4).
4. Two count notations: kept. `refused most  ×20 Bash curl` and `denied  ×3 Bash git commit …` both put the count first.
5. Item glyph scope cue: not changed, and the reason given is fair. The detail line names both scopes (`in board-build: … · whole item: $0.78`).
6. CLI day bar: kept. The bar is gone from `cue stats --by day`.

FINDINGS:
1. med, all shots: no screen shows a run without a record, so the new `n/a` is untested in the grid. The risk is that `n/a` is 3 cells against `$0.00` (5 cells) and is placed left-aligned or undimmed. Fix:
   - Add one run without a record to the sample.
   - Add a golden check that `n/a` is right-aligned and dim in COST, START-UP and OUTPUT, at 110 and 80 columns and in `--by run --wide`:
     `✓ a9xxq  board-build  card:0004  2h ago  attach  31s   n/a   n/a   n/a  0`

2. med, 23 (64x20): TITLE shrinks to 12 cells (`Persist the …`, `Count the op…`), which identifies nothing, while RETRIES keeps 7 cells for a value that the detail line repeats. Fix: give way in this order: REFUSED, then RETRIES, then RUNS. TITLE then gets about 20 cells:
   `▌✓ sample:0150  Persist the selection…   $0.96   35m12s`

3. low, 23 and 09 item detail: `board-review  $0.45  ✓ ✓ reply` puts a word after a glyph chain. It is not clear which ✓ is the reply. The other lines use glyphs only (`✗ ✓`). Fix: give each run in the chain a glyph only, and put the count of each kind in words at the end of the line:
   `board-review  $0.45  ✓ ✓   1 reply`
   Or drop the word, since the runs drill shows KIND.

4. low, 21 (80x24) and 24 (50x16): the run detail drops `· 6 tool calls` (and more at 50) with no marker. The lists now end in `+N`, but this line does not. The parts are distinct metrics, so a `+N` would not say what is missing. Fix: rank the parts so the dropped one is the least useful. The order output, turns, tool calls, then cache read last means 50 columns keeps `start-up 3.0k ($0.01) · output 751`. Cache read is the number a user asks about least.

5. low, 10 (110) day detail: the detail has lost its title line of numbers. It opens with `Wednesday 4 November` and then a bare job list. That is correct, because the row carries the numbers. But at 110 the `refused most` line holds 5 calls and `+3` while the job line has room to spare. Fix: cap `refused most` at 3 calls at every width, as in the job detail, so the two detail blocks read the same.

6. low, 22/23 (64) key bar: `f period` stays and `/ filter` goes. The order follows the change list, but at 50 columns `f period` is also gone, while the period is the one thing the title shows. Fix: none needed. Note only that `?` must list `f`, which it does.

VERDICT: The biggest change from round 0 is the move from a fixed 110-column mockup (self-scaled sparklines, max-scaled "share" bars, a 119-column CLI, runs without status) to a layout that knows the width: shared-scale sparklines, true shares, ` · ` parts that drop whole with `+N`, a one-line key bar, and an 80-column CLI. Next: freeze this as golden tests at 50/64/80/110 × 16/24/32. Include an `n/a` run and a failed day, then ship.
