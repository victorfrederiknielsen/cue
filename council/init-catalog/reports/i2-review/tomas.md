## Review of v2 (Tomas)

### Changes since v1
1. **Reset key:** kept. `z` restores and `D` deletes one written job. `cue init --reset` (whole repository) has no key on the screen. Say so in the key section.
2. **Unseen glyph:** kept. `·` is unseen and blank is not read. This matches `initcmd.go:189`.
3. **Type:** kept. There are signals only, and the label is for display.
4. **Cuts:** kept. `ticket-sync` is folded into `pr-link`, `test-gap` replaces `check-main`, and `ship-label` replaces `link-comment`.
5. **Additions:** `.cue/facts.json`, `needs`, `docs-links`, and full step names are kept. The `repo` row and Ada's hold are still wrong or unbuilt (findings 4 and 5).
6. **Declines:** kept, and the reasons hold.

### Findings

1. **High, safety: the confirmation text is false.** The draft promises "no network, no secrets" (story, mockups), but `.cue/facts.json` carries `has_issues`. Go gets that over the network with your `gh` token, before the run. Fix: either drop `has_issues` and let the `issue-intake` gate find out at run time, or word the confirmation as "the audit has no network; cue asks GitHub once (read only) before it starts".

2. **High, ux: two required screens have no mockup.** Outcome 5 needs the start confirmation. The draft also says the screen asks "github or none" when the tracker is `unseen`. Neither has a mockup or a key, and `n` is bound. Fix: add one 80x24 mockup of the confirmation, and one of the tracker question. The question can be a facts-line row that ⏎ opens, with a two-item list.

3. **Med, ux: partly filled rows need a prompt change.** Mockups 1 and 4 show `audio` and `studio` with half their cells filled. The audit writes the file after each unit (`audit-skill.md:78-80`). Fix: change that line to "after each step", or redraw the mockups with whole rows only.

4. **Med, coverage: the `repo` row is undefined.** The audit defines a unit as a part that deploys (`audit-skill.md:34`), and `suggestion` needs a known unit (`findings.go:184`). The mockups give `repo` all eight steps. `needs` checks the `To` step, which is `merge` for `pr-link`. Fix: say which steps a `repo` row carries (`idea`, `spec`, `merge`; the others `·`), and add the record kind that creates it.

5. **Med, safety: a slice-2 write appears in slice-1 mockups.** Mockups 2 and 5 list `ship-label:repo` as selectable with `w`. The draft says slice 1 writes nothing, and the approval hold does not exist yet. Fix: hide the row until slice 2, or show it as "needs slice 2" with no `w` in the key bar.

6. **Low, ux and cost: small inconsistencies.**
   - Mockups 2 and 5 draw `▸` on a grid row and on a suggestion row. Say the grid mark follows the suggestion cursor.
   - The 100-column grid ends in `ideas`, and the 80-column grid ends in `sug`. Pick one.
   - The catalogue has 9 recipes against outcome 1's "about 6 to 8". Name the slice-1 set.

## Not verified
- I did not read `verify.go` or `tui.go`.
- Widths are my hand counts. The 80-column grid header is about 73 characters, and the legend line is about 79.
