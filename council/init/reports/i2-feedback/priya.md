# Priya, iteration 2 feedback

## Kenji: Cite and fill, fenced

**Strongest.** Tainted scripts become deny rules in every job. Units cite their route line, not their `name` line.

**Problem.** The mirror sees only pushed commits. Setplanner deploys from the local tree (`server/scripts/deploy.sh`) and pushes "only when the user asks" (`CLAUDE.md:33`). A migration can reach production before the mirror sees it, so `migration-pending` fires late or never. "The first audit covers the 8 busiest units" also drops units that deploy rarely but carry migrations.

**Fix.** Read the code where the deploy reads it (below). Audit every unit; rank only on the screen.

## Ada: Cite, fill, fence

**Strongest.** The e2e fixture: a `postinstall` marker, a `test` script with `wrangler deploy` and `curl`, a tracked `.env.production`, and a hostile README. It tests the whole fence in one run.

**Problem.** The table marks `server`'s `db:migrate` as production, but it runs `wrangler d1 migrations apply DB --local` (`server/package.json:8`). False positives make the refused list noisy. The row says "server tests skipped", but the step row still shows `check` as covered.

**Fix.** Make the table respect `--local` against `--remote`. Show the check step of `studio` as "partial", with the skipped tests named.

## Mara: Cite, fill, choose

**Strongest.** The screen mock. It shows a step row above the suggestions, and a `decide` line that names the trade-off of a `?` row in one line.

**Problem.** The same mirror blind spot as Kenji's. Its states drop `assisted`, so hive shows the same glyph as a manual step. `release-brief` is preselected, but without a deploy mark it has no start point.

**Fix.** Add `assisted`. Ask for a first mark when the user writes `release-brief`.

## Rosa: Cite and fill, fenced

**Strongest.** The audit runs from an empty cwd, and the snapshot deletes `.claude/` and `.mcp.json`. The repository's own instructions never steer the auditor.

**Problem.** `release-brief` takes `since` by hand, while Q8 adopts the deploy mark. The two parts disagree. Skills in `~/.claude/skills/` also load in Victor's own sessions.

**Fix.** Make `since` default to the unit's mark. Put skills in the job's cwd.

## Positions on the open differences

- **Where a job gets the code.** From where the deploy reads it; the audit knows this. A local deploy script (setplanner): `prepare` archives the user's clone, with Full Disk Access for the cue binary only, checked by `cue doctor`. A deploy from CI on pushed commits (mono): the mirror. The choice cites its evidence.
- **node_modules.** Use Ada's fenced install: a lockfile host check, an empty `.npmrc`, `--ignore-scripts`, and a cache keyed by lockfile hash with APFS clones. `--offline` fails every first run.
- **Where skills go.** In the job's cwd (Mara). Record their hash in `init_choices`.
- **Repository instructions.** Adopt Rosa's empty cwd for the audit and for every check run.
- **Secret scan.** Adopt it. Show each removed file in the preview, so the user can see a false positive (a test key).
- **Build size.** Accept 2,800 lines. The deploy mark adds about 100.
