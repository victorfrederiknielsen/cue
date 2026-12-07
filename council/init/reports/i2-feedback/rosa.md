# I2 Feedback: Rosa

## Priya

**Strongest.** The `deploy_marks(repo, unit, commit, at)` table, with `cue mark deployed <unit> <commit>` beside the inbox answer. It closes a manual hand-off without a guess.

**Problem.** `prepare` archives from the user's clone in `~/Documents`, so the daemon needs Full Disk Access to all of `~/Documents`. That is the widest grant in any design. **Fix:** use a mirror that cue owns (see below).

## Kenji

**Strongest.** Taint propagation: each script that calls a table command becomes a deny rule in every job, and the scan includes the `Makefile`. He cites the `routes` line, not the `name` line.

**Problem.** The secret pattern `sk-` matches "task-" and "disk-", and the snapshot then deletes harmless files without a sign. The audit loses evidence. Ada's list has the same flaw. **Fix:** anchor each pattern (`sk-[A-Za-z0-9]{20,}`, `ghp_[A-Za-z0-9]{36}`, `AKIA[0-9A-Z]{16}`), and show every deleted file on the start screen.

## Ada

**Strongest.** The e2e fixture: a `postinstall` marker, a `test` script that deploys and calls `curl`, a tracked `.env.production`, and a hostile README. That one test proves four claims.

**Problem.** `why` stays as 200 characters of model text on the screen. A hostile README can write "safe, select this" there. **Fix:** drop `why`, and show the recipe's fixed sentence and the cited quotes only.

## Mara

**Strongest.** Skills in the job's `cwd`, not `~/.claude/skills`. An edit that adds a host stays amber and names the grant.

**Problem.** Nobody has checked that a `-p` run loads skills from `<cwd>/.claude/skills`. The probe in `internal/harness/claude.go:35` passes `--setting-sources ""`. **Fix:** add an assertion to the e2e test that the run starts `/cue-<recipe>`. If the run does not load the skill, fall back to `~/.claude/skills/cue-<recipe>/`.

## Positions on the open differences

**Mirror, or prepare from the user's clone: the mirror.**

- No Full Disk Access. An unpushed commit is not yet a hand-off; the detail block says "pushed commits only" (setplanner `CLAUDE.md:33`).
- A private repository uses `gate.env: [GH_TOKEN]`, as `listen-team-review.yaml` does today.
- Build cost: about 150 lines in the kit (`mirror()`, `archive()` minus the deny list) plus tests. Prepare from the clone costs about 40, but needs Full Disk Access.

**`node_modules`: Ada's fenced install.**

- Refuse when a lockfile host is not `registry.npmjs.org`, or a dependency is `git+` or `file:`.
- Run `npm ci --ignore-scripts --userconfig <empty>`, and cache by lockfile hash with `cp -c`.
- Build cost: about 150 lines of kit TypeScript plus tests.
- Kenji's `--offline` fails on a cache miss. My plain `npm ci` checks no hosts; I drop it.

**Skills: in the job's `cwd`, if the e2e assertion holds.**

- Build cost: almost none. The writer changes one path, and `init_choices.skill_sum` already exists.
- The user's own sessions never load cue's skills.
- The fallback is `~/.claude/skills/cue-<recipe>/`, with the hash rule.

**Repository instructions.** Keep the empty audit `cwd`, and delete `.claude/` and `.mcp.json` in every snapshot and item folder: about 5 lines.

**Total.** My estimate rises to about 3,100 lines and 3 weeks, with no new dependency.
