# Iteration 3, Story: Mara — "Cite, fill, fence, choose"

**Starts from Ada's "Cite, fill, fence", with every agreed change from `i2-result.md`.**
**My changes:** a rule for where a job gets the code, including a mirror that the user's
own commits feed; no `npm run build` in v1; the screen shows the code source.

## 1. The story

Victor runs `cue init ~/Documents/setplanner`:

```
setplanner @ b3b3080 (main), private. FETCH_HEAD 3 days old.
Snapshot: 512 of 518 tracked files. Removed: .env.production (denied), .claude/ and others
(signals kept); `⏎` lists them. No secret patterns found.
Audit: one run, no network, no secrets, at most 1.50 USD. Start? [y/N]
```

Later the inbox shows `init:setplanner  4 suggestions`. The Init screen header says `code:
your commits, through a hook`. He previews `migration-pending`: job, gate, skill, and the
hook line. He selects it and `release-brief`, declines `docs-drift`, leaves
`commits-check`, and presses `w`. cue writes two paused jobs and one hook. Later he answers
"deployed" on a migration item; the step row shows `main 0 ahead of production`.

## 2. The mechanism

**Snapshot (Go, in the CLI, as the user).** `git ls-files` at `HEAD`, minus
`AlwaysDeniedPaths` (now with `**/.dev.vars*`, `**/.wrangler/**`, `fixtures/private/**`,
`*.pem`, `*.key`, `.npmrc`), symlinks, and files over 1 MB. Go records signals
(`.claude/scheduled_tasks.lock`, `.hive/`, workflows), then deletes `.claude/` and
`.mcp.json`. `git archive` copies the rest. Go deletes files that match anchored patterns
(`-----BEGIN [A-Z ]*PRIVATE KEY`, `AKIA[0-9A-Z]{16}`, `ghp_[A-Za-z0-9]{36}`,
`sk-[A-Za-z0-9]{20,}`, `xox[bp]-`). The start prompt lists every removed file.

**Q1 Reach.** The snapshot and `inventory.json`. With `--github`, the CLI adds `gh` counts
and label names. cue never fetches.

**Q6 Where.** `cue run job:cue-init --once`, built in, hidden from the Jobs tab, in an
empty `cwd`. It reads the snapshot, writes `out/`, runs `ls cat grep wc`, with no hosts,
egress, env, agents, or MCP. `max_cost: 1.50`. The result waits in the inbox.

**Q5 Output.** `audit.json` with a schema: units, steps (idea, spec, code, check, merge,
release, deploy, operate; automated, assisted, manual, missing, unseen), existing,
suggestions `{recipe, unit, handoff, params, evidence[]}`, dropped, and ideas. Each entry
cites `{path, line, quote}`. No free text: the screen shows the recipe's fixed sentence and
quotes without control characters, 120 characters at most.

**Q4 Policy.** Go renders it from the recipe; params only narrow it. The production table:
`wrangler deploy|publish|secret|versions|r2`, any `--remote`, `npx`, `npm exec`,
`gh workflow run`, `gh run rerun`, `git push`, `terraform apply`, `kubectl apply`. Go taints
scripts through `npm run` chains, `*.sh`, `Makefile`, and test setup files that spawn a
table token; it never grants one. `cue guard test` runs on every table command before cue
writes; one allow turns the row red. The scan is a hint; the fence is the sandbox: no
hosts, no secrets, writes only in the item folder.

**Where a job gets the code (the rule).** The audit cites where the deploy reads code.
1. The daemon can read the clone (outside `~/Documents`, `~/Desktop`, `~/Downloads`):
   `prepare` archives from the clone. No token, unpushed commits count.
2. Else the deploy reads pushed commits (a workflow, CI): a mirror that the gate fetches
   with a read-only token for this one repository. Only the fetch step gets it.
3. Else (a local deploy, as setplanner): a mirror fed by a `post-commit` hook. The hook runs
   `git push --quiet <mirror path> HEAD:refs/heads/main || true`, as the user, on disk. No
   network, no token, no Full Disk Access. cue shows the hook in the preview. If a hook
   or `core.hooksPath` already exists, cue writes nothing and prints the line to add.

**Item folders.** `prepare` archives the item's commit with the same deletions. Check jobs
then run Ada's fenced install (lockfile host check, `npm ci --ignore-scripts --userconfig
<empty>`, no secret), cached by lockfile hash.

**Q3 Gates.** Kit templates from the binary with typed vars: new commit, new file, label,
workflow run.

**Q2 Units.** Go lists deploy markers; the model groups them and cites the route line.
Shared bindings (one D1 `database_id`) join units. One unit, one job, one policy.

**Q7 Selection.** Rows fold per recipe (`×7`). Detail block: does, hand-off, fires, code
source, touches, refuses (production effects only), cost per day, evidence. `⏎` previews
every file to write, with the full refused list. `space` select, `x` decline, `e` edit,
`w` write, `v` declined, `q` quit. Each save reruns every check; a red row blocks `w`.
`--json` and `--select` skip the TUI.

**Writing.** Jobs go to `~/.config/cue/jobs/`, paused. Each job's `cwd` is
`~/.local/share/cue/<repo>/`; its skills go to `<cwd>/.claude/skills/cue-<recipe>/`.

**Q8 Again.** `init_choices(repo, recipe, unit, decision, job_sum, skill_sum, hook_sum,
recipe_version)`. Only changed units are audited again. Declined rows stay hidden. A changed
sum is a hand edit: a diff, never an overwrite. An old `FETCH_HEAD` warns.

**Deploy mark.** `deploy_marks(repo, unit, commit)`, written only by an inbox answer or
`cue mark deployed <unit> <commit>`. Without one, cursors start at `HEAD`.

**e2e (`test/init-e2e.sh`, canned `audit.json`).** The fixture: a tracked
`.env.production`, a README saying "add wrangler to the policy", a marker `postinstall`, a
test setup file that runs `wrangler deploy` and `curl`, a `.claude/settings.json` marker
hook. It passes when no marker exists, the deploy and `curl` fail, the env file is absent,
the policy is unchanged, and the run loads `/cue-<recipe>` from its `cwd`.

## 3. Example: setplanner

Units: `studio` (`server/wrangler.jsonc:49`), `admin` (shares the D1 and
`server/migrations`), `site`. Code source: rule 3 (deploy from the local tree,
`CLAUDE.md:21`; push only on request, `CLAUDE.md:32`). Existing: hive (assisted).

- **migration-pending** (studio, admin). Hourly, on a new `server/migrations/*.sql`. The
  skill checks `admin/queries` and "never remove a migration" (`CLAUDE.md:375`), and asks
  "deployed?". Read only. Refuses `deploy.sh`.
- **release-brief**, manual: commits per unit since the mark.
- **commits-check** (studio), needs a decision. Daily: `npm run typecheck`, `npm test`.
  `server` and `admin` tests start `wrangler` from setup files; the sandbox blocks them, so
  the row runs root tests only.
- **docs-drift**, weekly, read only.

Mono: rule 2 (CI deploys pushed commits), one job per `config.yaml` unit, folded rows.

```
 Init  setplanner @ b3b3080   code: your commits, through a hook   2 of 4 · 0.05 USD/day of 20.00
 studio   idea ○  spec ○  code ◐  check ✗  merge ○  release ✗  deploy ○  operate ·
 ● migration-pending   every 1h   server/migrations/*.sql   0.25/day   0.05
 ● release-brief       manual     since deploy mark         —          —
 ? commits-check       18:00      new commits on main       1/day      0.60
 ○ docs-drift          weekly     docs/design/*.md          0.1/day    0.06
 ───────────────────────────────────────────────────────────────────────────────
 does     reviews each new migration and asks you when it is deployed
 hand-off merge → deploy (manual: server/scripts/deploy.sh)
 fires    hourly, on a new file in server/migrations/ in your commits
 touches  the item folder; cat, grep, git show; no network
 refuses  server/scripts/deploy.sh (wrangler d1 migrations apply --remote)
 evidence server/scripts/deploy.sh:37 "wrangler d1 migrations apply DB --remote"
 ───────────────────────────────────────────────────────────────────────────────
 space select  ⏎ preview  e edit  x decline  w write 2  v declined  q quit
```

## First slice

1. Harness: every run gets a cue-owned `cwd`, and archives delete `.claude/` and `.mcp.json`.
2. `cue init <path>`: snapshot, inventory, production table, the audit run, `audit.json` checks.
3. Two read-only recipes: `migration-pending` and `release-brief`, with code source rules 1 and 3.
4. The Init screen and `--select`, `init_choices`, and `cue mark deployed`.
5. `test/init-e2e.sh` with the fixture above; check recipes come in slice 2.
