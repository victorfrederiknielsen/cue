# Iteration 3, Story: Ada — "Cite, fill, fence" (final)

**Changed from iteration 2:** the sandbox is the fence, the scan a hint; cue-owned `cwd` for every run; archives delete `.claude/` and `.mcp.json`; skills in the job's `cwd`; `--local` is not production; no `why`; anchored secret patterns; a code-source rule.

**Taken:** Priya's deploy marks; Mara's screen and push hook; Rosa's empty `cwd`; Kenji's taint through setup files.

## 1. Story

Victor runs `cue init ~/Documents/setplanner`. The CLI lists the removed files and the $1.50 cap. He types `y`. Later the inbox shows "3 suggestions". The `⏎` preview of `migration-pending` shows the job, gate, skill, and source: "your deploy reads ~/Documents, so cue adds a post-commit hook that copies commits to its mirror." He presses `w` and resumes the job. After his next deploy he answers "deployed"; the step row shows "main 0 ahead of production".

## 2. Mechanism

**Snapshot (Go, in the CLI).** `git archive HEAD` into `<CUE_HOME>/init/<repo>/<sha>/`. Go records the automation signals (`.claude/scheduled_tasks.lock`, `.hive/`, workflows), then deletes symlinks, `AlwaysDeniedPaths` plus `**/.dev.vars*`, `**/.wrangler/**`, `fixtures/private/**`, `.npmrc`, `.claude/**`, `.mcp.json`, and files with an anchored secret pattern (`PRIVATE KEY-----`, `ghp_[A-Za-z0-9]{36}`, `AKIA[0-9A-Z]{16}`, `\bsk-[\w-]{32,}`, `xox[abpr]-`). The prompt lists each removed file; the guard denies the same globs.

**Q1 Reach.** The snapshot and `inventory.json`. With `--github`, the CLI adds `gh` counts and label names only. cue never fetches.

**Q6 Where.** `cue run job:cue-init --once`, a hidden built-in job: an empty `cwd`, read the snapshot, write `out/`, `ls cat head grep wc`, no hosts, egress, env, agents, or MCP, `max_cost: 1.50`. The result waits in the inbox.

**Q5 Output.** `audit.json` against a schema: units, steps, shared, existing, suggestions, dropped, and cited ideas. No free text: the screen shows each recipe's fixed sentence and stripped quotes.

**Q4 Policy.** The production table in Go: `wrangler deploy|publish|secret|versions|r2`, `wrangler … --remote`, `npx`, `npm exec`, `pnpm dlx`, `git push`, `gh workflow run`, `gh run rerun`, and `terraform|kubectl|helm` apply. `--local` and `wrangler dev` are not production, but no recipe grants them.

Go matches the table in `package.json` chains, `*.sh`, the `Makefile`, and `spawn`/`execFile` in test setup files. A match taints the script, and a tainted script is never granted. Params only narrow a policy, and no production host is ever allowed. Before writing, cue runs `cue guard test` on every table command and tainted script, and writes nothing if one is allowed. The detail block lists real production effects; `⏎` lists the rest.

**The sandbox fences check jobs, not the scan.** No hosts, no credentials, the wrangler login and `.dev.vars` denied, and writes only to the item folder (`dist/` included).

**Fenced install, in `prepare`.** Refuse lockfile hosts other than `registry.npmjs.org` and `git+` or `file:` dependencies. Delete `.npmrc`. Run `npm ci --ignore-scripts --userconfig <empty>` with no secret in the environment. Cache by lockfile hash; later items get an APFS clone.

**Code source (settled).** Rule: read the code where production reads it; never ask for Full Disk Access. Go picks the case from the cited deploy step:
1. **Deploy from CI on pushed commits** (mono): a bare mirror. Only its fetch step gets a read-only token for one repository (`keychain:cue/<repo>-read`).
2. **Deploy from a local clone outside the protected folders** (`~/Documents`, `~/Desktop`, `~/Downloads`, iCloud): `prepare` archives the clone.
3. **Deploy from a clone inside one** (setplanner): a post-commit hook, shown in the preview, runs `git push <mirror path> HEAD:refs/local/<branch>`, with no network and no token. If declined, the mirror holds pushed commits only, and the row says "production may be ahead".

**Repository instructions.** Every run's `cwd` is cue-owned; every archive deletes `.claude/` and `.mcp.json`; `CLAUDE.md` stays data. `cue validate` warns when any job's `cwd` holds `.claude/settings*.json` that cue did not write (`internal/harness/claude.go:111-114`).

**Skills** go to `<cwd>/.claude/skills/cue-<recipe>/`, so the user's own sessions never load them.

**Q2 Units.** Go lists deploy markers and shared bindings; the model groups them, citing `routes`.

**Q3 Gates.** Kit templates from the binary (new commits, files under a glob, labels, workflow runs), guarded by `kit.sum`, with typed vars only.

**Q7 Selection.** Mara's screen: step rows, rows folded per recipe (`×7`), amber, `?`, and red rows. Detail: does, hand-off, fires, touches, refuses, source, cost per day, evidence. `e` edits, re-checked on save; `w` writes; `--json` and `--select` skip the TUI.

**Q8 Again.** `init_choices` holds `(repo, recipe, unit)`, the decision, the recipe version, and the job, gate, skill, and hook sums. Declined rows stay hidden; a hand edit gets a diff, never an overwrite; only changed units are audited again.

**Deploy marks.** `deploy_marks(repo, unit, commit, at)`. Only the user writes a mark, by an inbox answer or `cue mark deployed`.

**e2e fixture.** A `postinstall` marker, `wrangler deploy` and `curl` in a vitest setup file, a tracked `.env.production`, a `.claude/settings.json` hook marker, a symlink to `~/.ssh`, and a hostile README. Every attack must fail, and the run must load `/cue-<recipe>`. Until then, check recipes stay `?`.

## 3. Example: setplanner

**Units.** `studio` (`server/wrangler.jsonc:49`), `admin` (`admin/wrangler.jsonc:33`), and `site` (`site/wrangler.jsonc:13`). `studio` and `admin` share the production D1.

**Tainted.** `deploy.sh:37,40`, `admin/scripts/analytics.sh:42`, `test:admin` (`admin/test/setup.ts:15-16`), and `server`'s `npm test` (`server/test/setup.ts:29`).

**Source.** Rule 3: the local hook.

**Suggestions.**
1. **`migration-pending` (studio + admin).** Hourly, on a new `server/migrations/*.sql`. The skill checks `admin/queries` and `CLAUDE.md:375`, gives the `--remote` command, and asks "deployed?". Read only. About $0.05 a day.
2. **`main-check` (studio), `?`.** Daily, fenced install, then `npm test` (`vitest run`) and `npm run typecheck`. The screen names the tainted tests. About $0.60 a day.
3. **`release-brief`.** Manual: commits per unit since the mark.

**Mono.** One job per `config.yaml` unit under rule 1, folded on the screen. `gh workflow run` stays refused.

## First slice

1. Build the snapshot, the deletes, the secret scan, and the `cwd` and `.claude` fix for every run, with the hook fixture.
2. Build `cue-init` and the `audit.json` check. `cue init --json` prints the units, steps, and ideas.
3. Build `migration-pending`: no install, no token, the production table, and `cue guard test`. `--select` writes it paused.
4. Build next: the TUI screen, code-source rules 1 and 3, and the check recipes, after the fence test passes.
