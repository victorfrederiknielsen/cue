**Draft v2: 0 of 5 approve. The mean is 34.6 of 50** (coverage 7.4, upstream 7.2, init experience 7.0, safety 6.2, cost 6.8). Every member calls the decisions of v2 sound and the fixes small:
- the keys `z` and `D`;
- `·` for unseen and blank for not read yet;
- the type as signals only.

**The blocker, named by all five:** `ship-label` appears with `w` on the slice-1 screens, but slice 1 writes nothing and the approval hold does not exist.

**What draft v3 must fix:**
1. **Slice 1 is read-only on every screen.** Remove `ship-label` from the slice-1 mockups, and let Go reject it until the hold exists. Describe slice 2 as its own section, with the hold, the guard limits, and their tests. Write the true claim: "the run's only input is an integer and a constant label", not "no model".
2. **Say the network truth.** For example: "the audit has no network; cue asks GitHub once, read only, before it starts". Or drop the GitHub facts.
3. **A `fills` step per recipe.** Go rejects a suggestion whose `fills` step is `automated`. Then `test-gap` is dropped on mono, and the sample table agrees with the rule.
4. **Rules for the `repo` unit.** cue writes it and reserves the slug. The draft names the steps it carries. Recipes flagged as repo-wide may suggest on it.
5. **A `facts.json` schema.** List its keys, including `markers: [{path, kind}]` with kinds from a closed list. Go writes it after the snapshot, replacing any `.cue/` from the repository, and the skill says it is cue's and trusted.
6. **The missing screens, at 80x24:** the start confirmation, the tracker question, `z` on a declined row, `D` on a written row, and a cancelled audit. Each mockup must be the stated height, with the key bar on the last line and no line over its width. Use one count column, `sug`, at both widths, with counts that add up.
7. **Smaller points:**
   - Ticket text is capped, and control characters are stripped.
   - Only PRs merged into the default branch count.
   - `docs-links` checks internal links only.
   - `GH_READ` has no Contents scope.
   - Name the slice-1 recipe set, and state the record order.

Iteration 3 is the last. The editor's draft v3 ends with the first slice to build. The chair also found that `SettingsFiles` (`internal/initaudit/snapshot.go:28`) does not delete a repository's `.cue/`. That is a fix to existing code, for the first slice.
