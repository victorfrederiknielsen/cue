All three designers picked TUI C (one table that tab pivots between job, item, day and run, with ⏎ drilling down), topped with the two-line summary strip of A. Mara and Theo picked CLI B (summary first) with the pivot words of C; Ines picked CLI A. The CLI follows the majority and keeps A's pipe-friendly tables behind --by.

Taken from the findings:
- "item" everywhere: pivot item, --by item, item:<key>; the key (card:0002) is the value.
- The strip: total, failed, refused, start-up share, and a cost-a-day sparkline with a dim · for a day without cost and the maximum named once.
- Job rows: one shared scale for every row's sparkline, one cell per day; no SHARE bar in the row. The share is a number in the detail block, with a start-up bar.
- Run rows carry the run glyph; tokens, turns and tool calls move to the detail block. Refusals read "denied" in red, then the call; no glyph.
- Item rows carry the live item glyph (? ~ ! ○ ✓). An item drilled from a job counts that job only; the detail lists the whole item, one job a line, with run glyphs.
- Rows keep the default foreground; headers, axes and · are dim; bold only for the total, the active pivot, the detail title and the first key.
- Formats: 1m04s, 16 Oct, $0.31, 38.0k; items sorted by cost. RETRIES, not TRIES.
- CLI: cue stats prints the summary (fits 80 columns); --by run|item|job|day prints one table; --wide adds the wide columns; --json is JSON lines; --csv is CSV; ISO times only in JSON and CSV.

The full design is in council/stats/design.md.
