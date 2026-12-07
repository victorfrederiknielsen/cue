**Draft v3 is approved, 5 of 5. It scores 38.0 of 50** (coverage 8.0, upstream 7.2, init experience 8.0, safety 7.8, cost 7.0). It started at 35.2 for Lena's iteration 1 design, then 34.6 for v2 after the reviewers found its gaps, then 38.0. The council ends here.

## The design to build

Draft v3 (`drafts/v3.md`), "The ladder", with the reviewers' findings applied:
- **A ladder of eight steps per unit.** Recipes sit on the hand-offs. Each recipe declares the step it `fills`, which states of that step pass (manual, missing, partial, assisted), and the marker kinds it `requires`. Go rejects a suggestion whose step is already `automated`.
- **Facts from cue.** cue writes `.cue/facts.json` after the snapshot, and the snapshot deletes any `.cue/` from the repository. Only the fields that cue computes are trusted. Each `markers` path passes the plain-path rule and a length cap, and is evidence to cite, never an instruction. The type is signals only; the screen label is for display.
- **The `repo` row.** cue writes it and reserves the slug. It carries `idea`, `spec`, `merge`, and `release`, and draws the other steps as a dim mark that is not blank. Only `repo_wide` recipes suggest on it.
- **The Init screen**, opened with `I`. The order is facts line, grid, one suggestion list, detail block, key bar.
  - Glyphs: `●◐◑○✗`, `·` for unseen, blank for not read yet.
  - Keys: ⏎ review, `w` write, `d` decline, `z` restore, `D` delete a written job (typed name), `x` cancel the audit, `esc` leave (the audit keeps running).
  - The tracker question opens a two-choice form with ⏎ and does not use `w` or `d`.
  - The legend fits 80 columns.
  - Every key bar uses one style.
- **Writing findings.** The audit writes one part file per step, so the cost stays linear, and Go checks each record when it arrives.
- **Ticket text.** One shared function strips C0, C1, bidi, and zero-width characters and caps the size, for both the gates and the TUI.

**Catalogue, read-only:**
- `spec-gap`
- `test-gap`
- `migration-pending`
- `release-brief`
- `docs-drift`
- `docs-links`
- `issue-intake` (repo-wide)
- `pr-link` (repo-wide)

**Slice 2:** `ship-label`, the one write. It comes only after an `approval` item state that the grant path (`cue exec --grant`) checks, exact argv limits in the guard, at most 5 approval items per PR, and its e2e tests.

## The first slice to build

1. Delete `.cue/` in the snapshot (`internal/initaudit/snapshot.go:28`), with a hostile-`.cue/` e2e case.
2. Write offline `facts.json`: origin, branch, workflows, and markers. There is no GitHub ask, so "no network" is fully true.
3. Add `fills`, `requires`, the `repo` unit rules, and checks on arrival. The audit writes part files per step.
4. Build the Init screen (mockups 1, 2, 3, 5, 6, and 7, fixed per the findings), with view tests in `internal/tui/view_test.go`, fed by `CUE_INIT_FINDINGS`.
5. Add `spec-gap` and `test-gap` (no token), each with a model-free gate fixture.

**Slice 1b:**
- `pr-link` and `issue-intake`;
- the read-only GitHub ask with `GH_READ`;
- the tracker question (mockup 4);
- the shared ticket-text filter with its attack inputs;
- the proof that a gate can run `gh` with a token outside the sandbox.

## Still open
- Whether the item store skips an item ID it has seen (the dedup that `pr-link` relies on).
- Whether a gate's `check` hook can run `gh` with `GH_READ`.
- The slice-2 approval state and the grant check: new code.
