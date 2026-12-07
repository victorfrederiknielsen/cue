# Iteration 2, Story: Kenji — "Cite and fill, fenced"

**Changed.** Safety: a Go production table, `cue guard test` before writing, no production hosts, a cue-owned mirror, checks with `--ignore-scripts --offline`, and model text only as cited quotes (Ada). Flow: inbox result, edits checked on save (Mara); `cue run --once`, `--json`, `--select`, `gh` in the CLI, no fetch (Rosa). A step row per unit and a user-recorded deploy mark (Priya). One job per unit, folded rows.

## 1. The story

Victor runs `cue init --repo ~/Documents/setplanner`. cue prints: "518 tracked files, 2 held back. One run, cap $1.50. Start?" Later an inbox row, `init:setplanner  4 suggestions`, opens the Init screen. He previews `migration-pending` and edits its interval; cue checks it again. He declines `docs-drift`, leaves the amber `commits-check` ("needs a decision"), and presses `w`: two paused jobs. Later he answers "deployed" on a migration item; cue stores the deploy mark of `studio`.

## 2. The mechanism

**Snapshot (Go, in the CLI, as the user).** `git archive HEAD` writes the tracked files into `$CUE_HOME/init/<repo>/<sha>/`. cue then **deletes** each file that matches `AlwaysDeniedPaths` (extended with `**/.dev.vars*`, `**/.wrangler/**`, the wrangler login, `**/fixtures/private/**`) or holds a key pattern (`-----BEGIN`, `AKIA`, `ghp_`, `sk-`). That removes the tracked `.env.production`. The guard deny stays as a second layer. `inventory.json` holds file hashes, signals, git counts, and the age of `FETCH_HEAD`. cue never fetches.

**Production table (Go).** The table lists `wrangler deploy|publish|secret|versions|r2`, `wrangler … --remote`, `npx`, `npm exec`, `gh workflow run`, `gh run rerun`, `git push`, `terraform apply`, and `kubectl apply`. Go matches them in `package.json` scripts, `*.sh`, and the `Makefile`. A match, and each script that calls it, is **tainted** and becomes a deny rule in every job. The audit may add to the list, never remove.

**Q1 Reach.** The snapshot and the inventory. With `--github`, the CLI runs `gh` and adds counts and label names only.

**Q6 Where it runs.** A hidden built-in job, `init:<repo>`, started with `cue run --once`: read the snapshot, write only `out/`, `ls cat grep wc`, nothing else, `max_cost` 1.50. Its result is an inbox row.

**Q5 Output.** `audit.json`, with a schema: `units[]` (8 steps each, with state and evidence), `shared[]`, `existing[]`, `suggestions[]` (`{recipe, unit, handoff, params, evidence[]}`), `dropped[]`, and `ideas[]` (cited). No free-text fields: the screen shows the recipe's description, and quotes lose control characters and stop at 120 characters.

**Q3 Gates.** A recipe embeds a versioned gate, `SKILL.md`, policy template, and refusal tests. Params match patterns; each path must be in the inventory. The gate fetches `origin` into a mirror, `~/.local/share/cue/mirror/<repo>.git` (`gate.env: [GH_TOKEN]`). `prepare` writes `git archive` of the item's commit, minus the deny list, into the item folder. No job reads the user's tree or needs Full Disk Access.

**Q4 Policy.** Go renders it from the template; params only narrow it. Check jobs get no `hosts` or `env`; no policy names a production host. Before writing, cue runs `cue guard test` on each table command and tainted script; one allow, and it writes nothing. An e2e fixture whose `test` script calls `wrangler deploy` must fail in the run.

**Checks.** cue drops a suggestion, with the reason, when the citation, params, duplicate check, `ValidatePolicy`, `--describe`, or guard test fails. Cost per day = event rate × batching × start-up cost (`cue stats` median, else 40k tokens); the header sums it against `daily_cost`.

**Check jobs.** `prepare` runs `npm ci --ignore-scripts --offline` (a cache miss fails the item: "run `npm ci` once"). The run runs only untainted scripts. Checks stay "needs a decision" until `test/init-check-e2e.sh` passes.

**Q2 Units.** A unit is a deploy file with its route line cited (not its `name` line). A shared binding joins two units in `shared[]`.

**Q7 Selection.** A row: recipe, unit, trigger, runs and $ per day; one recipe across units folds into one row (`×7`). The detail block: does, hand-off, fires, touches, refuses, cost, evidence. Keys: `space`, `x` decline, `e` edit, `⏎` preview (job, gate, skill), `w` write, `q` keep. Each save runs every check again; an edit that allows a refused command turns the row red, and `w` refuses it.

**Write.** cue writes the jobs (paused), the gates, and the skills (`~/.claude/skills/cue-<recipe>/`). The table `init_choices` stores the key (recipe, unit, handoff), the decision, the recipe version, and the hash of each file.

**Q8 Again.** A new snapshot; only changed units are audited again. Declined keys stay hidden (`v` shows them). A changed hash is a hand edit: a diff, never an overwrite. A new recipe version offers an update. An old `FETCH_HEAD` warns.

**Deploy mark.** `release-brief` and `migration-pending` items end with "deployed at `<sha>`?"; the answer becomes the unit's mark, never a guess.

## 3. Example: setplanner, run by hand

**Units.** `studio` (`server/wrangler.jsonc:49`), `admin` (`admin/wrangler.jsonc:33`), `site` (`site/wrangler.jsonc:13`). Shared: the production D1 (`admin/wrangler.jsonc:38`, `server/wrangler.jsonc:60`).

**Steps, studio.** idea manual · spec manual · code assisted (`.hive/config.toml`) · check missing (`CLAUDE.md:54`) · merge manual · release none · deploy manual (`deploy.sh:37`) · operate unseen.

**Tainted.** `server/scripts/deploy.sh`, `admin/scripts/analytics.sh:42` (`npx … --remote`), and `typecheck:admin` (`npx`).

**Suggestions.**
1. **migration-pending** (studio and admin). `every: 1h` on new `server/migrations/*.sql`, about 0.25 runs a day. The skill checks `admin/queries` and the rule "Never remove a migration" (`CLAUDE.md:375`), then asks "applied?". It reads only the item folder.
2. **release-brief.** Manual. The changes since the mark, for each unit.
3. **commits-check** (studio). Daily: `npm run typecheck` and `npm test`. `vitest run` is untainted and runs `src/**/*.test.ts` (`vite.config.ts:71`). Needs a decision.
4. **docs-drift.** Weekly. Drafts go to `out/`.

**Dropped.** `pr-review` (1 merged PR), and plan and implement (`.hive` does both).

**Mono.** One job per `config.yaml` unit, in folded rows; starting a `db-migrate-*` workflow needs `gh workflow run`, which stays refused; the first audit covers the 8 busiest units.

**Where I still hesitate.**
- `typecheck:admin` (`npx … wrangler types`) is harmless but tainted: an accepted false positive.
- The mirror sees only pushed commits; "Push only when the user asks" (`CLAUDE.md:33`) delays checks.
- Whether the packages work without install scripts: only the e2e test can show it.
- The mirror needs `GH_TOKEN` for a private repository, so the gate holds a secret.
