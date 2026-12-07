SCORE: 9. Every level has one primary action (⏎), each detail block shows only what its row lacks, scopes are always named, and narrow widths drop whole parts in the order of need. What remains is polish plus one dead end.

ROUND-2 FINDINGS:
1. Day detail repeats its row: kept. 10 now shows the jobs by cost and the calls refused most, and nothing that the row already shows.
2. Tautological failure reason: kept. 06 shows `✗ failed · go vet: main.go:88: unreachable code`, and the Run screen (07) shows the same reason.
3. KIND gives way before REFUSED at 80 columns: kept (21).
4. Help line for `tab`: kept. One side effect: the longer line pushes `i inbox` onto its own row, which breaks the help's two-column grid (16).
5. Live job glyph on Stats: kept. Only `–` remains, and the legend explains it.
6. Whole-item total: kept. 03 shows `whole item: $0.93`, and status shows only when it differs from the job's.

FINDINGS:

1. med, 01, 10, 17 ("refused most"): the most useful waste signal is a dead end. `×20 Bash curl` tells you what the guard refused, but no key takes you to the runs that made those calls. Fix: let `/` on the run pivot also match denied calls, so `tab` to run and then `/curl` lists the runs that were refused curl. Add no new key. Say so in the help's filter line: `/  filter the list (on Stats runs: also denied calls)`.

2. low, 10 and 01 (detail lists): "refused most" has a different length per level. It shows 5 entries plus `+3` on a day and 3 entries on a job, so the same idea reads at two sizes. Fix: cap it at 3 everywhere and put the rest in `+N`.
   ```
      refused most  ×4 Bash curl · ×3 Bash cat · ×3 Bash find · +5
   ```

3. low, 03 (item detail lines): `board-review  $0.33  ✓ ✓ reply` mixes a word into a glyph sequence. The other lines use glyphs only, and the run kind is already on the run rows one level down. Fix: drop the word and keep the outcomes:
   ```
      board-review    $0.33  ✓ ✓
   ```

4. low, 16 (help): the long `tab` line breaks the two-column grid, and `i inbox` now sits alone. Fix: keep `tab  next tab or pivot` in the grid, and let the Stats legend row carry the meaning: `Stats  tab: job › item › day › run · · no cost that day · █ start-up …`.

5. low, 25 (50x16): the cut sparkline says `max $2.70 · 30 Oct`, while the same scope at 110 columns says `max $4.13 · 21 Oct`. A reader who switches widths sees two maxima for one scope, and the dim `…` is easy to miss. Fix: name the window, `max $2.70 in the last 15 days`. Or, when the sparkline is cut, keep the scope's max and leave out its date.

6. low, 07 (Run screen, where the drill ends): the stats detail groups denials (`×3 Bash git commit`), but the Run screen lists all five lines separately. The user arrives from a summary into a log with no bridge. Fix: keep the log, which needs the timestamps. Add one summary line above it, written the same way as the stats detail: `denied  ×3 Bash git commit · ×2 Bash rm`.

VERDICT: The largest change from the round-0 mockups is scope. The mockups showed numbers without saying what they counted, a share bar on every row and a detail block that repeated its row. Now there is one drill path with a breadcrumb, a strip that follows drill and filter, and detail blocks that hold only what the row lacks. Next: connect "refused most" to the runs behind it (finding 1), then test the page on real cue runs over a week, to confirm that start-up and refusals point at fixes the user can make in the guard and the skills.
