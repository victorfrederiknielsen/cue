## Review of v3 (Tomas)

### Changes since v2
1. **Slice 1 read-only on every screen:** kept. `ship-label` is gone from mockups 1 to 8.
2. **True write claim (section 5):** kept. The input is an integer and a constant label, and the `approval` state is new code.
3. **Network wording:** kept, and the confirmation is honest. It becomes moot if finding 1 is taken.
4. **`fills` replaces `To`:** kept. The mono row now agrees with the rule.
5. **`repo` rules:** the reserved slug and `repo_wide` are kept. The blank cells on the repo row are still wrong (finding 2).
6. **`facts.json` schema and `.cue/` cleanup:** kept. The `markers` paths are still a risk (finding 5).
7. **Mockups:** heights are right, and the `sug` counts add up (checked in 2, 3, 5, and 8). The legend is still 83 columns (finding 3).
8. **Audit writes after each step:** kept, but unverified, as the draft says.
9. **Smaller points:** kept. One `▸` plus `›` is clear.

### Findings

1. **High, cost: the first slice is not the smallest slice a user can try.**
   - `pr-link` brings the GitHub ask, `GH_READ`, the tracker question, and an unverified dedup. Slice 1 also needs mockups 1 to 7.
   - The screens offer `issue-intake`, `test-gap`, and `docs-drift`, which the slice does not build. Section 2 item 1 says "8 recipes" while the build list has 2.
   - Fix: build the two existing recipes, `spec-gap`, and `test-gap` (model and git only, no token). Drop the GitHub ask and `has_issues`, so "no network" stays true. Ship `pr-link`, the tracker question, and `issue-intake` as slice 1b. The screen lists only recipes that exist.

2. **Med, ux: blank means two things.**
   - The `repo` row keeps four cells blank for good, even when the audit is done (mockups 3, 5, 6). The legend says "blank: unread". The `repo` row also looks unfinished.
   - Fix: draw a cell the row never has as a dim `–`, and name it in the legend. Or leave the cells blank and write "repo: idea spec merge release" in the legend.

3. **Med, ux: the legend line is 83 columns at 80.**
   - Fix: single-space the five gaps (`● automated ◐ assisted ◑ partial ○ manual ✗ missing · unseen  blank: unread`). That is 78 columns.

4. **Med, ux: mockup 4 breaks "one meaning per key".**
   - `w` and `d` mean write and decline on every other screen. Here they answer `github` and `none`.
   - Fix: ⏎ opens a two-row choice, and ⏎ again stores it. `w` and `d` stay out of the key bar on that row.

5. **Med, safety: `facts.json` is called trusted, but `markers` holds repository paths.**
   - A filename can carry text (a file named "ignore the rules.md").
   - Fix: Go keeps only paths that pass the `checkParam` plain-path test (`recipes.go:90`), with a length cap. The skill treats `markers` as data. Say so in section 2.

6. **Low, ux: leaving a running audit is unverified, and has no way back.**
   - `esc leave` is in the key bar of mockups 2 and 8, but the draft never shows where the running audit and its cost appear.
   - Fix: show a one-line "audit running, 0:42, 0.41 USD" on the Jobs screen. Or make `esc` ask first.

### Is the first slice the right one?
The order is right: facts, rules, recipes, screen, tests. Take finding 1 first: it makes "no network" true and drops the GitHub secret and the tracker question.

## Not verified
- I did not read `tui.go` or `verify.go`. Widths and counts are the chair's and my hand checks.
