# I3 Feedback: Rosa

## Priya

**Strongest.** A `source` field (local or ci) in `audit.json` and a `partial` step. The screen says why the check is incomplete.

**Problem.** "Always a mirror" adds a hook or a token even when the daemon can read the clone. Her slice also puts the hook in first, and hive's worktrees share that hooks folder (Kenji). **Fix:** use the clone directly when it is readable, and test the hook in a worktree before it ships.

## Kenji

**Strongest.** Read the signals from the working tree: `.claude/scheduled_tasks.lock` is untracked (`.git/info/exclude:8`). My design read them from the archive, which is wrong.

**Problem.** `reference-transaction` runs for every ref change, three times (prepared, committed, aborted), including rebases in hive worktrees. An unfiltered hook pushes on aborted changes and pushes too often. **Fix:** act only on `$1 = committed` and on `refs/heads/main`. `cue doctor` checks for git 2.28 or later.

## Ada

**Strongest.** `cue validate` warns when a job's `cwd` holds `.claude/settings*.json` that cue did not write. Her slice starts with the `cwd` fix for every run. Both harden the jobs that exist today.

**Problem.** `git merge` and `git pull` do not run `post-commit`. setplanner merges `feat/*` branches and pulls GitHub merges (`Merge pull request #4`), so a migration that arrives that way never reaches the mirror. **Fix:** add `post-merge`, or use Kenji's filtered `reference-transaction`.

## Mara

**Strongest.** A clean hook conflict rule: if a hook or `core.hooksPath` exists, cue writes nothing and prints the line to add. The header names the code source.

**Problem.** `git push <mirror> HEAD:refs/heads/main || true` pushes whatever branch is checked out as `main`. A commit on `feat/x` either moves the mirror's `main` to feature work, or fails without a sign, and the mirror stops. **Fix:** push `refs/heads/main:refs/heads/main` only, and log failures to a file that `cue doctor` reads.

## Positions

- **A readable clone (outside the protected folders):** archive it. That costs about 40 lines in the kit, with no hook and no token. Priya's "always a mirror" costs a hook or a token for every user.
- **Which hook:** Kenji's `reference-transaction`, filtered to `committed` and `refs/heads/main`, pushing `main` by name, with Mara's conflict rule. About 40 lines plus a worktree test.
- **Hook declined:** case 3, and the row says "production may be ahead" (Ada, Kenji). No cost.
- **Build size:** about 3,700 lines and 4 weeks in full.

## The first slice I would build

1. **The harness fix for every run:** a cue-owned `cwd`, `.claude/` and `.mcp.json` deleted, and Ada's warning.
2. **`cue init <path> --json`:** the snapshot, signals from the working tree, the production table, and the `cue-init` run with citation checks.
3. **Recipes:** `migration-pending` and `release-brief`, both read-only, with `deploy_marks` and `cue mark deployed`.
4. **Code source:** cases 1 and 2. The hook is in, because setplanner sits in `~/Documents` and pushes rarely. Then `--select` and `init_choices`.
5. **`test/init-e2e.sh`:** the hostile fixture and a worktree hook test. No TUI, no check recipe. About 1,500 lines, 1.5 weeks.
