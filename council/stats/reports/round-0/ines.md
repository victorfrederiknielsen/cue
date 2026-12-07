SCORES: TUI-A 6, TUI-B 6, TUI-C 8, CLI-A 8, CLI-B 7
SCORE: 8

PICK: TUI C, using A's one-line run detail and B's card detail block. CLI A, plus B's share bar on `--by job` when stdout is a TTY.
Why: C has the fewest coloured elements and every glyph sits at the row start, where the state convention already puts it. A and B add charts that only invite a "job colour". CLI A pipes cleanly and needs no colour at all.

How to colour the stats (applies to every alternative):
- Charts, bars and sparklines are about money, not state, so draw them in the default foreground.
- Draw axis labels, the `┤ └` frame and the `↓ 205 more` line dim.
- Draw column headers dim, as on the Runs tab today.
- Use bold only for the page total (`$41.27`), the active tab or pivot (`[job]`), the title line in the detail block, and the first key in the key bar.
- Use no state colour on numbers. A failed count of 5 over 30 days is history, not something broken now.
- Use red only on the `✗` glyph of a failed run row.

FINDINGS:

1. high, tui-B-cards and tui-C-drill-card: `○` on an open card clashes with its one meaning. Today `○` is blue "ready" (queued to run), but here it means "not done", even for a card that waits on a question or is stuck.
   Fix: give each key row its live item glyph from itemGlyph (`? ~ ! ○ spinner ✓`).
   ```
   ▌? card:0002  Move cards between columns…   6   2   $0.71   open   2
    ! card:0019  Archive cards older than a…   5   3   $0.94   open   6
    ✓ card:0001  Board TUI lists the columns…  7   1   $1.12    26m   1
   ```

2. high, tui-A detail block: `✗ 1 refusal` uses the glyph for a failed run or an invalid job. A refusal is a guard decision, which the Run screen writes as red `deny…` text.
   Fix: use no glyph. Write the word and the call, with only the word `denied` in red.
   ```
     denied  Bash ls -a . .wt 2>&1; cat go.mod
   ```

3. high, all TUI mockups: the convention dims settled rows. Every stats row is history, so the whole table would turn dim and lose contrast.
   Fix: stats rows keep the default foreground. Only the glyph carries state. Dim marks secondary text only: headers, IDs, units and axes.

4. med, tui-B-cards and tui-C-drill-card: in the run chain `build $0.37 ✓ · attach $0.09 · review $0.17 → reply $0.27`, `✓` is unclear (run done or check passed?), and `→` adds a second symbol.
   Fix: put runGlyph in front of each run, and use the run kind word in place of the arrow.
   ```
   ✓ groom $0.01 · ✓ build $0.37 · – attach $0.09 · ✓ review $0.17 · ? reply $0.27
   ```

5. med, tui-A, tui-B and tui-C (the start-up and share displays): the start-up share is "34%" in text, while job share gets a bar. The waste the user cares about most has no graph. A two-tone bar would show it, but only if it does not depend on colour.
   Fix: use one bar per job with two glyphs, so the bar still reads under NO_COLOR and on a light terminal.
   ```
   board-build   $22.10  ████████▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓   ████ start-up 38%  ▓▓ work
   ```
   Drop C's separate SHARE column when this bar is there. Two bars on one row read as one chart.

6. med, tui-A, tui-B and cli-B (the cost-a-day sparklines): zero days draw as a space, which reads as "no data" or a broken row. Under reverse video (the NO_COLOR selection), the gaps also split the bar.
   Fix: draw `·` (dim) for a zero day and `▁` for the smallest non-zero day. State the scale once with a dim `max $3.40` at the end.

Also (low):
- The FAILED and REFUSALS sparklines in tui-B stay in the default foreground. Red there would make the page look broken.
- CLI B's `SHARE` bars and sparkline must go out without escapes when stdout is not a TTY or NO_COLOR is set. The glyphs already carry everything, so nothing is lost.
- CLI A's `STATUS` word is right. Add no glyphs to piped tables.
- Light terminal: dim 242 on white is about 5:1, so it passes. The selection background 254 is faint behind the eighth-block bars. Keep the `▌` marker on the selected row in C, because that marker is the signal, not the background.
