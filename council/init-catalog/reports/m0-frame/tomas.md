## Tomas, Meeting 0, Frame

**Problem.** `cue init` offers only two read-only recipes, `migration-pending` and `release-brief`. Both serve merge→deploy or merge→release, and both fit a database-backed serverless unit (`internal/initaudit/recipes.go:33-55`). Most repository types, and every step before `merge` and after `deploy`, get nothing.

**Who.** A developer or small team that automates a GitHub repository with cue. Examples: setplanner (a PWA and three Workers, D1 migrations, 22 design docs in `docs/design/`, no CI, three `wrangler.jsonc` files), cue-init (a Go CLI), and the acmecorp repos.

**Good outcome.**
- A catalogue of about 6-8 recipes, not one per repository type. A recipe is keyed to a hand-off (`From`/`To`), not to a type.
- Each recipe has one fixed sentence (`Does`), typed params that `CheckSuggestion` verifies (`recipes.go:62-111`), and a gate that a test runs without a model.
- Each repository type gets a short list. For example: a Worker gets migration and release recipes; a Go CLI gets a release recipe and a `check` recipe; a docs site gets a link or build check and a spec-to-ticket recipe; a library gets a changelog recipe.

**Out of scope.** Deploys or merges without a human, a web UI, harnesses other than Claude Code (`brief.md:48-49`). Also out: a recipe per repository type, and free-form YAML from the LLM.

**3 questions the design must answer.**
1. Which recipes cover each hand-off (`idea spec code check merge release deploy operate`), and which hand-offs can the catalogue leave to humans? A type is a set of evidence signals, such as `wrangler.jsonc`, `go.mod`, or a workflow count, not a new field.
2. Does a recipe need a new param kind beyond glob, path, and branch (`recipes.go:16`), such as a tracker or label? Can a recipe stay read-only and still serve upstream steps?
3. What is the smallest set of gates and skill files that shares `init-lib.ts` (`internal/initaudit/assets/gates/`), so a new recipe costs one gate and one skill?

## Not verified
- I could not list `~/Documents/acmecorp/` (search timed out), so the `mono`, library, and docs-site types are unconfirmed. I carry them from `brief.md:55-59` only.
- I did not read `README.md`, `docs/design.md`, or `render.go`.
