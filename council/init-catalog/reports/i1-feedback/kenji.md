# Iteration 1, Feedback (Kenji)

## Per design

**Tomas.**
- Strongest: Go lists signals in `inventory.json` and maps them to candidate recipes. I pick from a short list and cite a file, so I guess less.
- Problem: `check-run` runs repo tests, which breaks "read-only first". The keys `y n r c` clash with tui.go (chair check). Fix: replace `check-run` with a read-only gap report like my `test-gap`. Use `⏎ d z x`.
- Problem: he writes the file after each step, but the skill writes it after each unit (`audit-skill.md:78-80`). Fix: keep unit granularity.
- I would guess: which signals count as "type" (no closed list), and the tracker (Linear is `unseen` with a question).

**Lena.**
- Strongest: a closed `type` list, and a rule that each recipe still needs cited evidence.
- Problem: her audit emits a `facts` record. cue collected those facts, so I would be copying values I cannot verify. Fix: cue writes facts. I emit no `facts` record.
- Problem: `ticket-sync` is labelled merge to operate, but `operate` is production watching. Fix: label it merge to release. `check-main` runs tests, as in Tomas.
- I would guess: whether issues are in use (she says so, `issue-intake` assumes GitHub Issues).

**Mara.**
- Strongest: Go writes `.cue/facts.json` into the snapshot, so I can cite facts with the existing path/line/quote check (verify.go:73-83). This removes my guess about citing `inventory.json`. Checking each suggestion on arrival leaves no "unchecked" state.
- Problem: "at the end, any blank cell becomes `·`". After a cancelled or failed audit, that shows `unseen` for steps nobody read. Fix: on cancel or failure, keep blank.
- Problem: `issue-label` takes a `{issue, label}` verdict from the read run. That verdict is model output after reading hostile text. Fix: the gate parses the integer (`Closes #n`) and the label is fixed. Keep the typed repo-name confirm.
- I would guess: which signal names each recipe wants. `recipes.md` must list them.

**Ada.**
- Strongest: the model never holds a write token. A hostile-body refusal test list sits in `attacks_test.go`.
- Problem: `signals` on a unit record is an open list with no vocabulary. Fix: a closed list from Go. `?` means "unchecked" in her screen but "unseen" elsewhere, and `i s R` clash. Fix: no unchecked state, and `⏎ d z x`.
- Problem: `issue-comment` relies on an inbox draft hold and a gate hook that she did not verify. Fix: use the integer label first.
- I would guess: her signal names, and `spec-gap` on gitbook `SUMMARY.md`.

## My position on the chair's table

- **Type.** Go computes signals into facts. The audit writes `type` on `unit` from a closed list, and Go rejects a `type` with no marker. The TUI needs `type` to draw.
- **The one write.** Integers and a fixed label, with a typed repo-name confirm (`ship-label` or `issue-label`). Free text, as in `pr-ticket-comment`, `link-comment`, and `issue-comment`, comes after the guard limit exists (Ada's own out-of-scope line).
- **Before a step.** `·` is not reached, `?` is unseen and violet (`README.md:139`). Mara's blank and Ada's `–` lose that match.
- **Unchecked.** Never shown. cue re-checks the whole file each poll.
- **Layout.** I have no strong view. All five designs need a repo-level row. `suggestion` today requires a known unit (`findings.go:184`), so `idea-triage` and `pr-review` need an optional unit or a `repo` unit. This is a shared gap.
- **Keys.** `I`, `⏎`, `d`, `z`, `x`. Reject `y n r c i s R`. Mara's `D` for reset clashes with `D` delete (`tui.go:949`), so I prefer `z`.

Not verified: I did not run anything, and I did not read `verify.go`.
