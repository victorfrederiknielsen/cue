## Review of draft v3 (Mara)

**Changes since v2**
1. Slice 1 is read-only on every screen, and `ship-label` is in section 5 only: kept.
2. The "no model" claim is replaced by "the run's only input is an integer and a constant label": kept.
3. The network wording ("the audit has no network; cue asks GitHub once") is in mockup 1: kept. See finding 5 for one term clash.
4. `fills` replaces `To` in the `needs` rule: kept.
5. The `repo` unit has rules (reserved slug, `repo_wide`): kept.
6. `facts.json` has a schema, and `.cue/` is deleted from the snapshot: kept.
7. One `sug` column, and the counts match the lists in all eight mockups: kept. All heights are right. The legend line is 83 columns in mockups 2 to 7 (chair), so it is still wrong (finding 1).
8. Missing screens are added (start, tracker question, `z`, `D`, cancelled audit): kept, with finding 2 on the tracker question and finding 3 on `D`.
9. One `▸` marker, and the unit that follows the cursor gets `›`: kept. `esc` leaves a running audit running: kept, still unverified.

**Findings**

1. **High. The glyph legend is 3 columns too wide at 80** (mockups 2 to 7). Fix: cut the tail `blank: unread` from the legend line. Explain blank in the `?` help. Mockup 7 already says it in its text.

2. **Med. Mockup 4 gives `w` and `d` a second meaning.** `w use github` writes no job, and the detail block says "No job is written yet". Everywhere else `w` writes a job. Fix: make the primary key ⏎ answer, which opens a two-choice form (github or none). Keep `d` as "decline", with `z` to bring it back, as the detail text already says.

3. **Med. `D` appears in no key bar.** Mockup 6 shows the form after `D` is pressed. No mockup shows the written row's key bar before the press, so the user cannot find the key. Fix: add that bar to mockup 6, or to mockup 3's written variant: `⏎ review  D delete job  / filter  esc back  ? keys`.

4. **Med. The first slice puts the riskiest recipe first.** `pr-link` brings in `GH_READ`, the GitHub ask, the tracker question and the repo-wide row. The user cannot try anything until step 4, the screen. Fix: move the screen to step 2. Feed it from `CUE_INIT_FINDINGS` (initcmd.go:87) and the two recipes that exist (`migration-pending`, `release-brief`), then add `spec-gap`. Move `pr-link` and the tracker question to a slice 1b. Mockup 4 then belongs to 1b.

5. **Low. Mockup 1 repeats itself and mixes terms.** The `start` block restates "cannot reach GitHub, any host, or any secret", which the text above it says already, and the detail block should show only what the row does not. It also says "cue does not fetch" and "cue asks GitHub" for different things. Fix: keep one sentence for each in the body, and use "ask" for GitHub only.

6. **Low. Key bar style differs.** Mockup 6 separates keys with `·` and every other mockup uses two spaces. `esc leave` (mockups 2 and 8) and `esc back` are two labels for one key. Fix: use two spaces everywhere. State that `escLabel` (view.go:408) picks the label.

**Is the first slice the right one?** Mostly, but not in this order. The safety work (steps 1, 2 and 5) is right. Move the screen up and defer `pr-link`, as in finding 4.
