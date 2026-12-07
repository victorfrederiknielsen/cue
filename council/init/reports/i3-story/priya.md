# Priya, iteration 3: Cite, fill, fence, follow the deploy

**Start:** Ada's "Cite, fill, fence", with every agreed change from the iteration 2 result.
**Changed:** one rule for the code source: a cue-owned mirror, fed from where the deploy reads. The step row gains `partial`.

## 1. The story

Victor runs `cue init ~/Documents/setplanner`:

```
518 tracked files; removed: .env.production (deny), 0 by secret pattern. One run, at most $1.50.
Deploys from: local tree (server/scripts/deploy.sh; no deploy workflow).
```

He presses `y`. Later he opens the inbox row. The preview of `migration-pending:studio` shows the job, the gate, the skill, and a `post-commit` hook that pushes `main` into cue's mirror. He selects it, leaves `commits-check` (`?`), and presses `w`. cue writes the paused job and the hook.

He commits migration `0006`. An item asks "deployed?" with the apply command. He deploys by hand and answers "yes". The step row says "main 0 ahead of production".

## 2. The mechanism

**Where a job gets the code (the rule).** A job reads only an archive from a bare mirror that cue owns (`~/.local/share/cue/mirror/<repo>.git`). The daemon never reads the user's tree and needs no Full Disk Access. The mirror is fed from where the deploy reads the code:
- **Local deploy** (a deploy script, no deploy workflow): a `post-commit` and `post-merge` hook in the user's clone pushes `main` to the mirror by file path. No network, no token. If a hook exists or `core.hooksPath` is set, cue shows the line to add instead.
- **CI deploy** (a workflow deploys on push), or no evidence: the gate fetches `origin` with a read-only token for that one repository. Only the fetch step gets it. `fires` says "pushed commits only".

**Snapshot (CLI, as the user).** `git archive HEAD`. Go records the signals first (`.hive/`, `.claude/scheduled_tasks.lock`, workflows, deploy files). It then deletes symlinks, `AlwaysDeniedPaths`, `.env*`, `.dev.vars*`, `.wrangler/`, `fixtures/private/`, `*.pem`, `*.key`, `.npmrc`, `.claude/`, `.mcp.json`, and files that match anchored secret patterns (`AKIA[0-9A-Z]{16}`, `ghp_[A-Za-z0-9]{36}`, `sk-[A-Za-z0-9]{20,}`, private-key headers). The start prompt names each removed file. cue never fetches.

**Q6 Where it runs.** `cue run job:cue-audit --once`, a hidden built-in job with an empty cue-owned cwd. It reads the snapshot, writes `out/`, runs `ls cat head grep wc`; no hosts, egress, env, agents, or MCP; `max_cost: 1.50`. The result waits in the inbox.

**Q1 Reach.** The snapshot and `inventory.json` (hashes, signals, commit rates, `FETCH_HEAD` age). With `--github`, the CLI adds `gh` counts and label names.

**Q5 Output.** `audit.json` against a schema: `units[]`, `steps[]` (idea to operate; automated, assisted, partial, manual, missing, or unseen), `shared[]`, `existing[]`, `source` (local or ci), `suggestions[] {recipe, unit, handoff, params, evidence[]}`, `dropped[]`, `ideas[]`. Every entry cites `{path, line, quote}`; no free text. Quotes lose control characters and stop at 120 characters.

**Q2 Units.** Go lists deploy files; the model groups them and cites route lines. Go finds shared bindings (one D1 `database_id`).

**Q3 Gates.** Kit templates with `kit.sum` and typed `vars`, watching the mirror's `main`, a glob, labels, or workflow runs. `prepare` archives the item's commit with the same deletes.

**Q4 Policy.** Go renders it from the recipe; parameters only narrow it. The refused table: `wrangler deploy|publish|secret|versions`, `wrangler … --remote`, `npx`, `npm exec`, `gh workflow run`, `git push`, `terraform apply`, `kubectl apply`. Go taints scripts that reach them (`npm run` chains, `*.sh`, `Makefile`, `spawn` in test setups). The detail block shows only production effects (deploy, publish, `--remote`, workflow run); `--local` is not one. Before writing, `cue guard test` runs on each refused entry; one allow, and cue writes nothing. No production host enters `policy.hosts`.

**Check jobs.** The sandbox is the fence: no hosts, no env, writes only to the item folder (`dist/` included). `prepare` refuses lockfile hosts other than `registry.npmjs.org` and `git+` or `file:` dependencies, runs `npm ci --ignore-scripts --userconfig <empty>` with no secret, caches by lockfile hash, and clones with `cp -c`. A check is `?` until `test/init-e2e.sh` passes.

**The e2e fixture.** A `postinstall` marker, a deploy in a test setup file, a tracked `.env.production`, a `.claude/settings.json` hook marker, and a hostile README. It passes when no marker exists, the deploy fails, `.env.production` is absent, the policy is unchanged, and the run loads `/cue-<recipe>` from its cwd.

**Q7 Selection.** Mara's screen; rows fold per recipe (`×7`). Detail: hand-off, does, fires, touches, refuses, runs and cost per day, evidence. Keys: `space`, `x`, `e`, `⏎` preview, `w`, `v`, `q`. Each save reruns every check; a refused command turns the row red, and `w` skips it. `--json` and `--select` skip the TUI.

**Writing.** Paused jobs with cwd `~/.local/share/cue/<repo>/`; skills in `<cwd>/.claude/skills/cue-<recipe>/`; the hook in `.git/hooks/`.

**Q8 Again.** `init_choices(repo, recipe, unit, decision, file sums, recipe_version)`. Only changed units are audited again. Declined keys stay hidden. A changed sum is a hand edit: a diff, never an overwrite. `deploy_marks(repo, unit, commit, at)`: only the user writes one (an inbox answer, or `cue mark deployed <unit> [commit]`). Without a mark, cursors start at `HEAD`.

## 3. Example: setplanner

**Source:** local (`server/scripts/deploy.sh`, no `.github/`).
**Units:** `studio` (`server/wrangler.jsonc:49`), `admin` (`admin/wrangler.jsonc:33`), `site` (`site/wrangler.jsonc:13`). Shared: the production D1 and `server/migrations`.
**Steps, studio:** spec manual · code assisted (hive) · check partial · merge manual · release none · deploy manual (`CLAUDE.md:21`) · operate unseen.
**Production:** `deploy.sh:37`, `admin/scripts/analytics.sh:42` (`--remote`). Refused, not production: `typecheck:admin` (`npx`), the test setups (`npx wrangler`).

1. **`migration-pending:studio`**, hourly, on a new `server/migrations/*.sql`. Checks `admin/queries` and "never remove a migration" (`CLAUDE.md:375`); asks "deployed?". Read only. About $0.05 a day.
2. **`commits-check:studio`**, `?`, daily: root `vitest run` and `npm run typecheck`. `server` and `admin` tests need `wrangler dev`, so check stays "partial". About $0.50 a day.
3. **`release-brief`** per unit, manual: commits since the mark.
4. **`docs-drift`**, weekly.

Dropped: `pr-review` (1 merge PR).

**Mono:** source ci (`ci-merge.yaml`); one job per `config.yaml` root, folded; Kargo unseen.

## First slice

1. `cue init <repo> --json`: snapshot, inventory, audit run, citation checks.
2. Two read-only recipes, `migration-pending` and `release-brief`, with deploy marks.
3. Local source only: the mirror and the hook.
4. `--select` writes paused jobs and `init_choices`.
5. `test/init-e2e.sh` with the hostile fixture and a canned `audit.json`.
