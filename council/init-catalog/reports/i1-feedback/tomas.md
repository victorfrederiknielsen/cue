# Feedback (Tomas)

## Per design

**Lena.**
- Strongest: a fixed record order (`facts`, `type`, `unit`, 8 `step`, ...), and a detail block that shows "cue guard test: 6 of 6 proven". Her write guard names exact argv: only `gh issue comment`, `-R` equal to `origin`, number equal to the item key.
- Problem: 9 recipes. `ticket-sync` (merge→operate) and `pr-link` both check PR↔issue links, and `operate` is not a hand-off that a merge serves.
- Fix: fold `ticket-sync` into `pr-link` (PRs with no issue, and issues whose PR merged). That leaves 8.

**Mara.**
- Strongest: `.cue/facts.json` in the snapshot, so `origin` is cited through the existing evidence check. Also `CheckSuggestion` per record, which removes "unchecked". Also type-the-repo-name to confirm a write.
- Problem: `issue-label` takes a verdict that `issue-triage` produced after reading issue text. A model that read untrusted text then steers a label on a real issue, although mockup 3 says "never reads issue text".
- Fix: take integers from Go parsing (as Kenji's `ship-label` does), or state in `--show` that the label comes from a model verdict.

**Kenji.**
- Strongest: Go rejects a suggestion whose rung is already `automated` (a `needs` field per recipe). This moves `audit-skill.md:70-71` from prompt to code. The `upstream` fact is a no-model collection.
- Problem: unit rows each followed by their suggestions. mono has many units, so 80x24 fills before the detail block fits.
- Fix: grid, then one suggestion list. The grid selects units, and the list follows the selected unit.

**Ada.**
- Strongest: the refusal-test list. It covers a hostile body, `--repo evil/x`, `gh api`, a second comment, `--hostname`, and an assert that the read job's rendered policy holds no egress rule.
- Problem: `issue-comment` posts model-written `draft.md` to other people. Issue text steers the draft, and the human read is the only barrier (her own "not verified" says the guard cannot enforce the order). The catalogue also gives cue-init only 2 recipes, and nothing at `check` or docs.
- Fix: post a Go-template body of numbers and fixed words. Add check and docs recipes.

## Positions on the chair's table

- **Type: signals, no `type` field.** Go derives the screen label from a signals table, so a closed type list cannot become a recipe-per-type backdoor.
- **The one write: integers only, no model verdict in the chain.** I rank Kenji's `ship-label` and Lena's `link-comment` (and my own comment) above Mara's `issue-label`, and all of them above Ada's `issue-comment`. Slice 2 only.
- **Before a step is read: `·` is not reached, `?` is unseen** (three designs agree). Ada's `?` for unchecked clashes with it: one glyph, one meaning.
- **Unchecked suggestions: never shown.** I withdraw my "one frame". The snapshot exists before the run (`recipes.go:62`), so each record can be checked on arrival. A failure goes to a `Rejected` line.
- **Layout: grid, then suggestions, detail block last.** Drop Mara's "just landed" block at 80x24, because it takes the bottom slot that the TUI rules give to the detail block.
- **Keys: concede mine** (`n`, `c`, `r` are bound). Take Lena's set: `I` open, `v` or `enter` show, `w` write, `d` decline, `z` reset, `x` cancel audit. Mara's `D` for reset collides with delete, so use `z`.

## Not verified
- I read the four stories and the chair's key check. I did not read `tui.go` myself.
