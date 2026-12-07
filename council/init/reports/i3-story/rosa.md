# I3 Story: Rosa — "Cite, fill, fence: the build"

**Changed from Ada's i2:** the agreed changes in `i2-result.md` (sandbox as the fence, cue-owned `cwd`, `--local` versus `--remote`, anchored patterns, no `why`, skills in the job's `cwd`), plus a three-case rule for where a job gets the code, and a first slice.

## 1. The story

Victor runs `cue init ~/Documents/setplanner`. The CLI prints "518 tracked files; removed: `.env.production`. One audit run, no network, no secrets, at most $1.50. Start?" He presses `y`.

Later an inbox row opens the Init screen: a step row per unit, and `0.61 USD/day of 20.00`. The amber `commits-check` says "code: local mirror, a post-commit hook copies your commits". He previews the hook, selects it and `migration-pending`, and presses `w`. cue writes two paused jobs, their skills, and the hook.

## 2. The mechanism

**Snapshot (CLI, as the user).** `git ls-files` minus `AlwaysDeniedPaths`, which gains `**/.dev.vars*`, `**/.wrangler/**`, `fixtures/private/**`, `*.pem`, `*.key`, and `.npmrc`. `git archive` copies the rest. Go records the signals (`.hive/`, `.claude/scheduled_tasks*`, workflows), then deletes `.claude/`, `.mcp.json`, symlinks, and files that match anchored secret patterns (`ghp_[A-Za-z0-9]{36}`, `AKIA[0-9A-Z]{16}`). The prompt lists each removed file. The guard denies the same globs.

**Reach (Q1).** The snapshot and `inventory.json`. With `--github`, the CLI adds counts, never text. No fetch.

**Where it runs (Q6).** An embedded daemon job, `cue-init`, started with `cue run job:cue-init --once`, shown in Runs only. Empty `cwd`; reads the snapshot; `ls cat head grep wc`; no hosts, egress, env, agents, or MCP; writes `out/`; `max_cost` 1.50. Its item ends `waiting`, so the inbox carries the result.

**Output (Q5).** `audit.json`: `units[]`, `steps[]` (the fixed eight; automated, assisted, manual, missing, unseen), `shared[]`, `existing[]`, `suggestions[]`, `dropped[]`, `ideas[]`. Every entry cites `{path, line, quote}`. No model free text reaches the screen.

**Checks (Go).** cue drops a suggestion, with the reason, when a quote is not at its line, a param fails its pattern or names a path outside the inventory, it duplicates a signal, `cue validate` or `--describe` fails, or `cue guard test` allows a production command or tainted script.

**Gates (Q3).** Kit templates from the binary, guarded by `kit.sum`, with typed `vars`. The model writes no code.

**Policy (Q4).** Go renders it from the recipe; params only narrow it. The production table is Ada's, with `--local` exempt. Taint follows `npm run` chains, `*.sh`, the `Makefile`, and `spawn` in test setup files. A tainted script is denied in every job. The detail block shows only real production effects; the preview shows all. No policy names a production host.

**Where a job gets the code: the rule.** cue picks the first case that fits, and never asks for Full Disk Access:

1. The clone is outside a protected folder (`~/Documents`, `~/Desktop`, `~/Downloads`, iCloud): `prepare` archives from the clone. No token; unpushed commits count.
2. The clone is protected, and the deploy reads the local tree (a deploy script, no CI deploy): a **local mirror**, `~/.local/share/cue/mirror/<repo>.git`. A `post-commit` and `post-merge` hook pushes `refs/heads/*` to it by path, as the user, with no network and no token. It chains an existing hook and shows in the preview.
3. Otherwise (CI deploys pushed commits): the gate fetches `origin` into the mirror with a read-only token for one repository (`keychain:cue/<repo>-read`, checked by `cue doctor`). Only the fetch step gets it.

The row's `code` line names the case.

**Check jobs.** `prepare` archives the item's commit, minus the deny list, into the item folder. Then Ada's fenced install runs, cached by lockfile hash with APFS clones. The run has no hosts or credentials and writes only to the item folder. A check stays "needs a decision" until `test/init-e2e.sh` passes: Ada's fixture, with the deploy moved into a test setup file and a `.claude/settings.json` hook added. It also asserts that the run loads its skill from `<cwd>/.claude/skills/`.

**Units (Q2).** Go lists deploy markers; the model groups them and cites `routes`. A D1 `database_id` in two configs goes to `shared[]`. One unit, one job, one policy; the screen folds a recipe across units (`×7`).

**Selection (Q7).** Mara's screen and keys, with a `code` line added to the detail block. Every save runs all checks again; a refused grant turns the row red and blocks `w`. `--json` and `--select a,b` skip the TUI.

**Again (Q8).** `init_choices` holds `(repo, recipe, unit)`, the decision, the recipe version, and each written file's hash. Declined rows stay hidden; a changed hash gets a diff, never an overwrite; only changed units are audited again. `deploy_marks(repo, unit, commit, at)` takes only the user's answer or `cue mark deployed <unit> <commit>`.

**Build.** New `internal/initaudit` (snapshot, inventory, schema, citations, taint, render, cost): 1,200 lines plus 900 of tests. `internal/gate/kit` (`archive()`, `mirror()`, `fencedInstall()`): 500. `internal/cli` (`init`, `mark`): 350. `internal/tui`: 500. `internal/store`: 150. `internal/daemon`: 60. `internal/job/policy.go`: 60. Plus `attacks_test.go`. About 3,700 lines, 4 weeks, no new dependency.

## 3. Example: setplanner

**Units:** `studio` (`server/wrangler.jsonc:49`), `admin` (`admin/wrangler.jsonc:33`; shares the D1 and `server/migrations`), `site`. **Code:** case 2: the clone is in `~/Documents`, and `deploy.sh` deploys the local tree. **Refused:** `deploy.sh:37,40` and `analytics.sh:42` (`--remote`); the preview adds the test setups and `typecheck:admin`.

1. **`migration-pending`** (studio). `every: 1h`, a new `server/migrations/*.sql`. The skill checks the SQL against `admin/queries` and `CLAUDE.md:375`, then asks "applied at which commit?". Read only. $0.05 a day.
2. **`commits-check`** (studio, needs a decision). 18:00 on a new HEAD: `npm run typecheck`, `npm test`, `npm run build` into the item folder. $0.50 a day.
3. **`release-brief`.** Manual: the commits since the deploy mark. cue asks for a first mark on write.
4. **`docs-drift`.** Weekly, read only. $0.06 a day.

Dropped: `pr-review` (1 merge PR). Existing: hive (assisted).

**Mono:** one job per `config.yaml` root, folded per recipe; case 3 (CI deploys); `gh workflow run` stays refused.

## First slice

1. `cue init <repo> --json`: the snapshot, the embedded audit, and the citation checks.
2. One recipe, `migration-pending`: read only, no install, code from case 1 or 2.
3. `cue init --select migration-pending:<unit>` writes the paused job, gate, and skill, and records `init_choices`.
4. `test/init-e2e.sh` with the hostile README, `.env.production`, and `.claude` hook fixtures, and a canned `audit.json`.
5. No TUI: the inbox row prints the `--select` command. About 1,200 lines, 1 week.
