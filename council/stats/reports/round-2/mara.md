SCORE: 8. The drill path and its scope now read without effort: the breadcrumb, a strip that follows the filter, and labelled item scopes. What remains is detail blocks that still repeat their row, a few words that mean two things, and one tautological failure reason.

ROUND-1 FINDINGS:
1. `tab` inside a drill: kept. 03 offers item/day/run, and 05 and 11 have no `tab`. The breadcrumb now carries the scope.
2. Job detail repeats the row: kept. Share, failed cost and "most refused" answer the waste question (01, 17, 22, 25).
3. Item detail mixes scopes: kept. 04 reads `in board-build: done in 10m24s, 1 retry · whole item: question`. Small leftover: 03 says `done` twice when both scopes agree.
4. Strip ignores the filter: kept. 15 shows `$0.94 in 5 runs`, which matches the item row in 09.
5. Narrow screens cut the waste number: kept. Whole parts leave from the right, and start-up stays at 50 columns (24, 25).
6. Day bar, day sort, `f` placement: kept in the TUI. The CLI `--by day` (cli-5) still prints the unlabelled bar after REFUSED.

FINDINGS:

1. med, 10, 20 (day detail): the day detail repeats its row. `22 runs · $2.37` is RUNS and COST, and it gives start-up in tokens while the row and strip give a percentage. Fix: show only what the row lacks: the jobs, what failure cost, and what was refused.
   ```
    Wednesday 4 November
    board-build $1.27 · board-review $1.03 · board-groom $0.04 · cue-canary $0.03
      most refused  Bash rm (6) · Bash curl (5) · Bash git commit (4)
   ```
   Add `0 failed cost $0.00` only when FAILED > 0.

2. med, 06, 07 (failed run): `✗ failed · the item failed` and `✗ item: the item failed` say nothing that the ✗ does not already say. This is the one place a user asks "why did it fail". Fix: show the run's own failure text, such as the last error or the result summary. If cue has none, show only `✗ failed` and leave out the reason part:
   ```
      ✗ failed · exit 1 after 2 turns: guard denied 4 calls
   ```

3. med, 21 (by run, 80x24): at 80 columns the run table keeps KIND but drops REFUSED and TOOK. REFUSED is a waste signal. KIND is mostly `run`, and the reply/attach distinction already shows in the detail (`reply of run raxus`). Fix: let KIND give way before REFUSED.
   ```
     RUN    JOB           KEY          STARTED   COST  START-UP  REFUSED
   ```

4. low, 16 (help): `tab  next tab, next stats row` uses "row" for the pivot, while everywhere else a row is a table line. Fix: `tab  next tab; on Stats, what a row is (job, item, day, run)`.

5. low, 01, 17, 22, 25 (job rows): the job state glyph (⏸ on every row) is live state, not a stats fact for the period. Here it is noise, and four identical amber or dim glyphs draw the eye away from COST. Fix: on Stats, show a job glyph only when it changes what the user can do. That is `–` (job file removed), which tells them the job cannot be opened. Leave the column blank for the others:
   ```
      board-build     57      10   $15.46       49%       78
    – cue-canary       3       0    $0.03       48%        8
   ```

6. low, 03, 04, 18 (item detail in a job scope): the lines list each job's cost but not the whole item's total. A user who drilled from board-build ($0.60) cannot see that the item cost $0.99 overall without leaving the drill. Fix: put the total on the "whole item" part, `whole item: question, $0.99`, and do not add a sum line.

Also noticed (cosmetic): 11's breadcrumb `Stats Wed  4 Nov › runs` lost the two spaces after "Stats" that the other titles have.
