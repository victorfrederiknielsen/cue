## Iteration 1 Feedback (Lena)

### Per design

**Tomas**
- Strongest: the audit writes after each step, not each unit, so a row fills left to right. Go also maps inventory signals to candidate recipes (his section 2, items 2 and 8).
- Problem: his keys `n`, `c`, and `r` clash with the TUI (chair's check). His `pr-ticket-comment` comments on unlinked PRs with `max_egress: 3`, which is too wide for a write that reaches people.
- Fix: use `⏎ w d z x`. Set `max_egress` to 1 and take the PR number from the item key. Better still, swap the comment for a fixed label (see "The one write" below).

**Mara**
- Strongest: Go writes `.cue/facts.json` into the snapshot, so the existing citation check (`verify.go`) can cite origin and tracker facts. She also runs `CheckSuggestion` per record, so no unchecked state exists. The type-the-repo-name confirm is a good write gate.
- Problem: `D` for reset clashes with delete, which the chair confirmed at `tui.go:949`. Her `issue-label` takes its number and label from `issue-triage`'s verdict, which is a model output derived from untrusted issue text.
- Fix: reset is `z`. The gate validates that the number is in its own fetched open-issue list. Go sets the label from the gate's rule, not from the model.

**Kenji**
- Strongest: the `needs` rule on step states, where Go rejects a suggestion on an `automated` rung. He also detects the tracker with no model, from the `origin` remote and a count of `ENG-123` or `#n` in commit subjects.
- Problem: `ship-label` takes `Closes #n` from the PR body, so a hostile PR can label any issue. His one list with child rows under each unit has no home for repo-level suggestions, and it scrolls badly on mono.
- Fix: take the issue number only from GitHub's closing references of a merged PR. Add a `repo` pseudo-unit row, or keep a separate suggestion list.

**Ada**
- Strongest: the model writes only `draft.md`, a gate hook posts it, and the refusal tests are listed (hostile body, `--repo evil/x`, `--hostname`, a second comment, no egress on the read job). She also noticed that `checkRepo` limits neither method nor path (`internal/guard/bash.go:219-259`).
- Problem: `i`, `s`, and `R` clash with the TUI. `–` (unseen) is too close to `-` (declined) and `--` on one screen, which breaks one meaning per glyph. Her catalogue has no check or docs recipe, so cue-init, hclconfig, and gitbook get almost nothing.
- Fix: use `⏎ w d z x`, `?` for unseen, and add `check-main` and `docs-drift`.

### Chair's table
- **Type.** A closed-list `type` field on `unit` (Kenji), not a separate record as in my design, because it costs less. Go lists marker signals in the inventory, and the audit cites one. I concede the extra record.
- **The one write.** Slice 1 has no write. Slice 2 is `issue-label` with a fixed enum label (Mara and Kenji), not my `link-comment`. A comment carries text to other people. Use Mara's typed-repo confirm and Ada's refusal list.
- **Before a step.** `·` means not reached and `?` means unseen (four of five designs). Ada's `–` is out.
- **Unchecked suggestions.** Never shown. The snapshot exists before the run, so Go checks each line on arrival (Mara and Kenji). I concede my "until the line passes".
- **Layout.** A grid, then a suggestion list. Reject Kenji's child rows and Mara's "just landed" block, which costs 4 lines at 80x24.
- **Keys.** `I`, `⏎` show, `w`, `d`, `z`, and `x`. Drop `v`, because `⏎` already shows. Reject `D`, `R`, `s`, `i`, `n`, `c`, and `r`.
