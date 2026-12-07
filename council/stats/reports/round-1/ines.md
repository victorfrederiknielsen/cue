SCORE: 7. The palette discipline holds: rows stay in the default foreground, only the glyphs carry state, and red appears only on ✗ and `denied`. Two things cost points: the strip shows numbers that do not match the screen, and two charts carry little signal.

Round-0 findings:
1. ○ on open items: kept. Item rows now carry the live item glyph, and ○ is gone.
2. `✗ 1 refusal`: kept. The detail shows a red `denied` and the call, with no glyph.
3. Settled rows dimmed: kept. The rows keep the default foreground and only the ✓ is dim, including the dimSel 250 on the selected row.
4. Run chain glyphs: kept. Each job line lists its run glyphs (`✗ ✓`), and `→` is gone.
5. Two-glyph start-up bar: built, but █ against ▓ was my mistake. At 20 cells, and on a light terminal, the two read as one block (finding 2).
6. `·` for zero days: kept. When the scope is drilled down, though, the strip becomes 29 dots (finding 3).

FINDINGS:

1. high, 15-filtered: with `/sample:0129` active, the strip still says `$26.79 in 148 runs · 10 failed · 121 refused` and shows the full sparkline. The table under it shows 5 runs of one item, so the bold total contradicts the screen.
   Fix: scope the strip to the filter, as it is scoped to the drill:
   ```
    $0.93 in 5 runs · 1 failed · 4 refused · start-up 61% of the cost
   ```

2. med, 01, 02, 22 and 25 (job detail): `██████████▓▓▓▓▓▓▓▓▓▓` does not separate start-up from the rest at a glance. Many fonts draw ▓ almost solid, and under reverse video (NO_COLOR) it is worse.
   Fix: draw the rest as a dim light shade. The shapes still differ when NO_COLOR is set.
   ```
      ██████████░░░░░░░░░░  start-up 49% · the rest 51%
   ```

3. med, 05, 06, 11 and 19 (drilled to one item or one day): `cost a day` is 29 dim `·` and a single █. This chart shows no trend and takes a full line.
   Fix: when the scope has cost on fewer than 3 days, replace the sparkline with words:
   ```
    cost a day  all on 3 Nov
   ```
   Hide the line when the pivot is `day`.

4. med, 06 (detail of a failed run): `✗ the item failed` says "item", but the run failed. The item is ✓ in 03 and 04. The same detail lists `denied … curl -s https://proxy.golang.org/…` twice, so the red text doubles with no new information.
   Fix:
   ```
      ✗ failed · <reason from the run>
      denied  Bash rm -rf .wt/old
      denied  Bash curl -s https://proxy.golang.org/…/@v/list  ×2
   ```
   Keep `×2` in the default foreground. Only `denied` is red.

5. low, 03, 04 and 18 (item detail): the lines for the other jobs dim the job name but not the cost (`board-groom` is dim, `$0.01` is not). Dim then gets a third meaning, "outside this drill", and the line is half dim.
   Fix: dim the whole line of a job outside the drill, glyphs included, or dim none of it. I prefer the whole line, because then it reads as context.

6. low, 16-help: the legend explains every glyph except the new stats marks. The legend is also the only place where NO_COLOR users learn the marks.
   Fix: add one row:
   ```
     Stats    · no cost that day   █ start-up   ░ the rest of the cost
   ```
   Also check 24 and 25 at 50 columns: the sparkline shows only the last 16 days under a `last 30 days` label. Start it with a dim `…` so the cut is visible.

CLI: there is no colour, and the glyphs carry everything, which is right. One nit: cue-canary at `0% ▏` draws a bar for zero. Draw nothing below half a cell.
