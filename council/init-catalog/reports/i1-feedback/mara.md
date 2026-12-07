## Feedback on the four designs (Mara)

### Tomas
**Strongest idea:** a `R/W` column in the suggestion row. A write shows in the list before the user opens the detail block. His facts-only tracker check, with a question row only when the tracker is `unseen`, is also sound.
**Most serious problem:** the keys `y n r c` clash with `n` (run), `c` (check) and `r` (reply), which the chair verified in tui.go. `y` and `n` as select and decline also break "one meaning per key". He uses `?` for "reached, unseen", but README.md:156-163 already gives an amber `?` to "a job asks you".
**Fix:** use `I ⏎ w d D x`, as in the chair's free-key list. Use `·` for unseen. Drop the `unchecked for one frame` state, because it is noise.

### Lena
**Strongest idea:** the keys `I v w d z x` all pass the chair's check. The header line `Type · Tracker · CI` puts the facts in front before any suggestion.
**Most serious problem:** `z` resets with one key, but reset deletes jobs and files (internal/cli/initreset.go:46-48). In her 80x24 grid she renames `check` to `test`, and she shortens the other steps to `mrg rel dep ops`. That changes a term and breaks "one term per concept". `v` as show also competes with ⏎, the primary key everywhere.
**Fix:** ⏎ reviews and `D` resets, with a typed confirm. Keep the full step names, and drop the `ideas` column first.

### Kenji
**Strongest idea:** child suggestion rows under their unit tie each recipe to its hand-off. His gap rule, which rejects a suggestion for a rung that is already `automated`, is the best evidence rule in any design.
**Most serious problem:** one list with two row kinds changes the key bar as the cursor moves, and the list overflows. Four units of three suggestions fill his 80x24 mockup, and mono has more units. The `◇ ◆ –` glyphs sit next to `●` and `○` with new meanings. ⏎ writes a job with no review step, although ⏎ means open everywhere in the TUI.
**Fix:** keep the unit grid fixed and show a suggestion count per unit. The cursor moves only over suggestions, in a separate list. ⏎ opens the draft and `w` writes. Hide declined rows.

### Ada
**Strongest idea:** the run only drafts, a human approves, and the gate posts. Her list of refusal tests is the most concrete of the five.
**Most serious problem:** `i`, `s` and `R` are bound (Inbox, Stats, Retry). Step cells use the text `ok` and `--` instead of glyphs. At 80x24 the headers `i s c k m r d o` are ambiguous, and `.`, `-` and `·` mean three different things. `?` means unchecked, which clashes as above.
**Fix:** use `●◐◑○✗·` as in initcmd.go:188-190 and the keys `I ⏎ w d D x`.

## My position on each difference

- **Type:** signals plus facts in `.cue/facts.json`. No `type` record or column, because the screen needs it for nothing. Show tracker and CI in one header line, from facts only.
- **The one write:** an integer or enum write (`issue-label` or Kenji's `ship-label`). The confirm shows one line. A comment draft needs a body preview, which is a bigger screen. Comments come after slice 1.
- **Before a step is read:** blank means not read yet, and `·` means unseen (the existing CLI glyph, initcmd.go:189). `?` is taken by the Jobs tab (README.md:156-163).
- **Unchecked suggestions:** never shown. Check each suggestion on arrival, and show it only after it passes. A failure counts in `Rejected`.
- **Layout:** a fixed grid, then a suggestion list, then the detail block. Add the "just landed" line while the audit runs. Do not use child rows (Kenji), because they overflow.
- **Keys:** `I ⏎ w d D x /`. Each keeps its existing meaning: `x` cancels, `d` puts away, `D` is destructive with a confirm. Lena's `z` and Kenji's ⏎-selects fail the one-meaning rule.
