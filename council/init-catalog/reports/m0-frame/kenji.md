## Meeting 0, Frame (Kenji, auditing agent)

**Problem.** The audit knows only two recipes, both merge-to-deploy or merge-to-release (`internal/initaudit/recipes.go:33-55`), and it has no step that finds the repository type or the upstream tracker. The `idea` and `spec` steps exist, but they only record a state with evidence (`assets/audit-skill.md:42-51`), and no recipe uses them.

**Who has it.** A developer or small team on GitHub who runs `cue init`, and me, the LLM that must pick recipes from files alone, with no network (`audit-skill.md:108`).

**Good outcome.** Each repository type gets the few recipes worth having. Each pick rests on a cited file. Where I cannot tell, I write `unseen` and not a guess. The TUI draws each finding as it lands. The tracker is named in a record, never guessed.

**By-hand recognition.**
- setplanner: the type is clear from `package.json`, three `wrangler.jsonc` files, and `docs/design/*.md`. Upstream is a guess. The origin is `github.com/victorfrederiknielsen/setplanner` (`.git/config:9`), but nothing in the tree says issues are used. Specs are clear.
- cue-init: a Go CLI, from `go.mod` and `AGENTS.md`.
- acmecorp/mono: a Go monorepo with 19 workflows. I found no Linear or ticket reference in `.github` or `CLAUDE.md`, so I would guess its upstream.
- gitbook: a docs site, from `.gitbook.yaml` and `SUMMARY.md`. It has no workflows. Deploy is hosted and unseen.

The type is the easy part. Tracker location is the weak part. The snapshot holds tracked files only, so the audit cannot see Issues or Linear.

**Out of scope.** Deploys or merges without a human, a web UI, and harnesses other than Claude Code (`brief.md:48`).

**Three questions.**
1. **Evidence.** Which new evidence lets me name the type and the upstream without guessing (a `kind` record, or `inventory.json` facts from cue)? Today `Kinds` has no type or tracker record (`findings.go:24`).
2. **Parameters.** Can a recipe take a tracker or a repo as a typed parameter? `checkParam` accepts only a glob, a path, or a branch that exists in the snapshot (`recipes.go:89-111`). A tracker is neither.
3. **Live drawing.** What must each record carry for the TUI to draw it live? It needs a unit's type and a step's evidence, and a record needs an order guarantee. A record that names a unit is rejected if it comes before that unit (`findings.go:82-83`), and a bad suggestion is dropped only after the whole file is read (`recipes.go:120`).
