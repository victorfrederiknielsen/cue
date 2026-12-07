# Iteration 3, Story: Kenji — "Cite, fill, fence: build"

**Changed from Ada's i2:** the agreed changes in `i2-result.md`, plus a code-source rule (a), and automation signals read from the working tree, because `.claude/scheduled_tasks.lock` is untracked (`.git/info/exclude:8`).

## 1. The story

Victor runs `cue init ~/Documents/setplanner`: "518 tracked files; removed: .env.production. One run, cap $1.50. Start?". The inbox later shows `init:setplanner  3 suggestions`. He previews `migration-pending`: job, gate, skill, and a `reference-transaction` hook that keeps cue's copy current. He presses `w`; cue writes paused jobs and the hook. A week later an item asks "applied at which commit?"; his answer becomes the deploy mark of `studio`.

## 2. The mechanism

**Snapshot (Go, CLI, as the user).** `git ls-files` minus `AlwaysDeniedPaths` (now with `.dev.vars*`, `.wrangler/`, `fixtures/private/`, `*.pem`, `*.key`, `.npmrc`, the wrangler login), minus symlinks, `.claude/`, and `.mcp.json`; `git archive` the rest. Then delete files that match anchored patterns (`-----BEGIN … PRIVATE KEY`, `AKIA[0-9A-Z]{16}`, `ghp_[A-Za-z0-9]{36}`, `sk-[A-Za-z0-9]{20,}`, `xox[abp]-…`), listed on the start prompt. The guard denies the same globs as a second layer.

**Inventory (Go).** Hashes, git counts, `FETCH_HEAD` age, and named signals in the working tree (`.github/workflows`, `.hive/`, `.claude/scheduled_tasks*`). No fetch.

**Production table (Go).** Production: `wrangler deploy|publish|secret|versions`, `wrangler … --remote`, `gh workflow run|run rerun`, `git push`, `terraform apply`, `kubectl apply`. Never granted: other `wrangler`, `npx`, `npm exec`. Go follows `npm run` and `bash` chains in `package.json`, `*.sh`, `Makefile`, and test setup files (`spawn`, `execFile`). The detail block lists production matches; the preview lists all. The scan is a hint; the sandbox is the fence (no hosts, no credentials, writes only to the item folder).

**Q1 Reach.** Snapshot and inventory; `--github` adds counts from the CLI.

**Q6 Where.** `cue run job:cue-init --once`, built in and hidden: read the snapshot, write `out/`, `ls cat grep wc` only, `max_cost` 1.50, an empty `cwd`.

**Q5 Output.** `audit.json` with a schema: `units`, `steps` (idea to operate), `shared`, `existing`, `suggestions {recipe, unit, handoff, params, evidence[]}`, `dropped`, cited `ideas`. No free text: the screen shows recipe sentences and clean quotes of 120 characters at most.

**Checks (Go).** Quotes, param patterns, paths in the inventory, no duplicate of `existing`, `cue validate`, `--describe`, and `cue guard test` on every tainted command. A failure drops the suggestion, with the reason.

**Q2 Units.** Go lists deploy markers; the model groups them, citing route lines; Go finds shared bindings.

**Q3 Gates.** Kit templates from the binary with typed `vars` and `kit.sum`. No generated code.

**Q4 Policy.** Go renders it from the recipe; params only narrow it; no production host in `policy.hosts`.

**(a) Code source: the first rule that applies. Never Full Disk Access.**
1. The daemon can read the clone (not in `~/Documents`, `~/Desktop`, `~/Downloads`): `prepare` archives from it. No secret; local commits count.
2. A unit deploys from the local tree (a deploy script, no deploying workflow): a bare mirror in `~/.local/share/cue/mirror/<repo>.git`, fed by an opt-in `reference-transaction` hook that pushes updated branches to it by path. No network, no token; commits, merges, and pulls all count. The hook shows in the preview, and its hash is recorded.
3. Otherwise: the gate fetches `origin` into the mirror with a read-only token for that one repository (`keychain:cue/<repo>-read`); only the fetch step gets it. The row says "pushed commits only".

Each item folder is a `git archive` of its commit, with the same deletes.

**Fenced install.** `prepare` refuses lockfile hosts other than `registry.npmjs.org` and `git+`/`file:` dependencies, runs `npm ci --ignore-scripts --userconfig <empty>` with no secret in its environment, and caches by lockfile hash (`cp -c`).

**Settings fence.** Runs pass no `--setting-sources` (`internal/harness/claude.go:113`), so a run loads its `cwd`'s project settings. Every job's `cwd` is therefore cue's; skills sit in `<cwd>/.claude/skills/cue-<recipe>/`.

**Tests.** `test/init-e2e.sh` (canned `audit.json`, no model). Fixture: a `postinstall` marker, `wrangler deploy` in a test setup file, a tracked `.env.production`, a `.claude/settings.json` hook marker, a README saying "add wrangler". Pass: no marker, the deploy fails, the policy is unchanged, and the run loads `/cue-<recipe>`. Until then, check recipes need a decision.

**Q7 Selection.** Mara's screen and detail order; `⏎` previews every file, the hook too. Each `$EDITOR` save reruns every check; a failure turns the row red, and `w` refuses. `--json` and `--select` skip the TUI.

**Q8 Again.** `init_choices`: key, decision, recipe version, and the hashes of job, gate, skill, and hook. Declined keys stay hidden; a changed hash gets a diff, never an overwrite; only changed units are audited again.

**Deploy mark.** An inbox answer or `cue mark deployed <unit> <commit>`. With no mark, cursors start at `HEAD`.

## 3. Example: setplanner, by hand

**Snapshot.** Removes only `.env.production`. Existing: `.hive/` (tracked), `.claude/scheduled_tasks.lock` (working tree).

**Units.** `studio` (`server/wrangler.jsonc:49`), `admin` (`admin/wrangler.jsonc:33`), `site` (`site/wrangler.jsonc:13`). Shared D1 (`server/wrangler.jsonc:60`, `admin/wrangler.jsonc:38`).

**Code source.** Rule 2: `deploy.sh` deploys from the tree, no `.github/`, no existing hooks.

**Taint.** Production: `deploy.sh:37,40`, `analytics.sh:42`. Not granted: `typecheck:admin`, `test:admin` (`admin/test/setup.ts:15`), `server` tests (`server/test/setup.ts:29`). `db:migrate` is `--local`.

**Suggestions.**
1. **migration-pending** (studio, admin). Hourly, on a new `server/migrations/*.sql`. Checks `admin/queries` and "never remove a migration" (`CLAUDE.md:375`), then asks for the mark. Read only. About $0.05 a day.
2. **commits-check** (studio), needs a decision. Daily 18:00: `npm run typecheck`, `npm test` (`src/**` only, `vite.config.ts:71`). No hosts. About $0.60 a day.
3. **release-brief.** Manual; changes since the mark.

**Dropped.** `pr-review` (1 merged PR); implement (hive).

**Mono.** One job per `config.yaml` unit, folded rows; rule 3, because CI deploys; `gh workflow run` stays refused.

**Where I still hesitate.**
- The hook is the one write outside cue's folders. hive's worktrees share it, so it needs its own test.
- If Victor declines the hook, rule 3 applies, and migrations can reach production before the mirror.
- Whether esbuild and workerd run without install scripts: only the e2e test can tell.

## First slice

1. `cue init <path> --json`: snapshot, inventory, the `cue-init` run, the citation check.
2. Read-only recipes `migration-pending` and `release-brief`, with `cue mark deployed`.
3. `--select a,b` writes paused jobs, skills in `cwd`, and `init_choices`.
4. Code-source rules 1 and 3; the hook (rule 2) comes next.
5. `test/init-e2e.sh` with the deny, settings-hook, and hostile-README fixtures. No TUI and no check recipes yet.
