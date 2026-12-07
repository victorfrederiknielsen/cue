# Iteration 3, Review of draft v3 (Kenji)

## Changes since v2
1. Slice 1 is read-only, and `ship-label` is rejected until the hold exists: kept.
2. The "no model" claim is replaced by "only an integer and a constant label": kept.
3. Network wording ("cue asks GitHub once, read only"): kept, but see finding 6.
4. `fills` replaces `To` in the `needs` rule: kept. The sample table now agrees (mono drops `test-gap` and `migration-pending`). See finding 4.
5. The `repo` unit has rules (cue writes it, reserved slug, four steps): kept. See finding 3 for its blank cells.
6. `facts.json` schema and the `.cue/` fix: kept, with gaps (finding 5).
7. Mockups: heights are right. The legend line is 83 columns at 80 (the chair measured this).
8. The audit writes after each step: wrong, see finding 1.
9. Caps, default-branch PRs, `docs-links` internal only, one `›` marker: kept.
10. Declined: pre-drawn rows. I accept, since only the audit knows the units. Declined: the `closed_refs_30d` gate. I accept, since `has_issues` gates and the count is evidence.

## Findings
1. **High: writing after each step costs too much.** The Write tool re-emits the whole file each time. mono with 20 units is 160 step records, and 160 whole-file writes cost output tokens that grow quadratically against the 1.50 USD cap. Fix: the audit writes one small part file per step (`out/findings.0007.ndjson`). cue reads the parts in name order and skips a last line that lacks a newline. Output is linear.
2. **Med: the first slice is too large.** `pr-link` needs a read token and `gh` outside the sandbox, which the draft lists as unverified (line 326). The GitHub ask also needs the "no network" rewording. Fix: slice 1 is `spec-gap` and the two existing recipes, with offline facts (the origin remote only, tracker `unseen`, no question row). `pr-link`, the GitHub ask, and mockup 4 become slice 1b.
3. **Med: blank cells have two meanings.** `repo` has no `code`, `check`, `deploy`, or `operate` records, so those cells stay blank after the audit ends (mockup 3). The legend says "blank: unread". Fix: draw cells that a unit can never have as a dim `–`, or end the legend on a finished audit with "blank: not for the repo row". Cut the legend to 80 columns.
4. **Med: `fills` and marker rules are incomplete.** Which states of the `fills` step pass? `partial`, `assisted`, and `unseen` are unclear. Which marker kind does each recipe need (`docs-links` needs `summary`, `migration-pending` needs `migrations`)? Fix: pass `manual`, `missing`, `partial`, `assisted`; reject `automated` and `unseen`. Add `requires: [marker kinds]` per recipe, and Go checks it.
5. **Med: `facts.json` still leaves guesses.** `workflows` has no type (list or count). A `unit` cites a marker, but a marker has no line or quote. Fix: type `workflows` as a list, pretty-print one fact per line, and let a unit cite that line with the marker path as the quote.
6. **Low: two credentials.** The confirm says "with your gh login", but gates read with `GH_READ`. A login may hold write scope. Fix: say cue uses GET on two fixed endpoints, and name which credential.

## Where I still guess
- The `facts.json` key types and the recipe-to-marker mapping.
- The `fills` states.
- Which `repo` steps count as unseen.
- Whether the Write tool replaces a file safely mid-read.

## Is the first slice the right one?
Mostly. Facts, the `repo` rules, `spec-gap`, and the screen are right. Move `pr-link` and the GitHub ask to slice 1b.

Not verified: I did not render the mockups or run anything.
