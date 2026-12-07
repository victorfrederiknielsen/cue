SCORE: 8. The grid now holds from 110 down to 50 columns: whole parts drop from the right, the key bar keeps one line, the strip follows the filter, and formats are mostly one system. What is left is mainly the attach rows and a few alignment slips.

ROUND-1 FINDINGS:
1. Text cut mid-phrase: kept. The strip and the detail lines drop whole ` · ` parts (19, 22, 24, 25). New gap: a dropped part leaves no trace (finding 3).
2. Key bar wrapped at narrow widths: kept. It stays on one line at 64 and 50 columns, and 50x16 now shows 3 rows.
3. Strip ignored the filter: kept (15: `$0.94 in 5 runs`, `all on 16 Oct`).
4. Window shrank without a label: kept. The per-row header reads `LAST 19 DAYS`, a cut sparkline starts with `…`, and "max" covers only the days shown (24: `max $2.43 · 3 Nov`).
5. Formats: kept for `1d ago`, `Wed  4 Nov` in the day rows, `1m09s` on the Run screen, and `4 Nov 19:16` in the CLI. Still wrong: the CLI time column does not line up, and the padded date leaks into the breadcrumb (finding 2).
6. Attach runs read as a measured zero: half done. In the TUI the tokens show `—` but COST still shows `$0.00`. In the CLI, `--by run` still prints `$0.00`, and `--wide` prints `0` in every token column (finding 1).

FINDINGS:
1. high, 11/12/13/14/21 and CLI 2/3/6: an attach row mixes `$0.00` with `—`, so the row claims a measured price but no measured tokens:
   `✓ axb5w  board-build  card:0002  37m ago  attach  44s  $0.00  —  —  0`
   The CLI `--wide` row prints `0` in every token column. Fix: when cue has no usage record for a run, print a dim `—` for COST as well, in the TUI and in the CLI table. Use `null` in JSON and an empty field in CSV. Keep REFUSED at `0`, because the guard log is a real record. An attach that cue did price (a5jue: `$0.03`) keeps its value.

2. med, CLI 2/6 and TUI 11:
   - The CLI STARTED column is left-aligned, so the time moves with the length of the day number:
     `4 Nov 19:16`
     `30 Oct 06:55`
     Fix: pad the day the same way as in the day rows:
     ` 4 Nov 19:16`
     `30 Oct 06:55`
   - The breadcrumb in 11 reads `Stats Wed  4 Nov › runs`: one space after "Stats" and the padded double space inside the date. Fix: pad only in table columns and use the plain date in text: `Stats  Wed 4 Nov › runs`.

3. med, 20 (80x24), 17/22 detail: a dropped part leaves no trace. At 80 columns the day detail lists `board-build $1.27 · board-review $1.03 · board-groom $0.04` and cue-canary is gone, so the line seems to account for all the cost. At 64 columns "most refused" loses its third call without a sign. Fix: when a list of parts loses items, end it with a dim count: `… · board-groom $0.04 · +1`.

4. med, 01/02 and 06: two notations for one count. "most refused" uses `Bash curl (15)` and the run detail uses `… /@v/list  ×2`. The `×2` also sits at the end of the longest call, so it is the first thing a cut removes. Fix: use `×N` everywhere and put it before the call, so truncation removes the call text, not the count:
   `most refused  ×15 Bash curl · ×15 Bash rm · ×14 Bash git commit`
   `denied  ×2 Bash curl -s https://proxy.golang.org/…`

5. low, 03/04 against 09: sample:0147 shows `✓` inside the board-build drill and `?` by item. This is correct for each scope, but the glyph column has no scope cue. Fix: keep the glyphs as they are. In the drill, head the column `KEY (in board-build)`, or dim the glyph when it is a job-scope status.

6. low, CLI 5 against TUI 10/20: the TUI day rows lost their unlabelled bar, but `cue stats --by day` still draws it with no header. Fix: drop the bar in the CLI too, or head it `COST` and scale it the same way as the cost-a-day sparkline.
