The five final designs differ only in detail. **The open question is settled:** no member asks for Full Disk Access. For setplanner, all five read the code from a bare mirror that cue owns. A git hook in the user's clone feeds the mirror by file path, with no network and no token. For mono, all five fetch the mirror from `origin` with a read-only token for one repository.

What still differs:

| Point | Positions |
|---|---|
| A clone outside the protected folders | `prepare` archives the clone (Mara, Ada, Rosa, Kenji); always a mirror (Priya) |
| Which hook | `post-commit` (Mara, Ada); `post-commit` and `post-merge` (Priya, Rosa); `reference-transaction`, so commits, merges, and pulls all count (Kenji) |
| If the user declines the hook | the mirror holds pushed commits only, and the row says "production may be ahead" (Ada, Kenji) |
| First slice | all five: `cue init --json`, a read-only `migration-pending`, `--select`, and the hostile-fixture e2e test, with no TUI and no check recipes. They differ in what else goes into the slice: `release-brief` and the deploy mark (Priya, Mara, Kenji); the hook in the slice (Priya, Mara) or after it (Kenji, Ada); the `cwd` and `.claude` fix for every run first (Ada, Mara) |
| Build size | full: about 3,700 lines and 4 weeks; slice: about 1,200 lines and 1 week (Rosa) |

**New findings:**
- Kenji: `.claude/scheduled_tasks.lock` is untracked (`.git/info/exclude:8`). Go must read the automation signals from the working tree, not from the archive.
- Kenji: hive's worktrees share the clone's hooks folder, so the hook needs its own test.
- Ada: `cue validate` warns when a job's `cwd` holds `.claude/settings*.json` that cue did not write. This hardens jobs that already exist.
- Ada and Kenji checked the setplanner snapshot. It removes only `.env.production`. No anchored secret pattern matches a tracked file, and setplanner tracks no symlinks and nothing under `.claude/`.

**Still unverified** (the e2e fixture must settle all three):
1. Do esbuild and workerd work without install scripts?
2. Does a `-p` run load skills from `<cwd>/.claude/skills`?
3. Do hooks from project settings run outside the sandbox?
