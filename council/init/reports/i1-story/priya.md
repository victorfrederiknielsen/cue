# Priya, iteration 1: Path map

The audit draws a path map: the deployable units, their steps, and the hand-offs. Suggestions come only from a fixed catalogue of **recipes** in cue: a known hand-off with a kit gate template, a skill, and a policy template. The LLM finds evidence and fills parameters. cue checks and writes.

## 1. The story

Victor owns setplanner. He runs `cue init --repo ~/Documents/setplanner`. cue says: "Local files only. Last commit 2 days ago. Max cost 2.00 USD. Start?" He presses `y`.

The init screen opens with three units: `server`, `admin`, `site`. Each has one row of steps: idea, spec, code, check, merge, release, deploy, operate. A glyph marks each step automated, manual, missing, or unseen. A note says: "Existing automation: `.hive/config.toml`. No suggestion repeats it."

He reads, then selects "server: migration merged, not applied". He declines "all units: spec review". He edits "server: check after commit" in `$EDITOR` and changes `every: 10m` to `every: 30m`. cue validates the draft. He presses `w`. cue writes two jobs, paused.

Later he adds a fourth `wrangler.jsonc`. Init again shows only the new unit, not the declined review.

## 2. The mechanism

**Where it runs (Q6).** The audit is an ordinary cue run of a built-in job, `init-audit`: manual trigger, `max_cost: 2.00`, a read-only policy, no egress, no secrets, writes only to `out/`. Its gate's `prepare` hook writes the facts that the LLM must not invent: the file list, and per path the commits per day, merges, branches, tags, and last commit date.

**Reach (Q1).** Local files and those git facts. With `--github`, `prepare` also fetches counts of open issues, PRs, and workflow runs as data; the LLM never calls `gh`. `prepare` skips `.env*`, `.dev.vars`, `.wrangler/`, `fixtures/private`, git-ignored paths, `.claude/worktrees/`, `node_modules`, and `dist`, so each piece of evidence appears once.

**Units (Q2).** Deploy configs (`wrangler.jsonc`, a Dockerfile, a service map like `config.yaml`, a deploy script) define the units. Each step of each unit cites a file, a line, and a quoted text. A resource that two units bind (a database ID, a migrations folder) goes into `shared`. A step with no evidence is `unseen`, not guessed.

**Output (Q5).** The audit writes `audit.json`: `units`, `steps`, `shared`, `existing`, and `suggestions`. A suggestion has a recipe ID, a unit, a hand-off (from step, to step), parameters, and citations. cue checks the schema, each citation (the line holds the quote), the recipe, and the parameter types. A failed check drops the suggestion, with the reason. A hand-off that no recipe covers stays a gap in the map. Recipes ship their own skills, so a needed skill always exists.

**Gates (Q3).** The LLM writes no code. Each recipe has a tested kit gate template with typed `vars` (a glob, a branch). Gates watch git: new commits under a path, or new files under a glob. With `--github`, also PR labels and workflow runs.

**Policy (Q4).** cue writes the policy from the recipe template. Parameters narrow it, never widen it. Each recipe lists the production commands it refuses (`wrangler deploy`, `wrangler d1 migrations apply --remote`, `gh workflow run`, `npx`), and `attacks_test.go` proves each refusal. `wrangler`, `npx`, and `gh workflow run` join `egressCommands`; `.dev.vars` and `.wrangler/` join `AlwaysDeniedPaths`.

**Cost.** Runs per day are the unit's commit rate times the recipe's runs per event; cost is runs times 40k start-up tokens. The screen warns when the selection passes `daily_cost`.

**Selection (Q7).** The detail block shows, in order: what it does, the hand-off, when it fires, runs and cost per day, what it may touch, what it still refuses, and the evidence. Keys: `space` select, `d` decline, `e` edit, `w` write, `q` quit. `e` opens the draft YAML in `$EDITOR`; on save cue runs `cue validate`, and a bad edit reopens the editor with the error at the top. `q` writes nothing and keeps `audit.json`; `cue init --select` reopens the screen without a second audit.

**What cue writes.** `~/.config/cue/jobs/<repo>-<recipe>-<unit>.yaml` and its gate file, paused. The header records the repository, recipe, unit, and the file's hash.

**Again (Q8).** The key `(repo, recipe, unit)` matches a suggestion to a job. Declines live in `~/.local/state/cue/init/<repo>.json` under that key. If a job file's hash changed, cue shows a diff and never overwrites it. cue warns when the last commit is older than 7 days; with `--github`, it compares `HEAD` with the remote.

## 3. Example: setplanner

**Units.** `server` serves the app and the API (`server/wrangler.jsonc:49`, `studio.mixpoint.app`). `admin` (`admin/wrangler.jsonc:33`). `site` (`site/wrangler.jsonc:13`). Shared: the production D1, which `server` and `admin` both bind, and `server/migrations`.

**Path.** Spec: `docs/design/*.md`, manual. Code: `feat/*` branches through hive (existing). Check: `npm test` exists, nothing runs it after a commit (missing). Merge: by hand to `main`. Release: none. Deploy: `server/scripts/deploy.sh` and the `site/` and `admin/` READMEs, manual, "the user's go-ahead". Operate: unseen.

**Suggestions.**
1. **server: migration merged, not applied.** Hand-off: merge to deploy. Trigger `every: 15m`. Gate `new-files`, glob `server/migrations/*.sql` on `main`; one item per file. Skill `cue-release-note`: lists the commits since the last deploy mark, names `admin` as affected through the shared D1, gives the deploy command, and reports `needs-input`. The human runs the command. Policy: read the clone; `git log`, `git diff`, `git show`. Refuses `wrangler`, `npx`, `deploy.sh`. About 0.2 runs per day.
2. **server: check after commit.** Hand-off: code to check. Trigger `every: 30m`. Gate `new-commits` on `main`, paths `src/**`, `server/**`, one item per batch. Skill `cue-check`: runs `npm run typecheck` and `npm test` in the item folder and reports failures by commit. Policy: those two commands, no egress. Up to 8 runs per day; the screen flags that this alone can reach `daily_cost`.
3. **all units: spec review.** Hand-off: idea to spec. Gate `new-files` on `docs/design/*.md`. Skill `cue-spec-review`: lists open questions and the code that the spec touches. Read-only.

No PR review: 5 of 246 commits are merges.

**Mono.** The units come from `config.yaml` (26 services). Recipes with many units become one job with `vars.units`, not 26 jobs. "Migration merged, not applied" maps to the 7 `db-migrate-*.yml` workflows. The deploy step is "unseen (Kargo)".
