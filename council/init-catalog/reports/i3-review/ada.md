# Ada, Iteration 3 Review of draft v3 (Lena)

## Changes since v2
1. `ship-label` out of every slice-1 mockup, Go rejects it: kept. I found no write, token, or network on mockups 1 to 8. `w` writes a job file only.
2. The true claim about the run (integer plus a constant label): kept (section 5).
3. Network wording: better, but see finding 2.
4. `fills` replaces `To`: kept. Mono's sample row now agrees with the rule.
5. `repo` unit rules (reserved slug, `repo_wide`): kept.
6. `facts.json` schema and the `.cue/` fix: kept, but see finding 1.
7. Seven 80x24 screens plus one 100x30: kept. The chair measured the legend line at 83 columns. Fix that line.
8. The audit writes after each step: kept (unverified).
9. Gate caps: partly kept (finding 3). Default-branch rule, `GH_READ` without Contents, internal links only: kept.

## Findings

1. **High. `facts.json` mixes cue's facts with repository text, and calls all of it trusted (v3:32).** `markers[].path` is a file name from the repository. `origin` comes from `.git/config`. A hostile file name can carry a prompt.
   **Fix:** Trust only fields that cue computes (`origin` after the regex, `branch`, `tracker`, `has_issues`, counts). Validate each `markers` path with the plain-path rule (`internal/initaudit/recipes.go:90`) and a length cap. Tell the skill that markers are evidence to cite, not instructions.

2. **Med. The GitHub ask uses "your gh login" (v3:87) and "once".** A login is a broad token, not `GH_READ`. The ask is two or more calls (`has_issues`, closing references).
   **Fix:** Use `GH_READ` if it exists, and say which scope the ask uses. Write "cue asks GitHub, read only, for two counts". The CLI sends nothing from the repository.

3. **Med. The gate caps miss common tricks.** "Strips control characters" (v3:40) may not cover C1 (`0x9b`), bidi overrides (U+202E), or zero-width characters. A 4 KB body per item has no total cap. The run's own output also reaches the inbox.
   **Fix:** Strip C0, C1, bidi, and zero-width, with one shared function for the gate and the TUI. Cap the item total. Attack inputs: ESC `[2J` in a title, U+202E in a body.

4. **Med. Slice 2 `max_items: 1` does not cap confirms.** In the listen job it is items per run (`contrib/dev-listen/listen-team-review.yaml:90`). A PR that closes 30 issues raises 30 confirms. The label `cue/shipped` must already exist, and no step creates it.
   **Fix:** The gate emits at most 5 approval items per PR and names the rest in the title. The `--show` text says "create the label first". Item id `issue:<repo>#<n>`, so the guard binds `<n>` to a defined key.

5. **Med. The hold's place is vague (v3:306).** "No `GH_WRITE` until `y`" has no mechanism.
   **Fix:** Check the item's state in the grant path (`cue exec --grant`, `README.md:119`), and refuse the grant otherwise. Test: a run that never asks still gets a denied grant. Mark the grant path unverified.

6. **Low. Mockup 4 gives `w` and `d` a second meaning** ("use github", "no tracker", v3:182). A mis-press of `d` hides two recipes.
   **Fix:** Use `j/k` and ⏎ to choose, with a confirm line. Keep `w` and `d` for the suggestion list.

## Is the first slice right?
Yes, with one change. Step 1 (`.cue/` deletion) is a safety fix that stands alone, so build it first. `pr-link` depends on an unverified path: a gate running `gh` with a token outside the sandbox. Prove that in step 3 before the screen. Move the hostile-PR-title test from step 5 to step 3, beside the gate fixture.

## Not verified
- Whether the grant path can read item state.
- Whether the audit run can write `.cue/facts.json`, or only read it.
