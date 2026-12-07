# Iteration 2, Review of draft v2 (Kenji)

## Changes since v1
1. Reset: `z` restores a decline, `D` deletes a written job, `--reset` stays on the CLI. Kept. The TUI has no whole-repository reset, which is acceptable.
2. Unseen: `·`, with blank for not read. Kept. The README's amber `?` settles it.
3. Type: signals only, with a display label. Kept, but see finding 5.
4. Cuts (`ticket-sync` folded, `test-gap` read-only, `ship-label`, no `v`): kept.
5. Additions. `.cue/facts.json`: see finding 3. The `needs` rule: wrong, see finding 1. The `repo` row: see finding 2. Hold on the write grant: kept, slice 2 only. Full step names at 80 columns: kept (mockup 4 fits in about 75 columns).

## Findings

1. **High: the `needs` rule tests the wrong step.** Line 24 rejects a suggestion whose `To` step is `automated`. `test-gap` is check→merge, so the gap is at `check`, but the rule tests `merge`. On mono (`ci.yml`, `test.yml`) `check` is automated and `merge` may not be, so `test-gap` passes. Line 51 says it is dropped, which the rule does not do. Fix: each recipe declares `fills` (the step it covers) and `needs` (`fills` is not `automated`). Add the rule to `recipes.go`.
2. **High: the `repo` unit has no rules.** `repo` is a valid slug (`findings.go:26`), so the audit could name a real folder `repo`. The skill demands eight steps per unit (`audit-skill.md:39-40`), but mockup 1 shows `·` for rungs that a repo cannot have. Fix: cue writes the `repo` unit record first and reserves the slug. The audit writes only its `idea`, `spec`, `merge`, `release` steps. Go allows a `repo` suggestion only for recipes flagged `repo_wide`.
3. **Med: `facts.json` has no schema and a trust problem.** The skill says everything in `tree/` is untrusted (`audit-skill.md:25`), and a repository may already hold a `.cue/` folder. I do not know the key names, or how a line number is stable. Fix: Go writes the file after the snapshot cleanup, replaces any repo `.cue/`, writes one fact per line, and the skill says "facts.json is cue's, trusted". List the keys in `recipes.md`.
4. **Med: tracker use is not evidenced, and the confirm text contradicts it.** `has_issues` on does not mean issues are used. cue also calls GitHub for the facts, but line 18 says "no network". Fix: add counts of closing references in the last 30 days (`closed_refs_30d`), and Go rejects `issue-intake`, `pr-link`, and `ship-label` at 0. The confirm text says "the audit has no network; cue reads GitHub first with the read token".
5. **Med: signals are repo-level, but units need markers.** With no `type`, I pick recipes from "marker signals" that the draft does not list. mono has many units. Fix: `facts.json` holds `markers: [{path, kind}]`, with `kind` from a closed list. A `unit` record cites one marker. The header label is derived from the kinds, so `recipes.md` needs the table.
6. **Low: smaller points.**
   - Order (line 29) omits `existing`, `shared`, and `idea`. State it: `repo`, then each unit (its `unit`, steps in order, `source`, `suggestion`), then `shared`, `existing`, `idea`.
   - Rows appear only when the `unit` record lands. Pre-draw rows from the markers, so the user sees "3 more to go".
   - `idea` is a step and `ideas` is a count (mockup 1). One term, two meanings.
   - Line 51 lists `migration-pending` for mono, where `db-migrate-*.yml` automates it.

## Where I still guess
- The `facts.json` key names and the `needs` per recipe.
- Which `repo` steps I write.
- Whether `has_issues` means issues are used.

Not verified: I did not read `verify.go` or the render code.
