# Iteration 1, Story: Mara — "Drafts first"

The audit never writes a job. It picks recipes from a fixed catalog and cites evidence.
cue turns each pick into a draft job, checks it, and puts the drafts on one screen. The
user selects. cue writes nothing until the user presses `w`.

## 1. The story

Victor owns setplanner. He runs `cue init ~/Documents/setplanner`.

cue answers before it spends money:

```
Audit setplanner at b3b3080 (main).  origin/main fetched 3 days ago: up to date.
Reads 1,412 tracked files. Skips .env*, .dev.vars, fixtures/private (always denied).
One run, cap 2.00 USD. Start? [y/N]
```

He types `y`. The audit is an ordinary run of the built-in job `init:setplanner`, visible
in the Runs tab. Six minutes later the inbox shows `init:setplanner  4 suggestions wait for
you`. He presses `⏎`, and the Init screen opens. He reads each detail block, deselects one
row, and edits a schedule in `$EDITOR`. He quits, and the inbox row stays. Next day he
presses `w`. cue writes three job files, all paused, and prints `cue resume job:<name>`.

## 2. The mechanism

**Snapshot.** cue (not the model) exports `git archive HEAD` into
`$CUE_HOME/init/setplanner/tree/`, minus the always-denied paths. Only tracked files enter,
so `node_modules`, `dist`, and `.claude/worktrees/*` never count twice.

**Facts.** Also before the run, cue collects counts: commits per day per path (from
`git log`), and, when `gh` is signed in, PRs, issues, and workflow runs per week. It
collects numbers and label names only, never titles or bodies. The counts feed the cost.

**The run.** Policy: read only the snapshot, write only `out/`, commands `ls cat grep
head wc`, no egress, no secrets, `max_cost: 2.00`. Repository text is data in the prompt,
fenced and labelled untrusted.

**Output.** One file, `out/audit.json`: units (each with a deploy file as evidence),
shared resources, path steps per unit (`automated`, `manual`, `missing`, `unseen`), existing
automation, and picks. A pick is `{recipe, unit, handoff: {from, to}, params, evidence:
[{path, line, quote}], why}`.

**Checks (Go).** cue validates the schema, then each quote at its path and line in the
snapshot, then each `params` against the recipe's types. A failed check drops the pick and
lists it under "Dropped". Then cue renders the draft job and gate file, runs
`cue validate`, the kit's `--describe`, and the recipe's refusal test, and computes cost.

**Recipes.** A recipe holds a gate template, a prompt template, a policy template, and the
production commands it must refuse. v1 ships about seven: `pr-review`, `failed-run`,
`issue-triage`, `migration-pending`, `head-check`, `doc-drift`, `release-notes`. The model
fills parameters and a short repository note; it writes no code and no policy.

**Selection.** The Init screen, below. Undecided rows are amber (they wait for you),
declined rows are dim, broken drafts are red. `space` selects, `e` edits, `x` declines,
`w` writes the selected drafts. `e` opens the draft YAML in `$EDITOR`. On save cue runs
every check again. A failure turns the row red, the detail block shows the first error with
its line, and `w` refuses while a selected row is red. An edit that allows a refused
production command shows that command in red in the detail block.

**Writing.** cue writes the selected jobs to `~/.config/cue/jobs/`, paused, and records
in `$CUE_HOME/init/setplanner/decisions.json`: per suggestion its fingerprint (recipe +
unit + main parameter), the decision, and the sha256 of the file that cue wrote.

**Second init.** A new snapshot and a new audit. cue matches picks to decisions by
fingerprint. It hides unchanged and declined rows (`v` shows them). A new pick is amber. A
changed pick whose job file still has cue's sha256 offers an update as a diff. A
hand-edited file is never changed; the row says "edited by you" and shows the diff only.
A job whose evidence is gone shows "evidence gone" and the `cue rm` command.

### The open questions

1. **Reach:** the tracked snapshot plus cue-collected counts; the run has no `gh` and no
   network.
2. **Units:** a unit is a deploy file (`wrangler.jsonc`, a Dockerfile, a service map
   entry), cited; a shared resource is a binding that two units cite.
3. **Gates:** a hand-off maps to a recipe's gate template (watch files, HEAD, PRs,
   labels, workflow runs); no generated gate code.
4. **Policy:** cue renders it from the recipe; evidence fills only paths and test
   commands; the egress list gains `wrangler`, `npx`, `gh workflow run`.
5. **Output:** typed picks, not YAML; jobs use the `prompt` field, so no skill is missing;
   an existing repo skill may be cited instead.
6. **Where:** an ordinary cue run of a built-in job, visible in Runs, capped.
7. **Selection:** fields in the order shown below; editing in `$EDITOR`, checked on save.
8. **Again:** fingerprint match, `decisions.json` remembers each "no", and cue compares
   HEAD with `origin` and the fetch time before the audit.

## 3. Example: setplanner

Units: `app+server` (`server/wrangler.jsonc`, deployed by `server/scripts/deploy.sh`),
`admin` (`admin/wrangler.jsonc`), `site` (`site/wrangler.jsonc`). Shared: the production
D1, which `admin` binds and whose migrations live in `server/migrations`.

Path: idea in `docs/design/*.md` (manual) → commit to `main` (manual, 246 in 30 days, 4
PRs ever) → checks (`missing`: no `.github/`) → migrate and deploy (`manual`, the user's
go-ahead, `CLAUDE.md:21`) → operate (`unseen`). Existing automation: `.hive/config.toml`,
reported, not repeated.

Suggestions:

- **head-check** (all units; commit → checked). Cron 02:00, gate: new HEAD on `main`.
  Prompt: run `npm run typecheck`, `npm test`, `npm run build` (cited at `CLAUDE.md:41-45`);
  an item per failure. Policy: read the clone, those three commands, no egress. Refuses
  `wrangler`, `npx`, `deploy.sh`. 1 run a day, about 0.40 USD.
- **migration-pending** (app+server, admin; merged → applied). Gate: a new file in
  `server/migrations/`. Prompt: check `admin/queries` against the new schema; the item
  holds `server/scripts/deploy.sh` for the human. Read only. About 2 runs a month.
- **doc-drift** (app; design → code). Daily, gate: commits that touch `src/` since the
  cursor. Prompt: list design docs that the code now contradicts. 1 run a day, about 0.60
  USD.
- **pr-review**: shown, not preselected: 4 PRs ever (`gh` counts).

Not suggested: any deploy job (refused by every recipe).

Mono: units come from `config.yaml` service roots; the screen folds one recipe across
units into one row with a count (`migration-pending ×7`), and `⏎` expands it.

```
 Init  setplanner @ b3b3080                     3 of 4 selected   0.98 USD/day of 20.00
 app+server
 ● head-check          cron 02:00   new HEAD on main          1/day    0.40
 ● migration-pending   files        server/migrations/*.sql   2/month  0.02
 app
 ● doc-drift           every 24h    commits in src/           1/day    0.60
 all
 ○ pr-review           every 10m    open PRs                  0/day    0.00
 ─────────────────────────────────────────────────────────────────────────────
 does     runs typecheck, tests, and build on the new HEAD; one item per failure
 fires    02:00, only when main has a new commit
 touches  reads the clone; runs npm run typecheck|test|build; no network
 refuses  wrangler, npx, server/scripts/deploy.sh, git push
 evidence CLAUDE.md:41-45 "npm run typecheck"; no .github/ (checks: missing)
 ─────────────────────────────────────────────────────────────────────────────
 space select  e edit  x decline  w write 3  v declined  ? keys
```
