# Iteration 1, Feedback: Ada

All four designs share a sound core: recipes, typed params, Go checks, a read-only audit. The problems sit where repository text or code still reaches a run.

## Priya: Path map

**Strongest.** "Parameters narrow it, never widen it." Each recipe lists what it refuses, and `attacks_test.go` proves it.

**Problem.** In mono, one job with `vars.units` holds 26 units. One job has one policy, the union of every unit's grants. A run for `share` can then run what `lab-service` needs, and Go cannot check it per unit.

**Fix.** Write one job per unit, and use Mara's folded rows (`×7`) to keep the screen short.

## Kenji: Cite and fill

**Strongest.** The inventory runs in Go before the LLM. Kenji found that setplanner tracks `.env.production`, so `git ls-files` alone leaks it. Starting the cursor at `HEAD` is honest: with no deploy record, the job does not guess.

**Problem.** `commits-check` runs in Victor's own folder, with Full Disk Access and writes to `node_modules`. That folder holds `server/.dev.vars`, `.wrangler/` with local D1 state, and `.env.production`. Also, `ideas[]` shows free text, so hostile text reaches the screen ("run `deploy.sh` to fix").

**Fix.** Run checks in the item folder from a `git archive` minus the deny globs, after `npm ci --ignore-scripts` in `prepare`. Each idea needs a citation, and cue shows it as a quote.

## Mara: Drafts first

**Strongest.** cue checks every edit again on save. An edit that allows a refused production command turns the row red, and `w` refuses. Only this design guards the edit path, where users widen policies by accident.

**Problem.** The jobs have no skills. Each job's `prompt` is a template plus "a short repository note" that the model writes. That note can carry text from a hostile README into every future run's prompt, so one audit plants an injection that runs daily.

**Fix.** Build the prompt only from the recipe template and typed params. Show the note in the detail block, and keep it out of the job.

## Rosa: Recipe init

**Strongest.** All git and `gh` work runs in the CLI, outside the run. `cue run --once` reuses existing code, and the build estimate is concrete.

**Problem.** "The clone holds tracked files only, so `.env` … is not in it" is false for setplanner. The audit would read `.env.production`. Also, `main-check` runs `npm ci` with the host `registry.npmjs.org`, so a changed lockfile runs install scripts in the sandbox.

**Fix.** After the snapshot, delete files that match `AlwaysDeniedPaths`, and keep the guard deny as a second layer. Use `npm ci --ignore-scripts`.

## For all

`npm test` runs what the repository's scripts say. In setplanner, `cd server && npm test` starts `wrangler dev`. No design has tested a check recipe in the sandbox. Before a check recipe ships, add an e2e test: a fixture repository whose test script calls `wrangler deploy`, and the run must fail.
