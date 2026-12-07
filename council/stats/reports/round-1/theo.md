SCORE: 7. The build holds the grid well at 110 and 80 columns: shared-scale sparklines, the status glyph on every run, and an 80-column CLI. At 64 and 50 columns it truncates and wraps mid-phrase, and at height 16 the table shows only 2 rows.

ROUND-0 FINDINGS:
1. Shared scale, one cell per day, `·` for a day without cost: kept at 110. Still wrong at narrow widths: the window shrinks without a label (finding 4).
2. Share bars: kept. The CLI shows `58% ████▋` scaled to the total, and the TUI detail says "58% of all cost". The CLI still draws `0% ▏` for cue-canary.
3. Status glyph and KIND on run rows: kept (`✗ spvic … run`).
4. CLI fits 80 columns (78–80): kept. `--wide` is 137 columns, which is acceptable behind a flag. The headers now use one style.
5. Formats: kept for `1m04s`, `16 Oct`, RETRIES and sort by cost. Still wrong: "35h ago", day numbers out of line, and "took 1m" on the Run screen (finding 5).
6. Heights: kept at 24, where the detail block gives way first. At 16 the table shows only 2 rows (finding 2).

FINDINGS:
1. high, 19/20/21 (80x24), 22 (64x20), 24/25 (50x16): text breaks in the middle of a phrase.
   - Detail lines wrap mid-phrase: `· 21` / `tool calls`, `· cue-canary` / `$0.03`.
   - The strip is cut mid-phrase: `start-up 52% of…`, `121 refused · s…`.
   - The 50x16 detail ends on a dangling `cache read 342.8k ·`.
   Fix: build these lines from ` · ` segments. Wrap only between segments, and drop whole segments from the right by priority, never part of one:
   `$26.79 in 148 runs · 10 failed · 121 refused` (64)
   `$26.79 · 148 runs · 10 failed` (50)

2. high, 22/23/24/25 (64 and 50 columns): the key bar wraps to two lines (`/ filter  esc jobs  ? keys` on a second line). At 50x16 this leaves the table 2 rows. Fix:
   - Keep the key bar on one line: drop `/ filter`, then `esc jobs`, then `[f] …`, and keep `? keys` last.
   - Under 20 rows, also drop the blank line under the strip.
   That gives 4 rows at 50x16:
   `[⏎] open run  [tab] by job     ? keys`

3. med, 15-filtered: the strip still says `$26.79 in 148 runs · 10 failed`, but the filter leaves 5 rows. Fix: scope the strip and its sparkline to the filter, the same way they follow a drill:
   `$0.93 in 5 runs · 1 failed · 4 refused · start-up 61% of the cost`

4. med, 17 (80x24) and 24/25 (50x16): the window shrinks without a label.
   - The per-row sparkline at 80 shows only the last 10 days under the header `COST A DAY`.
   - The 50-column strip shows 17 days and still says `max $3.84 · 21 Oct`, which may be outside what it draws.
   Fix: name the window in the header (`LAST 10 DAYS`, `cost a day, last 17 days`), and compute "max" over the cells shown. Or drop PER RUN at 80, which the detail block already shows, to fit 18 cells.

5. med, 05/06/10/07 and CLI 2: the time and date formats are inconsistent.
   - `35h ago` and `20d ago` mix units. Fix: switch to days after 24 hours (`1d ago`).
   - `Fri 9 Oct` against `Fri 30 Oct` puts the month out of line. Fix: pad the day number (`Fri  9 Oct`) in the TUI and in the CLI `--by day` table.
   - The Run screen says `took 1m` where the stats page says `1m09s`. Fix: use one duration format on every screen.
   - The CLI `--by run` STARTED column shows `4 Nov` for 22 runs, which tells them apart by nothing. Fix: print `4 Nov 19:16` and drop `TIME` from `--wide`.

6. med, 11/12 run rows and CLI 2/3: attach runs show `$0.00`, `0` start-up and `0` output, which reads as a measured zero. The design says cue prices an attach from its transcript. The CLI share bar draws `▏` for 0%. Fix:
   - Print `—`, dim and right-aligned, when cue recorded no usage.
   - Draw no bar below 0.5%:
   `✓ axb5w  board-build   card:0002   29m ago  attach     44s       —         —`
   `cue-canary       3       0   $0.03    $0.01       48%        8   0%`

Low, outside the six: the job glyph `–` (cue-canary) is not in the help legend. The Run screen (07) shows an empty `ITEM STATUS TITLE SOURCE` header with no rows.
