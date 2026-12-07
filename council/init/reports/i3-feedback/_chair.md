Most of the final feedback is about the git hook, the one file cue writes outside its own folders. Every member found a flaw in another member's hook:
- **`post-commit` alone misses merges and pulls** (Priya, Rosa, and Kenji on Ada and Mara). setplanner merges `feat/*` branches and pulls GitHub merges.
- **Pushing `HEAD` as `main` is wrong** (Rosa, Kenji, and Ada on Mara). A commit on a hive feature branch would fast-forward the mirror's `main`, so `migration-pending` fires on unmerged work.
- **A rebase or an amend makes a non-fast-forward push**, which fails without a sign (Ada on Priya).
- **Chaining an existing hook edits a file that the user owns**, such as a husky hook (Mara, Kenji, Ada on Rosa).
- **`reference-transaction` also runs in the `prepared` state**, where a failure aborts the user's ref update (Ada on Kenji). Rosa's fix: act only on `committed`.

**Agreed (5 of 5):**
- A readable clone is archived with no hook (rule 1). Priya drops "always a mirror".
- The hook pushes `main` by name, never `HEAD`. It runs in the background and always exits 0.
- cue writes the hook only when no hook and no `core.hooksPath` exist. Otherwise it prints the line to add.
- A declined hook means pushed commits only, and the row says "production may be ahead".
- The first slice has no TUI and no check recipes.

**Still split:**
- **Which hook event:**
  - `reference-transaction`, filtered to `committed` and `refs/heads/main` (Priya, Rosa, Kenji);
  - `post-commit`, `post-merge`, and `post-rewrite`, with a forced push (Ada, Mara).

  Both catch merges and rebases. Ada's e2e cases settle it: a worktree commit on a branch leaves the mirror unchanged, a rebase updates it, and with the mirror deleted the commit still succeeds.
- **The hook in the first slice:** in (Priya, Mara, Rosa, Ada), because setplanner sits in `~/Documents`; after a worktree test (Kenji).

**Ada's hook rules:**
1. The hook has static content.
2. It pushes `+refs/heads/main` with force, in the background.
3. Its hash goes in `init_choices`, and `cue rm` deletes it only while the hash matches.
4. The mirror has `core.hooksPath=/dev/null`.
5. Three e2e cases prove the hook.

**Mara's consent step:** `cue init --show <id>` prints the detail block and every file. `--select` refuses an ID that `--show` did not print.

**Corrections:**
- setplanner has 4 merged PRs and 1 local merge (Kenji).
- Rosa's secret list lost three anchored patterns.
- Mara's 1 MB limit removes no setplanner file.

The slice estimate is now about 1,500 to 1,650 lines and 1.5 weeks, with the hook.
