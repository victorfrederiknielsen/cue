# Iteration 2, Story: Mara — "Cite, fill, choose"

**Taken from Kenji:** the Go inventory (`git ls-files` minus deny globs), the typed
`audit.json` with `dropped[]` and `ideas[]`, recipes that ship a skill, the store table, the
cursor at `HEAD`, and `--resume`.
**Changed:** check jobs read a cue-owned mirror, never the user's tree; skills go to the
job's `cwd`, not `~/.claude/skills`; no model text enters any written file; the inbox
carries the result (mine); edits are checked again on save (mine). **Adopted:** Ada's
production table and `cue guard test`, Priya's step row and user-recorded deploy mark,
Rosa's `cue run --once`, `--json`, `--select`.

## 1. The story

Victor runs `cue init ~/Documents/setplanner`:

```
setplanner @ b3b3080 (main). FETCH_HEAD 3 days old.
Snapshot: 512 of 518 tracked files. Left out: .env.production (denied), 5 files over 1 MB.
Audit: one run, no network, no secrets, at most 1.50 USD. Start? [y/N]
```

He types `y`. Later the inbox shows `init:setplanner  4 suggestions wait for you`. `⏎`
opens the Init screen. He reads the step rows, previews one job, edits a schedule, and
quits. Next morning he opens the inbox row, selects two rows, and presses `w`. cue writes
two paused jobs.

## 2. The mechanism

**Snapshot (CLI, the user's rights).** cue lists `git ls-files` at `HEAD` and removes
`AlwaysDeniedPaths` plus new `**/.dev.vars*` and `**/.wrangler/**`. It also removes
symlinks (one could point at `~/.ssh`), files over 1 MB, and binaries. It copies the rest
with `git archive` into `~/.local/share/cue/init/setplanner/b3b3080/`. cue never fetches;
it warns when `FETCH_HEAD` is older than 7 days.

**Facts (CLI).** Commits per day per path from `git log`. With `gh` signed in, the CLI
(not the daemon) adds counts of PRs, issues, and workflow runs, never their text.

**Q1 Reach, Q6 Where.** `cue run job:init --once`: a built-in job, hidden from the Jobs
tab. It reads only the snapshot and the facts, writes `out/`, runs `ls cat head grep wc`,
with no hosts, egress, or env, and `max_cost: 1.50`.

**Q5 Output.** `audit.json`: `units[]`, `steps[]` (Priya's fixed row: idea, spec, code,
check, merge, release, deploy, operate; state `automated|manual|missing|unseen`),
`existing[]`, `suggestions[] {recipe, unit, handoff, params, evidence[]}`, `dropped[]`,
`ideas[]`. Every entry cites `{path, line, quote}`. A recipe ships its skill, so no skill
is missing.

**Checks (Go).** Schema; each quote at its line; each param against its pattern (a glob
inside the repository, a branch name, a `package.json` script that exists); unit names as
slugs. Then the render: job YAML, kit gate, skill, `cue validate`, `--describe`.

**Q4 Policy.** Go builds it from the recipe. Ada's production table (`wrangler deploy`,
`wrangler … --remote`, `npx`, `npm exec`, `gh workflow run`, `git push`, …) joins
`egressCommands`. Go matches the table's tokens in `package.json` scripts and `*.sh`. A
script that contains one becomes refused too. Before writing, cue runs `cue guard test` on
each refused command. If one passes, cue writes nothing for that row. No production host
enters `policy.hosts`.

**Q3 Gates.** Kit templates from the binary with typed vars: new commit, new file under a
glob, a label, a workflow run. The gate keeps a cue mirror, `~/.local/share/cue/repos/
setplanner.git`, fetched with `GH_TOKEN`. `prepare` writes the item's commit into the item
folder with `git archive`, minus the same deny list. So a run never sees `.dev.vars`,
untracked `.env`, or `~/Documents`, and needs no Full Disk Access.

**Hostile text.** Only typed params enter a job, a skill, or a gate. `why` and `ideas[]`
show as dim quotes with the cited path: no control or ANSI characters, 120 at most.

**Q2 Units.** Go lists deploy markers (`wrangler.jsonc`, `Dockerfile`, service map
entries). The model groups them and cites shared bindings (one D1 `database_id` in two
files). Each unit gets its own job and policy.

**Q7 Selection.** The screen below. Rows fold per recipe across units (`×7`), and `⏎`
unfolds or previews. The detail block, in order: does, hand-off, fires, touches, refuses,
runs and cost per day, evidence. Keys: `space` select, `x` decline, `e` edit, `⏎`
preview (job, gate, skill, with sums), `w` write, `v` declined, `q` quit. Amber rows wait
for you. `?` amber rows need a decision and are never preselected. Red rows fail a check,
and `w` skips them. On save of an edit, cue reruns every check. An edit that grants a
refused command turns red. An edit that adds a host or a write path stays amber and
names the grant in the detail block. `--json` and `--select a,b` do the same without the
TUI.

**Writing.** Jobs go to `~/.config/cue/jobs/`, paused, with `cwd`
`~/.local/share/cue/setplanner/`. The skill goes to `<cwd>/.claude/skills/cue-<recipe>/`,
so the user's own Claude Code sessions never load it.

**Q8 Again.** Rosa's table `init_choices(repo, recipe, unit, state, job_sum, skill_sum,
recipe_version)`. A second init rereads changed units only and hides declined rows. A
changed sum is a hand edit: cue shows a diff, never overwrites. A new `recipe_version`
offers a diff.

**Deploy mark.** A `migration-pending` item asks "applied?" in the inbox. The user's
reply records the commit as the unit's mark. cue never guesses one.

**Tests.** `test/init-e2e.sh` runs a fixture with a canned `audit.json`. A fixture whose
`test` script calls `wrangler deploy`, with a dependency whose `postinstall` calls `curl`,
must fail. The check recipe loses its `?` only when that test passes.

## 3. Example: setplanner

Units: `studio` (`server/wrangler.jsonc`; app and server, one Worker), `admin` (shares the
production D1 and `../server/migrations`), `site` (static). Existing: `.hive/config.toml`
(design cards, started by hand).

Suggestions:

- **migration-pending** (studio, admin). `every: 1h`, gate: new file in
  `server/migrations/`. Skill checks `admin/queries` against the SQL, gives the apply
  command, and asks "applied?". Read only. Refuses `deploy.sh` (Go matched `wrangler` at
  line 37), `npx`, `wrangler`. About 0.25 runs a day.
- **commits-check** (studio), `?`. `cron: 0 18 * * *`, one item a day with key `main`.
  `prepare`: `npm ci --ignore-scripts` from the lockfile. Run: `npm run typecheck`,
  `npm test`. Go dropped `typecheck:admin` (calls `npx wrangler`) and `cd server && npm
  test` (starts `wrangler dev`). No hosts. About 0.50 USD a day.
- **docs-drift** (studio). Weekly; finds changed code under a design doc that did not
  change. Read only.
- **release-brief**, manual: commits per unit since the deploy mark.

Dropped: `pr-review` (4 PRs ever). Idea: "nothing runs `admin` tests" (`admin/README.md`).

Mono: one job per `config.yaml` unit, one fold per recipe (`migration-pending ×7`).

```
 Init  setplanner @ b3b3080        2 of 4 selected · 0.05 USD/day of 20.00 · 1 dropped
 studio   idea ○  spec ○  code ○  check ✗  merge ○  release ✗  deploy ○  operate ·
 ● migration-pending   every 1h   server/migrations/*.sql   0.25/day   0.05
 ? commits-check       18:00      new commits on main       1/day      0.50
 ○ docs-drift          weekly     docs/design/*.md          0.1/day    0.06
 ● release-brief       manual     since deploy mark         —          —
 ──────────────────────────────────────────────────────────────────────────────
 does     installs from the lockfile without scripts, runs typecheck and tests
 hand-off code → check (missing: no .github/)
 touches  item folder only; npm ci --ignore-scripts in prepare; no hosts
 refuses  npx, wrangler, server/scripts/deploy.sh, npm run typecheck:admin
 decide   install scripts stay off; a package that needs one fails the run
 evidence CLAUDE.md:43 "npm test"
 ──────────────────────────────────────────────────────────────────────────────
 space select  ⏎ preview  e edit  x decline  w write 2  v declined  q quit
```
