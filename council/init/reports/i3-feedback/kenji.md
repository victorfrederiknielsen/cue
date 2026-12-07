# Iteration 3, Feedback: Kenji

**Correction.** setplanner has 4 merged PRs (#1 to #4) and 1 local merge (`4132408`), not "1 merged PR"; Mara was right. `pr-review` stays dropped on its rate (5 merges in 246 commits).

## Priya

**Strongest.** `audit.json` names the `source` (local or ci), and the step row gains `partial`, which is honest about the server tests.

**Problem.** "Always a mirror" adds a hook even when the daemon can read the clone. Also, the hook pushes only `main`, on `post-commit` and `post-merge`, so it misses `pull --rebase` and `reset`.

**Fix.** Archive a readable clone (rule 1), and use `reference-transaction`.

**Where I guess.** "Check partial" next to a `commits-check` that needs a decision: is the step partial before the user selects the job?

## Ada

**Strongest.** Her slice starts with the `cwd` and `.claude` fix for every run, plus a `cue validate` warning, which hardens cue's existing jobs too.

**Problem.** Her hook is `post-commit` only, and a `git merge` does not run it. setplanner merges into `main` (`4132408`), as hive's lead session does, so a migration that arrives by merge never reaches the mirror.

**Fix.** Use `reference-transaction`, filtered to `refs/heads/*` in the `committed` state.

## Mara

**Strongest.** The `code:` header and a refuses line with only the real production effect (`deploy.sh:37`). Her `|| true` keeps a failed push from blocking a commit.

**Problem.** `git push <mirror> HEAD:refs/heads/main` pushes **any** branch's HEAD to the mirror's `main`. A commit on a hive feature branch that is ahead of `main` fast-forwards the mirror's `main`, so `migration-pending` fires on unmerged work.

**Fix.** Push each branch by name; the gate watches `main`.

**Where I guess.** No setplanner file passes 1 MB, so "512 of 518" is unexplained.

## Rosa

**Strongest.** An honest size (slice: 1,200 lines, 1 week), one recipe in the slice, and an inbox row that prints the `--select` command.

**Problem.** Her secret patterns shrink to `ghp_` and `AKIA`. The private-key header, `sk-`, and `xox` are gone. Her hook "chains an existing hook", which edits a file that the user owns.

**Fix.** Restore the agreed anchored list. When a hook or `core.hooksPath` exists, print the line to add, as Priya and Mara do.

## Positions on the remaining differences

- **Readable clone.** Archive it (rule 1); a hook writes into the user's repository.
- **Which hook.** `reference-transaction`, filtered to `refs/heads/*` and `committed`, pushing each branch by name in the background with `|| true`. Only this hook catches merges, pulls, rebases, and resets.
- **Declined hook.** Pushed commits only, and the row says "production may be ahead".

**The slice I would build** (Ada's order, Rosa's size):
1. Every run gets a `cwd` that cue owns, and archives delete `.claude/` and `.mcp.json`, with the settings-hook fixture.
2. `cue init --json`: snapshot, inventory, the `cue-init` run, the citation check.
3. One recipe, `migration-pending`, with the production table, `cue guard test`, `--select`, and `init_choices`.
4. Code source rules 1 and 3. The hook comes in slice 2, after a test with hive worktrees.
