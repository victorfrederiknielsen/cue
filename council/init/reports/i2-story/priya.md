# Priya, iteration 2: Path map on Cite and fill

**Taken from Kenji:** the Go inventory, the read-only audit, `audit.json` with `dropped[]` and `ideas[]`, typed recipes, and the cursor at `HEAD`.
**Changed:** a fixed step row per unit; a deploy mark that only the user records; one safety pipeline in Go (snapshot, production table, script scan, `cue guard test`); check jobs in an item folder with no install scripts and no host; Mara's inbox and re-check on save; Rosa's `cue run --once`, `--json`, `--select`, and CLI-only `gh`; one job per unit.

## 1. The story

Victor runs `cue init ~/Documents/setplanner`. cue prints: "518 tracked files, 1 denied (`.env.production`). Local only. One run, cap 1.50 USD. Start?" He presses `y`.

An inbox row appears: "init:setplanner, 4 suggestions". Each unit has a step row: idea, spec, code, check, merge, release, deploy, operate, each automated, assisted, manual, missing, or unseen.

He previews `migration-pending:studio` with `⏎`: the job, the gate, the skill file, and "refuses: `wrangler`, `npx`, `deploy.sh`". He selects it and `commits-check` ("needs a decision"). He declines `docs-drift`, quits, and returns next day. He presses `w`. cue writes two paused jobs.

After his next deploy, he answers the migration item "deployed". The step row says "main 3 commits ahead of production".

## 2. The mechanism

**Snapshot (Go, in the CLI, as the user).** `git archive HEAD` into `$CUE_HOME/init/<repo>/<sha>/tree`, then cue deletes each file that matches the deny globs: `AlwaysDeniedPaths`, `.env*`, `.dev.vars*`, `.wrangler/`, `fixtures/private`, `*.pem`, `*.key`. The guard denies them too. Tracked files only, so worktrees and `node_modules` never count twice.

**Inventory (Go).** `inventory.json`: file hashes, git facts (commits per day per path, merges, tags, `FETCH_HEAD` age), and signals from known files. With `--github`, the CLI adds `gh` counts, never titles or bodies. cue never fetches `origin`.

**Production table (Go).** Fixed tokens: `wrangler deploy|publish|secret|versions`, `wrangler … --remote`, `wrangler r2`, `npx`, `npm exec`, `gh workflow run`, `gh run rerun`, `git push`, `terraform apply`, `kubectl apply`. Go scans each `package.json` script and `*.sh` file for them, one level through `npm run` and `bash <file>`. A match makes a production script, with its line. The LLM may add to this list, never remove.

**Q6 Where it runs.** `cue run job:cue-init --once`, a built-in job that the Jobs tab hides. Policy: read the snapshot; commands `ls cat head grep wc`; write only `out/`; no hosts, egress, env, agents, or MCP. `max_cost: 1.50`. The result waits in the inbox.

**Q1 Reach.** The snapshot and inventory; no network.

**Q5 Output.** `out/audit.json`, checked against a schema: `units[]`, `steps[]`, `shared[]`, `existing[]`, `suggestions[]` (`{recipe, unit, handoff, params, evidence[{path, line, quote}]}`), `dropped[]`, and `ideas[]`. Each idea needs a citation and shows only as a quote. cue strips control characters and cuts quotes to 120 characters. No model text enters a job file.

**Checks (Go).** cue drops a suggestion when a quote fails, a parameter fails its pattern, a path or script is not in the inventory, or it duplicates `existing[]`. It renders the job, runs `cue validate` and `--describe`, then `cue guard test` with every production token and script. If the guard allows one, cue does not offer the job.

**Q2 Units.** Go lists deploy markers (`wrangler.jsonc`, `config.yaml` roots, built Dockerfiles). The LLM groups them into units with evidence. A shared binding (one D1 `database_id`) goes into `shared[]`.

**Q3 Gates.** Templates from the binary, with `kit.sum`: new commits under a path, new files under a glob, PRs, labels, workflow runs. The LLM fills only typed `vars`.

**Q4 Policy.** cue renders it from the recipe; parameters only narrow it. No production host enters `policy.hosts`. `wrangler`, `npx`, and `gh workflow run` join `egressCommands`; `.dev.vars` and `.wrangler/` join `AlwaysDeniedPaths`.

**Check jobs.** `prepare` builds the item folder from `git archive` minus the deny globs, and links `node_modules` from a cache keyed by the lockfile hash. `npm ci --ignore-scripts` fills the cache once, so no package code runs outside the sandbox. The run has no host. A test that needs an install script reports `needs-input`; cue never retries with scripts. An e2e fixture whose test script calls `wrangler deploy` must fail. A check suggestion is "needs a decision", never preselected.

**Deploy mark.** `deploy_marks(repo, unit, commit, at)`. Only the user writes one: an inbox answer "deployed", or `cue mark deployed <unit> <commit>`. Without a mark, cursors start at `HEAD`.

**Q7 Selection.** Rows fold per recipe (`×7`). The detail block: unit and hand-off, does, fires, touches, refuses, runs and cost per day, evidence. Keys: `space` select, `x` decline, `e` edit in `$EDITOR`, `⏎` preview, `w` write, `q` quit. cue re-checks every edit on save. A row turns red when an edit allows a refused command, and `w` refuses while a selected row is red. `--json` and `--select a,b` work without the TUI.

**Q8 Again.** `init_choices(repo, recipe, unit, decision, job_sum, skill_sum, recipe_version)`. A declined key stays hidden. A changed sum is a hand edit: cue shows a diff, never overwrites. A new `recipe_version` offers an update to an unchanged file. A `FETCH_HEAD` older than 7 days warns.

## 3. Example: setplanner

**Units.** `studio` (`server/wrangler.jsonc:49`, the app and the server on one Worker), `admin`, and `site`. Shared: the production D1 and `server/migrations`.

**Production scripts.** `server/scripts/deploy.sh` (`wrangler d1 migrations apply`, `--remote`), `typecheck:admin` (`npx`).

**Steps of `studio`.** Spec: manual. Code: assisted by hive (`.hive/config.toml`). Check: missing. Merge: manual. Release: none. Deploy: manual (`CLAUDE.md:21`). Operate: unseen.

**Suggestions.**
1. **`migration-pending:studio`** (merge to deploy). `every: 1h`. Gate: new `server/migrations/*.sql` after the cursor. The skill checks the SQL against `admin/queries` and "never remove a migration" (`CLAUDE.md:375`), gives the apply command, and asks "deployed?". Read only. About 0.25 runs a day.
2. **`commits-check:studio`** (code to check), needs a decision. `cron: "0 18 * * *"`, one item a day: `npm run typecheck` and `npm test` in the item folder. It leaves out `server/`'s test, which starts `wrangler dev`. About 0.60 USD a day.
3. **`release-brief`** per unit, manual. It lists the commits since the mark.
4. **`docs-drift`**, weekly.

**Dropped:** `pr-review` (1 merge PR). **Existing:** hive.

**Mono:** one job per `config.yaml` root, folded per recipe; Kargo unseen; `gh workflow run` refused.
