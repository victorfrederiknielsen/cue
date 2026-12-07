SCORE: 9/10. Every line fits whole at 110, 100, 80, 64 and 50 columns. Each row reads glyph → title → why → when, with IDs last. One fitting bug is left: at short heights the selected row can be off screen.

Round 4 changes: kept. The invalid block with "→" fix lines is the best block in the TUI. Still wrong: at 80x12 the list over detail rule breaks (finding 1); at exactly 100 columns TITLE cuts the question; 20 drops "last output" for the same item that 11 shows it for.

1. high · 80x12 (own run). The selected row scrolls out of view, and "↓ 4 more" hides only 3 rows; the detail block describes a row that is not on screen. Fix: scroll so that the cursor row is always visible, count only the hidden rows (and "↑ N more" above), and drop the detail meta before list rows.
2. med · 50x16. The detail block keeps the long meta line and drops the reason. Fix: give way in this order: meta first, then "last output", and the ! or ? line last.
3. low · 99/100. TITLE takes width from WHAT when it costs the question. Fix: show TITLE only when WHAT keeps about 40 columns.
4. low · 04/06 vs 09. The source is written two ways; TITLE "broken.yaml" repeats JOB "broken". Fix: the short source everywhere people read; "—" for that title.
5. low · 11/14. "last output" reads "Reviewed the new pull requests" for a triage-issues run (possibly the sample skill).

VERDICT: 4 → 9. Unnecessary information: the legend, MODE and GATE columns, type prefixes, zero clauses and repeated sources are gone. Progressive disclosure: one docked detail template everywhere. Few clear actions: only keys that act on the selection, and esc names its target. Alignment moved most: round 1 truncated on ANSI bytes, hid TODAY and TRIES and broke at 80; now columns fit content, numbers are right-aligned, columns drop by priority, titles and relative times lead. Colour and glyphs: one meaning each, never colour alone. Still to do: (1) keep the cursor row in view at every height with correct ↑/↓ counts; (2) rank the detail lines so that the reason survives longest; (3) a width × height regression grid (50/64/80/100/110 × 12/16/24/32) in the drive tests.
