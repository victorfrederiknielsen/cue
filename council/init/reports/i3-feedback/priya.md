# Priya, iteration 3 feedback

## Kenji

**Strongest.** Go reads automation signals from the working tree, because `.claude/scheduled_tasks.lock` is untracked. A `reference-transaction` hook sees every update to `main`.

**Problem.** His slice ships source rules 1 and 3 and defers the hook. setplanner is in `~/Documents`, deploys locally, and pushes only on request (`CLAUDE.md:33`). The slice cannot serve the main sample.

**Fix.** Put rule 2 (the hook) in the slice, and move rule 3 to the next slice.

## Ada

**Strongest.** `cue validate` warns when a job's cwd holds `.claude/settings*.json` that cue did not write. Her slice starts with the cwd and `.claude` fix, which protects the jobs that exist today.

**Problem.** A `post-commit` hook alone misses merges. setplanner merges feature branches (`4132408 Merge branch 'feat/builder-swap-folder-access'`), and `git merge` runs `post-merge`, not `post-commit`. A migration that arrives by merge never reaches the mirror. Her hook also pushes every branch to `refs/local/<branch>`, including hive's worktree branches.

**Fix.** Use `reference-transaction` and filter it to `refs/heads/main`. Push to `refs/heads/main` in the mirror.

## Mara

**Strongest.** The `code:` line in the header and in the detail block. It shows the source rule in one line. `|| true` means the hook never blocks a commit.

**Problem.** Her hook is `post-commit` only, the same merge gap as Ada's. Her slice includes the TUI screen, so it is the largest slice.

**Fix.** The same hook fix. Move the screen to slice 2; the inbox row prints the `--select` command (Rosa).

## Rosa

**Strongest.** A costed slice: one recipe, about 1,200 lines, one week. The hook chains an existing hook instead of refusing.

**Problem.** The slice has `migration-pending`, which asks "applied at which commit?". It has no `deploy_marks` table and no `cue mark deployed`. The answer has nowhere to go, so the hand-off never closes. Her hook also pushes `refs/heads/*`, so hive branches fill the mirror.

**Fix.** Add `deploy_marks` and `cue mark deployed` (about 150 lines). Push `main` only.

## Positions on the open differences

- **A clone outside the protected folders.** I accept rule 1: `prepare` archives the clone. It needs no secret, and local commits count. I drop "always a mirror".
- **Which hook.** `reference-transaction`, state `committed`, only when `refs/heads/main` changes: commits, merges, pulls, and resets count; hive branches do not. It needs a worktree test (Kenji). Before git 2.28, use `post-commit` and `post-merge`.
- **A declined hook.** Agree with Ada and Kenji: pushed commits only, and the row says "production may be ahead". Also, do not preselect `migration-pending` there; it is nearly blind.
- **Build size.** I accept Rosa's figures.

## The first slice I would build

1. The harness fix: a cue-owned cwd for every run, and archives that delete `.claude/` and `.mcp.json` (Ada, Mara).
2. `cue init <repo> --json`: the snapshot, the audit run, and the citation checks.
3. `migration-pending`, read only, with source rules 1 and 2 (the `main`-only hook).
4. `--select` writes the paused job; `init_choices`, `deploy_marks`, and `cue mark deployed`.
5. `test/init-e2e.sh` with the hostile fixture. No TUI, no check recipes.
