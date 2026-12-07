SCORE: 7/10. The grid is honest now: widths are ANSI-aware, nothing is cut early, and 80x24 holds (checked at 64x20 too). What is left: two-part cells, three ways of writing an ID, and column widths that do not follow their content.

Round 1 changes: kept. Still wrong: at 64 columns one key wraps alone onto line 2; the hold line runs label and reason together; Items SOURCE is 70 wide for 30-character values and TRIES is blank on most rows; the gate log header has a 1-space gutter; "This cancels 0 runs" is a zero clause.

1. med · inbox. WHAT holds two values (reason + source) with no column between them, so the source starts at a different column on every row and is cut at 80. Fix: drop the source from the row, and let WHAT take the full width.
2. med · all. IDs are written three ways: run rtxvh, run:rtxvh, and a bare rtxvh. Fix: "run rtxvh" in prose, the bare ID in tables, never kind:id.
3. med · items. Column widths follow the screen, not the content. Fix: size SOURCE to its longest value, keep 2-space gutters, never leave TRIES blank.
4. med · 09/13. The JOB column holds "claude-code" on the harness row. Fix: show "—" in JOB.
5. low · inbox detail. It wraps flush left, splits a quote, repeats the row, and says "1 tries, 0 requeues". Fix: the source on one line, the question under it with a hanging indent, "1 try".
6. low · label/value. "▲ harness hold claude exited…" needs a label column; the filter and the hint collide on the tooltip line (move the filter to the title); "no runs yet" appears twice.
