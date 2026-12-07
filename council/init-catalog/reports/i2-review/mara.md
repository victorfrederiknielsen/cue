## Review of draft v2 (Mara)

**Changes since v1**
1. Reset split into `z` (restore a decline) and `D` (delete a written job): kept. A hidden declined row cannot take `z`, and no mockup shows it (finding 1).
2. Unseen is `·` and blank means not read: kept. It matches the CLI glyph (initcmd.go:189) and avoids the amber `?` of README.md:156-157.
3. Type from signals in `.cue/facts.json`, shown as a display-only label: kept.
4. Cuts (`ticket-sync` into `pr-link`, `test-gap`, `ship-label`): kept. `ship-label` is still on the slice 1 screens (finding 4).
5. Additions: kept. The facts line, the `repo` row, full step names at 80 columns and the `writes` column all work.
6. The "just landed" block is replaced by the right side of the facts line: kept at 100 columns. At 80 it is cramped but fits.

**Findings**

1. **High. Three keys and one question have no screen.** No mockup shows `z`, `D` or the tracker question (`github` or `none`). Mockup 2 says "2 declined before, hidden", so the user cannot select a row that `z` would restore. A written row (which carries `D`) and a failed or cancelled audit are not shown either. Fix: add 80x24 mockups for (a) the `/ declined` view with `z` in the key bar, (b) a `written` row with `D` and `⏎ review`, (c) the tracker question row with its two choices, and (d) a cancelled audit with blank cells.

2. **Med. One column has two meanings, and the counts do not add up.** The last grid column is `ideas` at 100 columns (mockups 1 and 2) and `sug` at 80 (mockups 4 and 5). In mockup 4, `sync` shows `0` but `migration-pending:sync` is listed. In mockup 5, `sug` sums to 5 while the list has 4 rows. "7 found" in the headers is not defined. Fix: use `sug` (suggestions per unit) at both widths, make the sums match the list, and replace "found" with "N suggestions".

3. **Med. Widths and heights are not proven.**
   - Mockup 4's legend line (line 162) is 81 columns by my count. Fix: drop the "(blank: not read)" tail, or move it to the `?` help.
   - Mockup 1's facts line (line 61) is exactly 100 columns, with no margin. Fix: shorten it so it leaves 2 spare columns.
   - No mockup has the stated height. Their lengths are 27, 29, 25, 21, 21 and 19 lines, so the key bar is not on the last row. Fix: pad each to 30 or 24 lines, with the key bar on the last line.

4. **Med. `ship-label` is a slice 2 recipe but appears on the slice 1 screens.** Mockup 2 (line 108) and mockup 5 (line 191) list it as `new` with `w` in the key bar. The README says only valid keys appear. Fix: remove it from mockups 2 and 5. Show it only in a slice 2 mockup, where `w` opens the typed-repo form.

5. **Low. Two `▸` markers.** In mockup 2 both the unit row and the suggestion row carry `▸`. One row means one meaning. Fix: use a dim `›` for the unit that follows the cursor, and keep `▸` for the suggestion.

6. **Low. Key bar details.**
   - Mockup 3's `⏎ write` is not valid until the typed name matches. Fix: show it dim, or show `⏎ write` only once the text matches.
   - The draft does not say what `esc` does during a running audit. Fix: state that the audit keeps running and Jobs shows it, and that `x` is the only way to stop it.
