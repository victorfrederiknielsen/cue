All five members named their design "ladder", without reading each other. Every unit gets eight rungs, recipes sit on the hand-offs, and the screen fills the rungs as findings land. The designs share most of their safety rules: the gate holds the read token, the run has no network, `policy.repos` comes from `git remote origin` and never from the audit, `gh api` stays refused, and the one write is a separate job that waits for a human. To tell them apart, this report calls each design by its author.

**Where they differ:**

| Point | Tomas | Lena | Mara | Kenji | Ada |
|---|---|---|---|---|---|
| Type | signals in the inventory | a `type` record per unit | signals; Go writes `.cue/facts.json` into the snapshot, so facts can be cited | a `type` field on `unit` | signals on the unit record |
| The one write | `pr-ticket-comment`, a body from a Go template | `link-comment` (slice 2), fixed text | `issue-label`, a fixed enum label; you type the repo name to confirm | `ship-label`, integers only | `issue-comment`, a draft that you approve, posted by a gate hook |
| Before a step is read | `·`; `?` means unseen | `·`; `?` means unseen | blank; `·` means unseen | `·`; `?` means unseen (violet) | `·`; `–` means unseen |
| Unchecked suggestions | shown for one frame | until the line passes | never shown (checked on arrival) | never shown (re-checked at each poll) | `?` until checked |
| Layout | grid, then suggestions | grid, then suggestions | grid, suggestions, and a "just landed" block | one list, with suggestions under each unit | grid, then suggestions |
| Keys | ⏎ y n r c | I v w d z x | I ⏎ w d D x / | ⏎ d z x | i ⏎ s d R x |

**The chair checked the keys** in `internal/tui/tui.go`. `i` (Inbox, line 720), `s` (Stats, 725), `n` (831), `c` (865), `D` (delete, 949), `x` (cancel a run, 980), `R` (retry, 990), `d` (dismiss, 996), and `r` (1006) are bound. `I`, `v`, `w`, and `z` are free. Ada's `i`, `s`, and `R` and Tomas's `n`, `c`, and `r` clash with existing keys. Lena's, Mara's, and Kenji's keys keep each key's existing meaning: `x` cancels, `d` puts away, and `D` deletes.

**Catalogue overlap:** `spec-gap`, `migration-pending`, and `release-brief` appear in all five designs. A PR-to-issue link check appears in four. The designs differ on `check-run`/`check-main` (Tomas, Lena), `test-gap` (Kenji), `docs-links` (Mara), `ops-digest` (Ada), and `ticket-sync` (Lena).
