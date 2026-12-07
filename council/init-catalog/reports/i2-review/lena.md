## Iteration 2 Review of draft v2 (Lena, editor)

**Changes since the last draft**
1. Reset key (`z` undoes a decline, `D` deletes a written job): kept. Mockups 2 and 5 never show `z` or `D` in a key bar (finding 3).
2. Unseen glyph (`·` unseen, blank not read): kept. The mockups use it consistently, and cancelled-audit blanks follow.
3. Type (signals only, display label): kept. The header line shows the label and no field exists.
4. Cuts (`ticket-sync` into `pr-link`, `check-main` to `test-gap`, `link-comment` to `ship-label`, `v` dropped): kept.
5. Additions (`facts.json`, `needs`, `repo` row, `docs-links`, write hold, full step names at 80): kept. `needs` conflicts with the sample table (finding 2).
6. Declined items: kept. I keep Mara's `issue-label` out because the label follows a model verdict that read hostile text.

**Findings**

1. **High. "No model in its write path" contradicts the mechanism.** Mechanism item 5 and mockup 3 say `ship-label` has no model. Yet it is a run, and a run is a Claude Code session that executes `gh issue edit`. The README lists only `prepare` and `ended` hooks (`README.md:81-82`), so no gate hook can post.
   - Fix: state the real claim: the run's only input is an integer and a constant label, so no tracker text reaches the model. Or name the daemon-side action that posts. Pick one before iteration 3.
2. **Med. The `needs` rule and the sample table disagree.** Question 3 rejects a suggestion whose `To` step is `automated`. The mono row says the 19 workflows automate `check`. `test-gap` has `To = merge`, so the rule would not drop it.
   - Fix: give each recipe a `serves` step (for `test-gap`, `check`), and let Go reject a suggestion whose `serves` step is `automated`.
3. **Med. Slice 1 mockups show a write.** Mockups 2 and 5 list `ship-label:repo` with `w` as an ordinary suggestion, but slice 1 has no write. No key bar shows `z` (declined row) or `D` (written row).
   - Fix: mark the row `slice 2`, or remove it from the slice-1 mockups. Add one key bar each for a declined row and a written row. Extend `internal/tui/view_test.go`.
4. **Med. The tracker question has no screen.** Question 2 says an unseen tracker "asks `github` or `none`". No mockup or key shows it. Go also needs `gh` and a login to learn `has_issues`, and the header says `issues on`.
   - Fix: add a header state `tracker ?` with one key, and `facts.json` must say `gh: not logged in` when it cannot ask.
5. **Low. The suggestion counts do not match the lists.** Mockup 4 shows `sug` 1, 0, 2 for app, sync, repo, but the list has one suggestion each for app, sync, and repo. Mockups 1 and 2 show `ideas` and no `sug`, while 4 and 5 show `sug` and no `ideas`. This mixes two columns.
   - Fix: show `sug` at both widths, and drop `ideas` first at 80 columns.
6. **Low. Hostile text appears in the confirm.** The inbox shows the issue title and number for each write. The title is stranger-written, and it can carry control characters or very long text.
   - Fix: the gate strips control characters and caps the title at 80 characters. Add a hostile-title row to the refusal tests.
