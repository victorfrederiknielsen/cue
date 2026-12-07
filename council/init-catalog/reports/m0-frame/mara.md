## Mara, init experience: Meeting 0, Frame

**Problem.** `cue init <folder>` follows its audit in a plain scroll. It prints one line of counts that is rewritten when they change (`progress`, internal/cli/initcmd.go:171-186). The grid of units and steps appears only after the run ends (`printAudit`, initcmd.go:194-254). Choosing a suggestion then means typing `--show`, `--select` and `--decline` with `recipe:unit` keys (initcmd.go:39-45). There is no live timeline, no key bar and no detail block, and no way to pick from a list.

**Who has it.** A developer or small team that runs `cue init` on a GitHub repository and must decide which jobs to write. The audit takes minutes and costs up to 1.50 USD (initcmd.go:76, :133). The wait is silent, and the choice happens in a different tool from the TUI.

**Good outcome.** The user opens the TUI Init screen and sees each unit's eight steps (`idea` to `operate`) fill in as findings arrive. Glyphs for step state exist already (initcmd.go:188-190). The user selects a suggestion, reads what it does, touches and refuses in the detail block, and then selects, declines or resets it with one key each. Every key and glyph has one meaning (README "The TUI", lines 127-143). It works at 100x30 and 80x24. New glyphs must not clash with the existing semantic colours and glyphs (README:138-139).

**Out of scope.** Merges or deploys without a human, a web UI, other harnesses (brief.md:48), recipe contents, and tracker policy. I judge only what the user sees.

**Questions the design must answer.**
1. **Layout.** How do eight steps per unit and many units fit in 80 columns? A column that does not fit must drop out whole, and the detail block stays at the bottom (README:140-141). Does the Init screen use the Jobs/Runs tab pattern (view.go:187-211) or its own screen?
2. **Live fill-in.** What does a step show while the audit has not reached it, as opposed to `unseen` or `missing`? Which finding fields must Kenji's NDJSON carry for the screen? Today the records have only unit, step, state, recipe, handoff and evidence (findings.go:50-52).
3. **Keys.** Which single keys mean show, select, decline and reset, with no clash with existing ones (`n c p u h e D d R L`, view.go:187-290)? A reset must be confirmed. How are "declined before", "recipe changed" and "written, edited by you" shown (initcmd.go:221-233) without noise?
