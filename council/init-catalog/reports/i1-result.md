**Lena's design wins with 3 of 5 votes** (Mara, Tomas, Ada). Lena and Kenji voted for Mara. **Lena is the editor** for iterations 2 and 3: only she revises the design, and every member reviews and scores each draft.

Mara's design has the highest total (36.0 to Lena's 35.2), with an init experience of 8.8. The rule is most votes first; the total only breaks a tie. The voters named three reasons for choosing Lena:
- the fullest catalogue and upstream story;
- keys that all pass the chair's check;
- the clearest guard contract for a write.

They want Mara's screens and her `facts.json` carried into it.

**What the editor's draft v2 must carry:**
- **From the feedback, agreed by all:**
  - No suggestion is shown before Go checks it.
  - No write in slice 1.
  - A grid, then one suggestion list, then the detail block.
  - The keys `I`, ⏎, `w`, `d`, and `x`.
  - On a cancelled audit, steps that were not read stay blank.
- **Ada's hold on the write grant.** cue withholds `GH_WRITE` until the item is approved, and a test shows that a run that skips the question cannot post. The guard limits each write's argv: only one verb, `-R` equal to origin, the number equal to the item key, `gh api` denied.
- **The one write (slice 2)** is an integer write with a fixed label from an enum, not a comment. The issue number comes only from GitHub's same-repo closing references of a merged PR. A typed repo name confirms it (Mara).
- **From Mara:** `.cue/facts.json` in the snapshot, so the audit can cite cue's facts with the existing check, and her mockups as the base of the screen.
- **From Kenji:** the `needs` rule, so Go rejects a suggestion on an `automated` rung, and a repo-level row for repo-wide suggestions.
- **From Tomas:** fold `ticket-sync` into `pr-link`. Replace `check-main`, which runs tests, with a read-only gap report, unless the draft argues for a fenced test run.

**Still open, for the editor to decide and the members to review:**
- the reset key (`z` or `D`);
- the glyph for an unseen step (`?` or `·`);
- the repository type as signals only, or as a display-only field that Go checks.

| Design | Coverage | Upstream | Init experience | Safety | Cost | Total /50 | Votes |
|---|---|---|---|---|---|---|---|
| Lena | 7.6 | 7.6 | 6.6 | 7.2 | 6.2 | 35.2 | 3 |
| Mara | 7.0 | 6.8 | 8.8 | 6.8 | 6.6 | 36.0 | 2 |
| Kenji | 7.4 | 7.0 | 5.8 | 7.4 | 6.6 | 34.2 | 0 |
| Tomas | 7.0 | 6.0 | 5.8 | 6.2 | 6.8 | 31.8 | 0 |
| Ada | 5.0 | 5.8 | 4.8 | 7.6 | 5.6 | 28.8 | 0 |
