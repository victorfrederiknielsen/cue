SCORE: 7

The palette holds. One glyph per row carries the state: blue spinner, amber `?`, red `✗`, dim `✓`. The status word repeats it in words, coloured only when it matters. Times and costs are dim, so the titles are the brightest text on the screen. The amber `?` on `ask-open` on the Jobs tab (01) now matches the amber inbox count in the header.

Problems:
1. **A red ✗ on a run that did not fail.** In 02-runs the selected attach is `✓ done`, but its dock says `✗ claude exited without a result` in red. An attach ends when the person leaves. Its reason is a note, not a failure. Red belongs to failed runs only; for any other run, show the reason dim, without the ✗.
2. **A column of failures is loud.** On the broken job (10), every row is a red `✗` and a red `failed`: six red marks in three rows. It reads right, since all three failed, but if TOOK and COST stay dim, the red stays the only colour on the screen. Keep it.
3. The Runs tab's live count (`Runs · 1 running`) uses the same blue as the header's `1/4 running`. That's consistent. Leave both.
