# I1 Story: Rosa — "Recipe init"

The LLM does not write jobs. It picks **recipes** from a catalogue in the cue binary, fills their typed parameters, and cites evidence. cue renders each recipe into job YAML and a kit gate, and checks both with existing code.

## 1. The story

Victor runs `cue init ~/Documents/setplanner`. cue prints: "Snapshot: main at 3e1c…, origin 0 ahead. Audit estimate $1.20, cap $3.00. Start? [y/N]". He presses `y`.

Four minutes later the TUI opens the **Suggestions** screen, grouped by unit. A first line says "Exists: hive implements design cards."

He selects `main-check` and `migration-review`, and declines `pr-review`. He edits the cron of `main-check` with `e`. He presses `w`. cue writes two paused jobs and prints the `cue resume` commands.

A month later, `cue init` again shows only a new row for the `admin/` tests, and a diff row for his hand-edited job.

## 2. The mechanism

**Where it runs (Q6).** The audit is an ordinary run of the job `cue-init`. `cue init` writes that job once, paused, with a manual trigger. It then calls `cue run job:cue-init --once --param snapshot=<dir>`, which exists today (`internal/daemon/actions.go`). The guard, `max_cost`, and `cue stats` apply as usual.

**Reach (Q1).** The `cue init` CLI does all Git and network work, outside the run:

1. It fetches `origin`, then makes a snapshot of the head with `git clone --reference` in `<CUE_HOME>/init/<repo>/<head>/`. The clone holds tracked files only, so `.env`, `.dev.vars`, `node_modules`, and `.claude/worktrees/*` are not in it.
2. Go code (not the LLM) writes `facts.json`: commits per day on `main`, merges, PR and issue counts (from a read-only `gh` call), files added per folder in 30 days, workflow triggers, and how far the local clone is behind `origin`.

The run reads only the snapshot. It has no hosts, no egress, and no secrets. It writes only `out/audit.json`.

**Output (Q5).** `audit.json` has a schema in Go: `units[]` (root, shared resources), `path[]` (steps marked automated, manual, missing, or unseen), `existing[]`, and `suggestions[]` of `{recipe, unit, from, to, params, evidence[{path, line, quote}]}`. When a selected recipe needs a skill that does not exist, cue writes the recipe's bundled `SKILL.md` to `~/.claude/skills/cue-<recipe>/`.

**Checks.** cue drops a suggestion, and shows why, when one of these fails: the schema, each quote at its path and line, the recipe name, the parameter types (paths stay inside the repository), `job.LoadFile` on the YAML, or `--describe` on the gate.

**Gates (Q3).** Each recipe has one kit gate template, and the LLM fills only its typed `vars`, such as `paths` and `branch`. The LLM writes no code. The gates come from the binary, and `kit.sum` guards them.

**Policy (Q4).** The policy comes from the recipe template, and the LLM can only narrow it. Each recipe lists the production commands that it refuses, and `internal/guard/attacks_test.go` proves each refusal. `internal/job/policy.go` adds `.dev.vars` and `.wrangler/` to `AlwaysDeniedPaths`, and adds `wrangler`, `npx`, and `gh workflow run` to `egressCommands`.

**Units (Q2).** The LLM names units from `wrangler.jsonc`, `config.yaml`, workflows, and deploy scripts, and records shared resources (the D1 that `admin/` binds). A unit never widens a policy.

**Cost.** Event rates in `facts.json` times the recipe's batch rule give runs per day. The cost per run is the median from `cue stats`, or else 40k start-up tokens plus the recipe's typical turns. The screen sums the selected jobs and warns above `daily_cost`.

**Selection (Q7).** A row shows the recipe, the hand-off, the trigger, and the cost per day. The detail block shows the evidence, the policy, and the refused production commands. The keys are `space` select, `e` edit, `d` decline, `w` write, and `q` quit. `e` opens the YAML in `$EDITOR`. After a bad edit, the file opens again with the `cue validate` errors as comments, or the user discards it. `cue init --json` and `--select a,b` do the same without the TUI.

**Again (Q8).** A suggestion's ID is `recipe:unit`, for example `migration-review:server`. A new store table, `init_choices(repo, id, state, written_sum, recipe_version)`, keeps each choice. A file whose sum differs from `written_sum` has a hand edit. cue shows a diff and never overwrites the file. `facts.json` reports a stale clone.

**Code and build size.** New `internal/initaudit` (recipes, schema, citation check, renderer, cost): about 900 lines, plus 600 of tests. `internal/cli/cli.go` (`cmdInit`, snapshot, facts): about 250. `internal/tui` (Suggestions screen, `view_test.go`): about 400. `internal/store` (`init_choices`): about 80. `test/init-e2e.sh` runs a fixture repository with a canned `audit.json` and no model calls. Total: about 2,000 lines and 6 recipes, 2 weeks, no new dependency.

## 3. Example: setplanner

**Units:** `app` (deployed with `server`), `server` (Worker and D1), `admin` (binds the D1 of `server`), and `site`.

**Path:**

| Hand-off | State | Evidence |
|---|---|---|
| Design → code | automated | `.hive/config.toml` |
| Commit → tests | missing | no `.github/` |
| Migration → production | manual | `server/scripts/deploy.sh`, step 3/4 |
| `main` → production | manual, unseen | `CLAUDE.md:50` |

**Suggestions:**

- **`main-check` (`app`, `server`).** Trigger: `cron: "0 18 * * *"`. Gate: `new-commits` (`branch: main`). One item, key `main`, when the head moved. Skill: `cue-main-check` runs typecheck, tests, and build, and reports failures. launchd cannot read `~/Documents`, so `prepare` clones into the item folder, and the run uses `npm ci` with the one host `registry.npmjs.org`. Commands: `npm ci`, `npm run typecheck`, `npm test`, `npm run build`. Refuses `npx`, `wrangler`, `deploy.sh`. Cost: about $0.60 a day; one run per commit would cost about $5.
- **`migration-review` (`server`).** Trigger: `every: 1h`. Gate: `new-files` (`server/migrations/*.sql`). Skill: `cue-migration-review`. It checks the SQL against how `admin/` uses the same database. It puts the `wrangler d1 migrations apply` command in the inbox for Victor. It is read-only, with no egress. Cost: under $0.10 a day.
- **`pr-review` (optional).** Trigger: `every: 15m`. Gate: `open-prs`. Skill: `dev:review`. One egress call, `gh pr review`, with `GH_TOKEN`. Cost: about $0.05 a day (4 PRs ever).
- **Not suggested:** design cards (hive) and deploys.

**Mono:** units come from the 26 roots in `config.yaml`. Each `db-migrate-*.yml` workflow gives a `migration-review` that refuses `gh workflow run`. Existing CI shows under "Exists".
