# Iteration 2, Feedback: Kenji

**A gap in all five designs, mine included.** The script scan misses code that tests start. `test:admin` (`vitest run --config admin/vitest.config.ts`) scans clean, but `admin/test/setup.ts:15-16` runs `npx … wrangler`, as does `server/test/setup.ts:29`. These are child processes of `npm test`, so the guard never sees them. The scan is a hint; the fence is the sandbox: no hosts, no credentials, no write outside the item folder.

**Fix.** Go also flags `spawn` and `execFile` of table tokens in test setup files. The e2e fixture puts its `wrangler deploy` in a test setup file, not in `package.json`.

## Priya

**Strongest.** `cue mark deployed <unit> <commit>` and "main 3 commits ahead of production": the hand-off closes.

**Problem.** `prepare` archives from the user's clone, so the daemon needs Full Disk Access to `~/Documents`. Also, `npm ci --ignore-scripts` reads the user's `~/.npmrc`, which can redirect the registry or hold a token.

**Fix.** Use Ada's empty `--userconfig` and host check.

**Where I guess.** "One level through `npm run`" misses the setup files above.

## Ada

**Strongest.** The e2e fixture: a `postinstall` marker, a hostile README, and a tracked `.env.production`. Also, `wrangler` except `types` removes my false positive on `typecheck:admin`.

**Problem.** She marks `server`'s `dev` and `db:migrate` as production, but she passes `test:admin`, which starts `wrangler` from `admin/test/setup.ts`.

**Fix.** Put the fixture's deploy in a setup file.

**Where I guess.** "Should load from optional platform packages": only the test can tell.

## Mara

**Strongest.** Skills go in the job's `cwd`, so the user's own sessions never load them; the `decide` line explains "needs a decision".

**Problem.** The mirror's `GH_TOKEN` comes from `gh auth token`, which has full scope, in every hook of the gate.

**Fix.** Ask for a fine-grained, read-only token for the mirror, or archive from a clone that the daemon can read.

**Where I guess.** "Files over 1 MB" left out. I cannot tell whether that drops evidence, such as a lockfile.

## Rosa

**Strongest.** An empty `cwd`, and the snapshot deletes `.claude/` and `.mcp.json`, so a repository's settings and hooks never load.

**Problem.** Deleting `.claude/` also deletes `.claude/scheduled_tasks.lock`, which is evidence of existing automation. `commits-check` also grants `npm run build`, which writes `dist/`.

**Fix.** Record the signals in Go before the delete. Drop `build`, or grant a write to `dist/**` in the item folder only.

## Positions on the open differences

**Where the code comes from.** If the daemon can read the clone (`~/code/…`), `prepare` archives from it: no secret, and unpushed commits count. Otherwise, a mirror with a read-only token. Never ask for Full Disk Access: it widens every hook of every job.

**`node_modules`.** Use Ada's fence (lockfile host check, empty userconfig, `--ignore-scripts`) and Priya's cache keyed by the lockfile hash, with an APFS clone. I drop my `--offline`, because a cache miss is a confusing failure.

**Skills.** In `<cwd>/.claude/skills/cue-<recipe>/` (Mara); I change mine.

**Repository instructions.** Adopt Rosa's empty `cwd` and deletes, after Go records the signals.

**Secret scan.** Keep it. Add `xox` (Ada), and remove symlinks (Mara, Rosa).
