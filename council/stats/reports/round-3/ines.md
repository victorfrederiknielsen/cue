SCORE: 9. Every mark on the page now has one meaning and a legend entry: rows stay uncoloured, glyphs carry state, red marks only failure and denial, and the charts read the same with NO_COLOR. Only a legend gap and one narrow-width drop remain.

Round-2 findings:
1. Failed reason repeats the ✗: kept. 06 reads `✗ failed · go vet: main.go:88: unreachable code`, a real reason.
2. `$0.00` beside `—`: kept. A run with a record shows real zeros (attach rows: `$0.00 0 0`), and a run without one shows dim `n/a` everywhere, with JSON null and CSV empty.
3. `–` against `—`: kept. `–` now means only "job file removed", and `n/a` is in the Stats legend.
4. Refused-most notation: kept. `refused most  ×20 Bash curl` and `denied  ×3 Bash git commit …` use one count form, and the label is dim, not red.
5. Narrow strip drops the waste counts: half kept. At 50 columns (25), `11 failed` stays but `145 refused` still goes (finding 2).
6. Day rows without a glyph: kept. A red `✗` marks days with failed runs, and the selected row has its glyph cell.

FINDINGS:

1. med, 16-help: the legend has no Runs row, yet Stats draws `✗` on run rows and day rows to mean "failed". The only `✗` entries in the legend say "invalid", so a NO_COLOR user who looks it up gets the wrong meaning.
   Fix: add the run glyphs, the same set runGlyph uses:
   ```
     Runs     ✓ done   ✗ failed   – canceled   ? question   ! leaked   ⠋ running
   ```
   Day rows then need no entry of their own: a red `✗` on a day says the day had failed runs.

2. low, 25-by-job-50x16: the strip reads `$34.47 in 192 runs · start-up 51% · 11 failed`. Refusals are half of the waste story and the largest number in the sample (145), and they are gone.
   Fix: drop `in 192 runs` before the counts. The table under the strip shows runs anyway:
   ```
    $34.47 · start-up 51% · 11 failed · 145 refused
   ```

3. low, 10-by-day: six of the ten visible days carry a red `✗`. Red reads as "broken" because it is rare. On a history table it nearly becomes the column's default.
   Fix: keep it, because it is the right signal. If the sample is typical, show the glyph only on days where failed runs are at least 10% of the runs. FAILED still carries the exact count. This needs a tuning decision, not a design change.

4. low, 01 and 22 (selected job row): the job rows lost their state glyphs, as decided. The selected row now starts with `▌` and a blank cell, while run and item rows show a glyph there. Under reverse video that reads fine, so this is only a note: the blank glyph column is part of the grid, so keep it.

5. low, 10 (day detail): `refused most` lists six calls and `+3`. That is more than the job detail's three, and `Bash git ls-files` and `Bash cue items` at ×2 are noise next to the ×4 at the top.
   Fix: cap every `refused most` list at three, the same as in the job detail.

6. low, cli-1: the CLI's `SHARE` bar and the TUI's start-up bar both use eighth blocks in the default foreground, which is consistent. The CLI strip has no `start-up` bar, only words. This is fine: a pipe does not need a second chart. No change.

VERDICT: The biggest move from round 0 is colour discipline. The mockups had `✗` for refusals, `○` for "not done", dimmed history rows and a two-tone bar that needed colour. Now each glyph and each colour means one thing across Stats, the Run screen and the help, and every chart survives NO_COLOR and a light terminal. Next: add the Runs row to the help legend, then drive the page once on a light-background terminal with NO_COLOR=1 to confirm the reverse-video selection over the sparklines before release.
