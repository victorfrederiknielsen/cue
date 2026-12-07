SCORE: 8. Colour stays semantic and sparse: rows use the default foreground, the glyph carries state, red only on ✗ and `denied`, and the strip now tells the truth under a filter. What remains is wording in red lines and two look-alike dashes.

Round-1 findings:
1. Strip ignores the filter: kept. 15 shows `$0.94 in 5 runs`, and the line reads `all on 16 Oct`.
2. ▓ against █: kept. The rest is a dim ░, and the two shapes differ with NO_COLOR too.
3. Dotted sparkline on a drill: kept. 05, 11 and 15 show `all on <day>`, and the line is hidden on day rows.
4. Failed run detail: half kept. `×2` works. But 06 now reads `✗ failed · the item failed`: the reason still says "item" and repeats "failed" (finding 1).
5. Half-dim other-job lines: kept. The whole line is dim, glyphs included.
6. Help legend and narrow cut: kept. The Stats legend row is there, and 25 starts the sparkline with a dim `…`.

FINDINGS:

1. med, 06-run-selected: the red line `✗ failed · the item failed` says nothing beyond the ✗ in the row. It calls a run failure an item failure, though the item ended ✓.
   Fix: show the real reason when there is one. Show nothing extra when there is none:
   ```
      ✗ failed · exit 1 after 2 turns: guard denied 4 calls
      ✗ failed
   ```
   Never print "the item failed" in a run detail.

2. med, 11, 12, 13, 14 and 21 (attach rows): cost says `$0.00`, but START-UP and OUTPUT say dim `—` ("no record"). One row claims a known zero and an unknown value at the same time.
   Fix: when cue has no usage record, the cost is a dim `—` too, and totals say `3 runs without a record`:
   ```
    ✓ axb5w  board-build   card:0002   37m ago  attach     44s      —         —       —        0
   ```

3. med, 16-help and 12 (dashes): `–` (en dash) is "job file removed" in the legend and the fallback run/item glyph. `—` (em dash) is "no record" in cells. In most monospace fonts they are almost the same glyph, so one shape carries two meanings.
   Fix: keep `–` as the glyph only. Write the absent value as a dim `n/a`, or as a dim `·`, which already means "nothing that day". Add it to the legend:
   ```
     Stats    · no cost that day   █ start-up   ░ the rest of the cost   n/a no record
   ```

4. low, 01 and 25 (job detail): `most refused  Bash curl (15) · Bash rm (15)` has no red. Elsewhere a refusal reads as a red `denied`, so the same fact has two looks.
   Fix: keep it uncoloured, because it is a count, not an event. Label it with the same word as the strip so the link is plain:
   ```
      refused most  Bash curl 15 · Bash rm 15 · Bash git commit 14
   ```
   This also drops the parentheses, which read like a footnote.

5. low, 25-by-job-50x16: the narrow strip drops `10 failed · 121 refused` first. Those are the waste signals the brief names, and they have no glyph or colour anywhere else on that screen.
   Fix: at 50 columns, drop `of the cost` before the counts:
   ```
    $26.79 in 148 runs · start-up 52% · 10 failed · 121 refused
   ```

6. low, 10-by-day: the selected day row has no glyph cell, so in NO_COLOR (reverse video) the bar starts at column 0, while job and run rows start with `▌` and a glyph. A day with 4 failed runs (21 Oct) also looks like any other day.
   Fix: give day rows a glyph cell. Show red `✗` when the day had failed runs, blank otherwise; FAILED keeps the number:
   ```
    ✗ Wed 21 Oct    20       4    $3.84       55%       38
      Thu 22 Oct     7       0    $1.36       52%        5
   ```

CLI: kept. There is no bar under 0.5% (`cue-canary 0%` is now blank), no escapes, and the glyphs carry everything.
