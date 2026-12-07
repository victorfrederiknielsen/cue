## Meeting 0, Ratify (Kenji)

**AMEND**

1. **Who has it, 2nd bullet:** fix the source. I searched only mono's `.github/` and `CLAUDE.md`, not `.context/`, so write "no Linear reference found in mono's `.github/` or `CLAUDE.md`; `.context/` not searched".
2. **Outcomes, item 2:** add "A tracker is named only from a cited file or from a fact that cue collected (for example the `origin` remote, as at `setplanner/.git/config:9`). Otherwise it is `unseen` and the user is asked." This keeps the no-guess rule testable.
3. **Open questions, item 8:** add "Go checks each record when it is read (`ReadFindings`), but a suggestion's parameters are checked only after the whole file (`recipes.go:120`). Does the screen show a suggestion as 'unchecked' until it passes?"

Not verified: I did not check the Statement's claims about the plain scroll and the `recipe:unit` keys (`initcmd.go:171-254`). I did not read the other frames in `reports/m0-frame/`.
