# Iteration 1, Story: Ada — "Fenced catalogue"

The LLM picks job shapes from a catalogue that ships with cue, fills typed params, and cites evidence. Go writes every gate, policy, and deny rule. At worst, hostile text causes a wrong suggestion of a checked shape, shown with its evidence.

## 1. Story

Victor runs `cue init repo ~/src/setplanner`. cue shows the audit's policy (read the clone, no network, no secrets) and its cap, `max_cost: 1.50`. He confirms. The TUI then shows three units, the path of each, and four suggestions, each with a "refuses" line. He declines one, changes a trigger, and presses enter. cue writes three paused jobs that pass `cue validate`. A week later he runs init again. It shows only what changed.

## 2. Mechanism

**Where it runs (Q6).** An ordinary cue run of a built-in job, `init-audit`. Go builds its policy, so no file can change it:
- `read`: the clone, minus the deny globs.
- `commands`: `ls`, `cat`, `head`, `grep`, `wc`, `git log`, `git ls-files`, `git show`.
- `write`: only `<run>/audit.json`.
- No egress, hosts, or env. A `max_cost` cap.

**Reach (Q1).** Local files only by default. With `--github`, cue itself runs `gh` in the daemon before the run. It passes only counts and names (issues, PRs, labels, workflows and their last result), never issue or PR text, the easiest injection path. The guard always denies `.env*`, `.dev.vars*`, `.wrangler/`, `~/Library/Preferences/.wrangler`, and `fixtures/private`; these join `AlwaysDeniedPaths` for every job. The walk skips `node_modules`, `dist`, `.claude/worktrees`, and any path that `git ls-files` does not list, so one piece of evidence counts once.

**Output (Q5).** `audit.json` is typed:
- `units[]`
- `handoffs[] {unit, from, to, state: automated|manual|missing|unseen, evidence[]}`
- `suggestions[] {template, unit, handoff, params, evidence[]}`

Evidence is `{path, line, quote}`. The audit never emits YAML, policy, hosts, commands, secrets, or gate code. A hand-off with no catalogue template is reported as a gap, with no job.

**How cue checks it.** Go does each check:
1. Each citation exists and holds its quote, or cue drops it.
2. Each param matches its template's pattern.
3. Each path param is inside the clone and outside the deny globs.
4. A suggestion that duplicates existing automation (`.github/workflows`, `.hive/config.toml`, `.claude/scheduled_tasks.lock`) becomes a report line.
5. Quotes lose control characters and are cut to 120 characters before display.

**Gates (Q3).** Each template names a kit gate that ships with cue: a new commit on a branch, a new file under a glob, a label, or a workflow run. The LLM fills the gate's `t` params only. `gateInit` writes the gate with its `kit.sum`, and `--describe` checks its types. No generated code runs outside the sandbox.

**Policy (Q4).** Each template has a policy builder in Go. Each grant comes from a param with evidence: `tests: "npm test"` cites `package.json:11`. Production effects come from a fixed table in Go:
- `wrangler deploy|publish|secret|versions`, and `wrangler … --remote`
- `npx`, `npm exec`, `pnpm dlx`
- `gh workflow run`, `gh run rerun`
- `terraform apply`, `kubectl apply`

The audit adds repository scripts that call these (`server/scripts/deploy.sh:37`), and cue confirms each against the table. All of them join `egressCommands` and the deny rules. Production hosts such as `api.cloudflare.com` never enter `policy.hosts`, so the sandbox blocks a deploy that hides in a changed `npm test` script. Before writing a job, cue runs `cue guard test` on every production command. If any of them is allowed, cue does not write the job. A Go test in the catalogue proves each refusal.

**Units (Q2).** A unit is a deploy config with evidence: a `wrangler.jsonc`, a `config.yaml` service root, or a `Dockerfile` that a workflow builds. A shared binding (a D1 `database_id`) or a `migrations_dir` outside the unit joins two units on one hand-off.

**Selection (Q7).** Each suggestion shows these fields, in this order:
1. Unit and hand-off
2. What it does
3. Trigger
4. Touches
5. Refuses
6. Runs and cost per day
7. The first piece of evidence (`e` shows all)

In the TUI the user edits params only, checked against each pattern, with an inline error. `$EDITOR` opens the draft YAML. A draft that fails `cue validate` stays a draft.

**Again (Q8).** A key identifies each suggestion: the template, the unit, and a hash of the params. Each written job carries `# cue-init: <key> <sum>`. If the sum differs, the user edited the job by hand, and init never overwrites it. Declined keys go to `~/.local/state/cue/init/<repo>.json`, which no run can read. `--reconsider` offers them again. Init shows the clone's HEAD date and warns when it is more than 7 days old. It never fetches.

## 3. Example: setplanner

**Units:**
- `setplanner`: the app and the server (`server/wrangler.jsonc:45`).
- `mixpoint-admin` (`admin/wrangler.jsonc:30`). It shares the production D1 database and `../server/migrations` with `setplanner`.
- `mixpoint-site` (`site/wrangler.jsonc:5`).

**Hand-offs:**

| From | To | State | Evidence |
|---|---|---|---|
| design doc | branch | manual | `docs/design/*.md` |
| commit | check | missing | no `.github/` |
| migration merged | applied | manual | `deploy.sh:37` |
| main | production | manual, the user's go-ahead only | `CLAUDE.md:21` |
| production | operations | unseen | the audit cannot see Cloudflare |

**Suggestions:**
- **`main-check`**: `every: 2h`; the gate reports a new HEAD on `main`; the skill runs the tests and the typecheck. Policy: `npm test` and `npm run typecheck`, no egress, `daily_cost: 4`.
- **`migration-pending`** (setplanner and admin): the gate reports a new `server/migrations/*.sql`. The skill checks the SQL against "never remove a migration" (`CLAUDE.md:375`). It prepares the `--remote` apply command for Victor, and the item waits in the inbox. Policy: read only.
- **`design-drift`**: `every: 1d`, on a changed `docs/design/*.md`. The skill checks the doc against the code paths it names. Policy: read only.
- **`site-check`**: declined.

Every suggestion refuses `wrangler deploy`, `npx …`, `wrangler … --remote`, and `deploy.sh`.

**Mono:** units come from the 26 roots in `config.yaml`, and each `db-migrate-*` workflow gives one `migration-pending` per service. `gh workflow run` stays refused, and the list is grouped by unit.
