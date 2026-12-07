# I2 Story: Rosa — "Cite and fill, fenced"

**Taken from Kenji:** the Go inventory from `git ls-files`, recipes with one skill each, typed params, `dropped[]` and `ideas[]`, a cursor that starts at `HEAD`, and the stale-clone warning (no fetch).

**Changed (safety first):** the snapshot also removes symlinks, `.claude/`, and `.mcp.json`; the audit's cwd is empty, so `CLAUDE.md` never loads as instructions; the audit job is built in, so no file sets its policy; check jobs install with `--ignore-scripts` and have no hosts. **Adopted:** Ada's production table, script scan, and `cue guard test`; Mara's inbox row and checks on save; Priya's step row; one job per unit.

## 1. The story

Victor runs `cue init ~/Documents/setplanner`. cue prints: "518 tracked files, 1 removed (`.env.production`). Fetched 3 days ago. Cap $1.50. Start? [y/N]". He presses `y`.

Five minutes later the inbox shows `init:setplanner · 3 suggestions, 1 needs a decision`. He presses `⏎`. The Init screen shows a step row per unit, the suggestions, and "0.55 USD/day of 20.00". He selects two. In `$EDITOR` he adds `npx wrangler deploy` to `commits-check`; on save the row turns red ("allows a refused production command"). He removes the line and presses `w`. cue writes two paused jobs and two skills.

## 2. The mechanism

**Inventory (Go, in the `cue init` CLI, as the user).** cue runs `git archive HEAD` into `<CUE_HOME>/init/<repo>/<head>/tree/`. It then deletes each symlink and each file that matches `AlwaysDeniedPaths` plus the new globs `**/.dev.vars*`, `**/.wrangler/**`, `fixtures/private/**`, `.claude/**`, and `.mcp.json`. The guard still denies those paths as a second layer. cue writes `inventory.json`: file hashes, signals, and git facts (commits per day, merges, tags, `FETCH_HEAD` age, `HEAD` against `origin/main`).

**Reach (Q1).** The tree and the inventory only. With `--github`, the CLI adds `gh` counts, never text.

**Where it runs (Q6).** The daemon has one embedded job, `cue-init`, which is not a file in `~/.config/cue/jobs/`. The CLI starts it with `cue run job:cue-init --once --param snapshot=<dir>`. Go builds its policy: read the snapshot; `ls`, `cat`, `head`, `grep`, `wc`; no agents, MCP, egress, hosts, or env; write only `out/`; `max_cost` 1.50. Its cwd is an empty folder. Its item ends `waiting`, so the inbox carries the result.

**Output (Q5).** `out/audit.json` has a schema: `units[]`; `steps[]` on the fixed row (idea, spec, code, check, merge, release, deploy, operate), each automated, assisted, manual, missing, or unseen; `existing[]`; `suggestions[]` of `{recipe, unit, handoff, params, evidence[]}`; and `ideas[]` of evidence only. cue shows no free model text, only recipe sentences and cited quotes (no control characters, at most 120 characters).

**Checks (Go).** cue drops a suggestion, with the reason, when a quote is not at its line, a param fails its type or leaves the tree, a signal shows existing automation, or `ValidatePolicy`, `--describe`, or a refusal test fails.

**Gates (Q3).** Each recipe has a kit gate template from the binary (a branch head, a file glob, a label, a workflow run), guarded by `kit.sum`. The model writes no code.

**Policy (Q4).** Go renders it from the recipe, and params only narrow it.

1. A production table in Go joins `egressCommands`: `wrangler deploy|publish|secret|versions`, `wrangler … --remote`, `npx`, `npm exec`, `gh workflow run`, `gh run rerun`, `git push`.
2. Go scans each `package.json` script and tracked `*.sh` for those tokens, through `npm run` chains. A matching script is never granted and joins the refused list. In setplanner, `typecheck:admin` (`npx`) and `server/scripts/deploy.sh` match.
3. Before writing, cue runs `cue guard test` on each refused command. If one is allowed, cue writes nothing.

**Check jobs.** `prepare` puts the same filtered archive in the item folder and runs `npm ci --ignore-scripts`, so no repository code runs outside the sandbox. The run executes only the granted scripts, in the sandbox, with no hosts and no secrets, and writes only to the item folder. A check suggestion is "needs a decision" and not preselected until `test/init-e2e.sh` passes on a fixture whose `npm test` calls `wrangler deploy` and `curl`, and the run fails.

**Units (Q2).** Go lists deploy markers; the model groups them into units with shared resources. One unit, one job, one policy.

**Selection (Q7).** A row: recipe, unit, trigger, cost per day. The detail block: does, fires, touches, refuses, evidence. `⏎` previews every file. `space` selects, `x` declines, `e` edits in `$EDITOR`, `w` writes. Every save runs all checks again. A failure turns the row red, and `w` refuses while a selected row is red.

**Write.** Jobs (paused) and gates go to `~/.config/cue/jobs/`, skills to `~/.claude/skills/cue-<recipe>/`. The `init_choices` table stores the key (repo, recipe, unit), the decision, the recipe version, and each file's hash.

**Again (Q8).** The audit gets the old `audit.json` and audits changed units only. A declined key stays hidden. A changed hash is a hand edit: cue shows a diff and never overwrites. A manual hand-off closes when the user answers its waiting item ("applied"). cue never guesses a deploy mark.

**Build.** New `internal/initaudit` (recipes, inventory, schema, citations, scan, render, cost): 1,100 lines plus 800 of tests. `internal/cli/cli.go`: 300. `internal/tui`: 450. `internal/daemon`: 60. `internal/store`: 80. `internal/job/policy.go`: 40. Plus `internal/guard/attacks_test.go` and `test/init-e2e.sh` (`--json`, `--select`, no model calls). About 2,800 lines, 3 weeks, no new dependency.

## 3. Example: setplanner

**Units:** `studio` (app and server, one Worker), `admin` (shares the D1 of `studio` and `../server/migrations`), and `site`.

**Steps:** spec manual (`docs/design/*.md`); code assisted (hive, started by hand); check missing (no `.github/`); deploy and migrate manual (`deploy.sh:37`, the user's go-ahead); operate unseen.

**Suggestions:**

1. **`migration-pending`** (`studio`; affects `admin`). `every: 1h`; new `server/migrations/*.sql` after `HEAD`. The skill checks `admin/` queries against the schema, gives the apply command, and waits for "applied". Policy: `cat`, `grep`, `git show`; refuses `wrangler`, `npx`, `deploy.sh`. About $0.05 a day.
2. **`commits-check`** (`studio`, needs a decision). `cron: "0 18 * * *"`, one item when `main` moved. Commands: `npm run typecheck`, `npm test` (`vitest run`), `npm run build`. Refuses `typecheck:admin`. About $0.50 a day.
3. **`release-brief`** (manual, `since` param). Free until run.

**Dropped:** `pr-review` (4 PRs ever), "implement from design" (hive).

**Mono:** one job per unit from the 26 `config.yaml` roots, folded per recipe; `db-migrate-*` feeds `migration-pending`, with `gh workflow run` refused.
