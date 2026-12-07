# Ada, Iteration 2 Review of draft v2 (Lena)

## Changes since iteration 1
1. Reset key: `z` undoes a decline, `D` deletes a written job with a typed name. Kept. The confirm must name the job and list its files.
2. Glyphs: `·` unseen, blank not read. Kept. A blank never reads as safe.
3. Type: signals only, display label only. Kept, if no `needs` rule reads the label.
4. Cuts: `ticket-sync` folded, `test-gap`, `ship-label`. Kept. `ship-label` still has the findings below.
5. Additions: `facts.json`, `needs`, `repo` row, write hold. Kept, except the hold, which does not exist (finding 1).
6. Declined items (`issue-comment`, `issue-label`): agree.

## Findings

1. **High. Slice 1 is not read-only on the screen.** Mockups 2 and 5 list `ship-label:repo` as `new`, with `w` offered. Its hold is "Not verified" (v2:225). The draft never says what slice 1 does with that row.
   **Fix:** Go rejects `ship-label` into "Rejected" with the reason "needs a write hold" until the hold ships. Remove it from the slice-1 mockups.

2. **High. The hold and the guard limit are both unbuilt, and the draft contradicts itself.** The mockup says "It has no model" (v2:126), but the mechanism gives "the run's argv" (v2:26). A run with a model means the guard is the control. `checkRepo` binds only the repo (`bash.go:219-259`).
   **Fix:** Choose one. If a run exists, build these limits before the recipe ships: `<n>` equals the item key, one flag (`--add-label cue/shipped`), no `--body`, `--title`, `--add-assignee`, `--remove-label`, or second number, and `-R` equals origin. Put each as an attack input in `internal/guard/attacks_test.go`. Withhold `GH_WRITE` in the daemon, not in the skill.

3. **Med. The `Proof` line overclaims.** `Render` proves only the refused commands, at select (`render.go:152-173`). "A run that skips the question cannot post" is an e2e result, not a `--show` check (v2:137, 214).
   **Fix:** `--show` lists only the refusals that `Render` decided. The skip test lives in `test/init-e2e.sh`.

4. **Med. Closing references are partly stranger-written.** GitHub parses them from the PR body, so a merged PR can name any issue in the repo.
   **Fix:** The gate takes a reference only when the PR merged into the default branch (from `facts.json`) and GitHub shows the issue closed by it. The inbox shows the title. Set `max_items` so one PR cannot raise dozens of confirms.

5. **Med. Ticket text reaches the TUI and the inbox unfiltered.** v1's 4 KB body cap is gone. A title can carry ANSI escapes or `@mentions`.
   **Fix:** The gate caps each body, strips control characters from titles, and tests that. The rendered read policy has no egress, hosts, or env, and `Render` asserts it.

6. **Low. Facts and tokens.**
   - `origin` comes from `.git/config`. Validate `^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$` on host `github.com`, and compare it again at select.
   - `GH_READ` lists Contents read (v2:27), which the gates do not need (the `git` mirror serves code). Drop it.
   - `docs-links` ("broken links") needs the network for external URLs, and the run has none. State "internal links only".

## Slice 1 verdict
Truly read-only only if finding 1 holds. The run has no token, no hosts, and the token lives in the gate. The recipe code that applies this is unverified.

## Not verified
- Whether a gate `check` can run `gh` with `GH_READ` outside the sandbox.
- How the item key is shaped (`pr:<n>@<sha>`) against the guard's `<n>` binding.
