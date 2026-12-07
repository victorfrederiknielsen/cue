# Iteration 3, Feedback: Ada

The git hook runs as the user, outside any sandbox, on every commit. It is the one file cue writes outside its own folders, so each design's main problem sits in its hook.

## Priya

**Strongest.** `source` is a field in `audit.json`, and the step row gains `partial`.

**Problem.** The hook pushes `main` only, on `post-commit` and `post-merge`. A rebase or an amend fires neither. A rewritten `main` is a non-fast-forward, so the push fails silently, and the mirror stays stale.

**Fix.** Add `post-rewrite`, and force the push (`+refs/heads/main:refs/heads/main`). The mirror is a cache.

## Kenji

**Strongest.** Automation signals come from the working tree (`.git/info/exclude:8`). hive's worktrees share the hook.

**Problem.** `reference-transaction` also runs in the `prepared` state, where a non-zero exit or a hang aborts the user's ref update. It also fires on every fetch.

**Fix.** Use `post-commit`, `post-merge`, and `post-rewrite`.

## Mara

**Strongest.** If a hook or `core.hooksPath` exists, cue writes nothing and prints the line.

**Problem.** `HEAD:refs/heads/main` pushes whatever branch is checked out. hive commits on feature branches in worktrees that share the hook. So `migration-pending` would fire on a migration that was never merged.

**Fix.** Push the named ref, never `HEAD`.

## Rosa

**Strongest.** A costed slice: about 1,200 lines, 1 week, no TUI.

**Problem.** "Chains an existing hook" means cue edits a file it did not create, such as a husky hook. The hash rule cannot tell cue's line from the user's.

**Fix.** Use Mara's rule.

## Hook rules (all designs)

1. **Static content:** plain `git`, the mirror path quoted, and no text from the repository.
2. **The command:** `( git push --force --quiet <mirror> +refs/heads/main:refs/heads/main >/dev/null 2>&1 & )`. The hook always exits 0, so a commit never waits or fails.
3. **When cue writes it:** only when no hook and no `core.hooksPath` exist. Its hash goes in `init_choices`, and `cue rm` deletes the hook only while the hash matches.
4. **The mirror:** `core.hooksPath=/dev/null`, and no run can write to it.
5. **e2e cases:**
   - A worktree commit on a branch leaves the mirror's `main` unchanged.
   - A rebase updates the mirror.
   - With the mirror deleted, the commit still succeeds.

## Positions

- **A clone outside the protected folders:** archive it. A hook that is not needed is a write that is not needed.
- **Which hook:** `post-commit`, `post-merge`, and `post-rewrite`, with a forced push of `main`.
- **If the user declines the hook:** pushed commits only, the row says "production may be ahead", and `migration-pending` becomes `?`.
- **First slice:** I change my order, because setplanner sits in `~/Documents` and cannot be tried without the hook.
  1. The `cwd` and `.claude` fix for every run.
  2. `cue init --json`.
  3. `migration-pending` and `release-brief`, with `cue mark deployed`.
  4. Code from a readable clone or a hook-fed mirror, with the hook tests; the CI mirror comes later.
  5. `--select`, and the hostile-fixture e2e test.
- **Build size:** Rosa's estimate, plus about 150 lines for the hook.
