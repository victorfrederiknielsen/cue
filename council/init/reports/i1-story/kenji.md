# Iteration 1, Story: Kenji — "Cite and fill"

The LLM never writes YAML, gate code, or policy. It cites evidence and fills typed parameters of recipes that cue ships.

## 1. The story

Victor runs `cue init --repo ~/Documents/setplanner`. cue prints: "518 tracked files, 3 deploy markers, 0 workflows, 1 automation found (.hive). Audit: one run, at most $1.50. Continue?" He presses `y`.

The TUI opens on **Suggestions**: three units, four suggestions, "3 dropped". He selects `migration-pending` and reads its detail and evidence (`server/scripts/deploy.sh:37`, quoted). He edits the interval in `$EDITOR`; cue validates it. He declines `docs-drift` and presses `w`. cue writes paused jobs.

A month later, init shows one new suggestion, hides the declined one, and leaves his hand-edited job alone.

## 2. The mechanism

**Inventory (Go, no LLM).** cue lists tracked files (`git ls-files`), so untracked copies (`.claude/worktrees/*`, `node_modules`, `dist`) never appear. It removes `AlwaysDeniedPaths` plus `.dev.vars`, `.wrangler/`, and `fixtures/private`: setplanner **tracks** `.env.production`. cue copies the rest with `git archive` into the audit's input folder, and writes `inventory.json`: file hashes, signals from known files (`wrangler.jsonc`, `package.json` scripts, workflows, migrations, `CLAUDE.md`, `.hive/`, `.claude/scheduled_tasks*`), and git facts (commits per day, merges, tags, `FETCH_HEAD` age).

**Q1 Reach.** The audit reads only the archive and the inventory. With `--github`, cue, not the LLM, adds counts from `gh` (open PRs, merged PRs in 30 days, failed runs on the default branch). Counts only: titles and bodies are hostile text.

**Q6 Where it runs.** An ordinary cue run of a built-in job, `cue-audit`: read the input folder, write only `out/`, commands `ls cat grep wc`, no agents, no egress, no hosts, no env, `max_cost` 1.50, under the normal guard.

**Q5 Output.** `out/audit.json`, checked against a JSON Schema: `units[]`; `steps[]` (unit, step, state `automated|manual|missing|unseen`, evidence); `existing[]`; `suggestions[]` as `{recipe, unit, handoff:{from,to}, params, why, evidence[{path,line,quote}]}`; `dropped[]` with reasons; `ideas[]` (text that cue only shows). Each recipe ships its own skill, so a missing skill never blocks a suggestion; work that no recipe fits goes to `ideas[]`.

**Q3, Q4 Gates and policy.** A recipe is an embedded bundle: a job template, a kit gate, a `SKILL.md`, a policy template, and refusal tests. v1: `commits-check`, `migration-pending`, `release-brief`, `docs-drift`, `pr-review`, `workflow-failure`, `issue-triage`. The LLM fills typed params only (paths, branch, script names, schedule). It may add commands to `refuses`, never remove them. Go keeps a production list (`wrangler deploy`, `wrangler d1 … --remote`, `wrangler r2`, `npx`, `gh workflow run`, `git push`, any script named `*deploy*` or `*migrate*`); it becomes deny rules, and the refusal tests run through the guard.

**Checks (Go).** cue drops a suggestion when a cited line does not hold its quote; a path or script param is not in the inventory; a signal shows it duplicates existing automation (`on: pull_request`, `.hive` templates); or `ValidatePolicy`, `--describe`, or a refusal test fails. Cost per day is the inventory's event rate, times the recipe's batching, times the start-up cost (from `cue stats`, else 40k tokens).

**Q2 Units.** Go lists deploy markers. The LLM groups them into units, names each with evidence, and lists shared resources (the same D1 `database_id` in two `wrangler.jsonc`).

**Q7 Selection.** A row: name, trigger, runs and $ per day. The detail block: does, fires, touches, refuses, evidence. Keys: `space` select, `x` decline, `e` edit, `⏎` preview files, `w` write. `e` opens the draft in `$EDITOR`; a bad edit marks the row invalid with the `cue validate` errors, and `w` skips it. `q` writes nothing; `cue init --resume` reopens the stored audit.

**Write.** Jobs (paused), gates, and the kit go under `~/.config/cue/jobs/`; skills as `~/.claude/skills/cue-<recipe>/`. A store table records repo, key (recipe, unit, handoff), decision, and the hash of the written file.

**Q8 Again.** cue diffs the new inventory against the last; the audit gets the previous `audit.json` and re-audits only changed units. A declined key stays hidden. A job whose hash changed was edited by hand: cue shows a diff and never overwrites it. A `FETCH_HEAD` older than 7 days, or `HEAD` behind `origin/main`, warns to fetch first.

## 3. Example: setplanner, run by hand

**Units.** `studio`: the app and the server on one Worker (`server/wrangler.jsonc:49`, `studio.mixpoint.app`). `admin` (`admin/wrangler.jsonc:38`): it shares production D1 `9789e2d9…` with `studio` and reads `../server/migrations`. `site`: static.

**Hand-offs.** Idea → design: manual (`docs/design.md:23`, "not built"). Commit → checks: missing (no `.github/`; `CLAUDE.md:54`). Deploy and migration to production: manual (`deploy.sh:37`). Operations: unseen (`admin/scripts/analytics.sh` needs Cloudflare credentials).

**Suggestions.**

1. **migration-pending** (studio, admin). `every: 1h`; a command gate reads `git log` on `server/migrations/*.sql` after the cursor (5 files in 3 weeks: about 0.25 runs a day). The skill summarises the SQL, checks `admin/queries` against it, gives the exact apply command, and asks "applied?". Policy: read the item folder, `cat`, `git show`; refuses `wrangler`, `npx`, `deploy.sh`.
2. **release-brief** (all units). Manual, param `since`. Lists changes per unit, new migrations, and deploy commands for a human.
3. **commits-check** (studio). `cron: "0 18 * * *"`, one item per day with new commits on `main`. Runs `npm run typecheck` and `npm test`, and diagnoses failures. Refuses `cd server && npm test`, which starts `wrangler dev`.
4. **docs-drift**. Weekly. Finds feature code that changed while its `docs/design/*.md` did not (`CLAUDE.md:18`, "Keep them current"). Drafts go to `out/` only.

**Dropped.** `pr-review`: 1 PR merge in 246 commits. Implement or plan from design docs: `.hive/config.toml` already does it. Analytics: out of scope.

**Mono.** Units come from `config.yaml`; recipes take a path filter per unit; `db-migrate-*` feeds `migration-pending`; Kargo is `unseen`; the first audit covers the 8 busiest units.

**Where I hesitated.**

- No tags or deploy record: nothing says which migration production has. `migration-pending` starts its cursor at `HEAD` and reports nothing old.
- A clone has no `node_modules`, and `npm ci` in `prepare` runs install scripts with the daemon's rights. So `commits-check` uses the user's own folder: Full Disk Access and a write to `node_modules/.vite`. I am unsure of both.
- I named the unit `studio` after its route, not `server` after its folder.
- `CLAUDE.md:21` is one long line; a quote must be a short substring.
