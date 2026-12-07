# Priya, iteration 1 feedback

## Kenji: Cite and fill

**Strongest idea.** The inventory in Go, and `ideas[]` for gaps that no recipe fits. The map then shows the whole path, not only the parts that cue can automate. He also found that setplanner tracks `.env.production`, and that `cd server && npm test` starts `wrangler dev`.

**Most serious problem.** `migration-pending` starts its cursor at `HEAD` and asks "applied?". No design records what production runs, so the item has nothing to close on. `release-brief` takes `since` by hand for the same reason. The merge-to-deploy hand-off stays blind.

**Fix.** Record a deploy mark per unit in cue's store. When the human answers "applied" or "deployed", cue stores the commit. `migration-pending` and `release-brief` then both use "commits since the mark", and the map shows "main is 14 commits ahead of production" per unit.

## Ada: Fenced catalogue

**Strongest idea.** A production-command table in Go, plus `cue guard test` on each command before cue writes the job. Production hosts never enter `policy.hosts`, so a deploy hidden in a changed `npm test` script fails in the sandbox too.

**Most serious problem.** In mono, "one `migration-pending` per service" gives 7 jobs for one hand-off, and other recipes multiply by 26 units. The user selects dozens of rows that differ in one path.

**Fix.** Use one job per recipe with `vars.units`, and give each unit its own item key. The policy is still the union of narrow paths. The screen folds the units into one row, as in Mara's `×7`.

## Mara: Drafts first

**Strongest idea.** The inbox carries the audit result. The user can quit, come back the next day, and write with `w`. The folded rows and the screen mock make the selection concrete.

**Most serious problem.** Jobs that use only the `prompt` field carry no procedure. The migration hand-off needs steps: check `admin/queries` against the new schema, and keep "never remove a migration" (`CLAUDE.md:375`). A prompt cannot be tested or versioned with the recipe. `head-check` also runs `npm run build` "for all units", but `site/` has no build.

**Fix.** Ship one skill per recipe, and put the skill version into the fingerprint. Then a second init offers an update when the recipe changes. Fill the check commands per unit from the cited `package.json` scripts.

## Rosa: Recipe init

**Strongest idea.** The build plan: `cue run --once`, `init_choices` with `recipe_version`, and `--json` and `--select` without the TUI.

**Most serious problem.** `main-check` grants `npm ci` and `registry.npmjs.org`. Install scripts from a changed `package-lock.json` then run in a session with network. Also, "Design → code: automated" by hive is wrong: hive starts cards that a human writes. The map hides a manual hand-off.

**Fix.** Install in `prepare` with `npm ci --ignore-scripts`, and only when the lockfile changes. Keep the run without hosts. Mark hive as "assisted (manual start)", and report it as existing automation, not as an automated step.

## All designs

No design defines when a manual hand-off closes. Add the deploy mark.
