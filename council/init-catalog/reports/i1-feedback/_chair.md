The feedback settled most of the differences in the chair's table:

| Point | Where the council stands now |
|---|---|
| Unchecked suggestions | **5 of 5: never shown.** Go checks each suggestion when it arrives, because the snapshot exists before the run. A failure counts in "Rejected". Ada adds: check it again at select, when `Render` proves the refusals. |
| Slice 1 writes | **5 of 5: none.** The first write comes in slice 2. |
| The one write | **An integer write with a fixed label ranks first** (Kenji's `ship-label`; Mara's `issue-label` with fixes). Comments come later, and model-written text comes last. Fixes: take the issue number only from GitHub's same-repo closing references of a merged PR, never from PR body text; the label is a fixed enum. |
| Layout | **A grid, then one suggestion list, then the detail block** (all but Kenji). Kenji's child rows overflow on mono. Mara's "just landed" block is contested, because it takes the bottom slot that belongs to the detail block. A repo-level row is needed for repo-wide suggestions (Kenji: `suggestion` requires a known unit today, `findings.go:184`). |
| Keys | **`I` opens, ⏎ shows, `w` writes, `d` declines, `x` cancels the audit.** Reset is split: `z` (Lena, Kenji, Tomas, Ada) or `D` (Mara). Mara argues that reset deletes, so it belongs on the delete key. The others say `D` already means delete a job. |
| Type | **Still split.** Signals only (Tomas, Mara), a display-only field that Go checks (Ada, Kenji), or a closed-list field (Lena, Kenji). All agree that a policy never depends on a type the LLM asserted. |
| The unseen glyph | **Split.** `·` is not reached and `?` is unseen (Lena, Kenji, Tomas, Ada). Mara uses blank for not reached and `·` for unseen, because the README already gives an amber `?` to a job that asks you. The chair confirmed that meaning in the README. |

**Ada's cross-cutting finding.** The guard sees a call, not an answer. Every design lets the skill enforce "ask, then write", so a hostile ticket could talk the skill out of asking. cue itself must withhold the write grant until the item is approved, and a test must show that a run that skips the question still cannot post. The chair confirmed her references: `checkRepo` (`internal/guard/bash.go:219`) binds only the repo, and `countEgress` (`guard.go:145-164`) caps calls per item with `ctx.CurrentItem`.

**Smaller points:**
- Fold `ticket-sync` into `pr-link` (Tomas).
- `check-run` and `check-main` run the repository's tests, which is not read-only. Use a gap report such as `test-gap` instead (Kenji).
- On a cancelled audit, steps that were not read stay blank, not `·` (Kenji).
- Ada's catalogue lacks check and docs recipes (Lena, Tomas).
