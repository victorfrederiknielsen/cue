Changes made after round 4:
1. No phantom columns. Each jobs column is as wide as its longest value plus a 2-space gutter. A column appears only when it fits whole: the cost goes first, then the trigger. A test checks that no line ends in "…" at 64, 80 and 110 columns.
2. STATE and WHEN are one column. A healthy job shows when it checks next ("next in 9m"), a running job shows "running", a manual job shows a dim "manual", and the other states are words ("paused", "harness hold").
3. The list has priority over the docked detail block. The block gives up its body lines first, and a list that still does not fit shows a dim "↓ N more".
4. Inbox rows name the thing: a TITLE column from 100 columns up. The reason stays in WHAT, and a "+1" count stays visible when the text is cut.
5. A stuck row is no longer a dead end. Its detail block shows the run's last output, and the key bar offers [L] log.
6. Invalid jobs: one ✗ per problem, and the fix as a dim "→ move it to policy.egress" line under it. The daemon's message puts the fix in parentheses. The inbox counts "+1", not "+2".
7. The help legends are built from the same glyph functions as the screens: Jobs, Items (with the new glyphs) and Inbox. The colour line says "green is active", and the form keys are correct.
8. Done is a dim ✓ (the · glyph is gone), so · is only a separator. Settled item rows (done, dismissed, gone) are dim end to end.
9. The run header counts every kind: "? 1 question · ! 1 stuck"; a done run reads "✓ done · ! 1 stuck".
10. Meta lines are ordered time · tries · source · IDs, so the IDs are cut first. The inbox meta uses the short source "acme/web#1202"; the run screen keeps the full key.
11. The gate log columns are sized to their headers (CHECKED, RESULT), and the times are relative ("5s ago").
12. esc names where it goes: "esc jobs", "esc inbox", "esc review-prs". The inbox badge is dim while the inbox is open.
13. The Runs tab shows a detail block only for a failed run, where it adds the reason.
14. NO_COLOR keeps text attributes: the selected row is reverse video and dim text is faint.
