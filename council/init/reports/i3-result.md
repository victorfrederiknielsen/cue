**Priya's "Cite, fill, fence, follow the deploy" wins the final vote with 3 of 5 votes** (Kenji, Ada, Rosa), and it has the top total, 38.2 of 50. Priya voted for Kenji, and Mara voted for Ada. The members named three reasons:
- As written, its hook fails least: it pushes `main` by name, catches merges, and never edits an existing hook.
- It is the only first slice that a user can try on setplanner.
- It adds `source`, the `partial` step, and deploy marks.

Over the three iterations, the winner's total rose from 35.8 to 37.2 to 38.2. The winner's safety rose from 6.0 to 7.0, and no design scored below 35.0.

## What the council would build

Priya's design, with these changes. The council agreed on each one in the feedback.

1. **The audit.** The CLI makes a snapshot with `git archive HEAD`. Go reads the automation signals from the working tree, because `.claude/scheduled_tasks.lock` is untracked. Go then deletes these files:
   - symlinks;
   - the deny globs (`.env*`, `.dev.vars*`, `.wrangler/`, `fixtures/private/`, `*.pem`, `*.key`, `.npmrc`);
   - `.claude/` and `.mcp.json`;
   - files that match the anchored secret patterns.

   The start prompt names each deleted file. A hidden built-in job, started with `cue run --once`, reads only the snapshot, runs in an empty `cwd`, and has no network, no secrets, and `max_cost: 1.50`. Its result waits in the inbox.
2. **The output.** `audit.json` lists units, steps, `source`, suggestions, dropped suggestions, and ideas. Each entry cites a path, a line, and a quote, and Go checks every citation. Recipes ship with cue. The LLM fills typed parameters and writes no YAML, gate code, policy, or free text.
3. **The fence.**
   - A Go table of production commands. Go taints each script that reaches one (through `npm run`, `*.sh`, the `Makefile`, and `spawn` in test setup files). `--local` is not production.
   - `cue guard test` runs on each refused command before cue writes a job.
   - No production host is ever allowed.
   - For check jobs, the sandbox is the fence: no hosts, no credentials, and writes only to the item folder.
   - Check jobs use the fenced install: a lockfile host check, `npm ci --ignore-scripts --userconfig <empty>` with no secret, and a cache keyed by the lockfile hash.
4. **The code source.** Never Full Disk Access.
   1. A clone that the daemon can read: `prepare` archives it.
   2. A clone in a protected folder with a local deploy: a cue-owned mirror, fed by a hook that follows Ada's rules:
      - It has static content and pushes `+refs/heads/main` by name, with force, in the background. It always exits 0.
      - cue writes it only when no hook and no `core.hooksPath` exist. Otherwise cue prints the line to add.
      - Its hash goes in `init_choices`, and the mirror has `core.hooksPath=/dev/null`.
   3. A CI deploy: the gate fetches the mirror with a read-only token for one repository.

   A declined hook means "pushed commits only", and the row warns that production may be ahead.
5. **Every run, not only init.** Each job gets a `cwd` that cue owns, skills live in `<cwd>/.claude/skills/`, and `cue validate` warns about `.claude/settings*.json` that cue did not write. This closes the gap in `internal/harness/claude.go:111-114`.
6. **The choice and the second init.**
   - `cue init --show <id>` prints what a job does, touches, and refuses, and every file it writes. `--select` refuses an ID that `--show` did not print.
   - `init_choices` stores each decision and the hash of each file. A declined suggestion stays hidden. A hand edit gets a diff, never an overwrite.
   - Only the user writes a deploy mark (`cue mark deployed`).

## The first slice (about 1,650 lines, 1.5 weeks, no new dependency)

1. The `cwd` and `.claude` fix for every run, with the settings-hook fixture.
2. `cue init <repo> --json`: the snapshot, the signals, the audit run, and the citation checks.
3. `migration-pending` and `release-brief`, read only, with `deploy_marks` and `cue mark deployed`.
4. Code-source rules 1 and 2, the hook, `--show`, `--select`, and `init_choices`.
5. `test/init-e2e.sh`. The fixture has a hostile README, a tracked `.env.production`, a `postinstall` marker, a deploy in a test setup file, and a `.claude/settings.json` hook. It also tests the hook: a worktree commit, a rebase, and a deleted mirror. There is no TUI and no check recipe yet.

## Still open (the e2e tests decide these)

- The hook event: `reference-transaction` filtered to `committed` and `refs/heads/main`, or `post-commit`, `post-merge`, and `post-rewrite`.
- Whether esbuild and workerd work without install scripts.
- Whether a `-p` run loads skills from `<cwd>/.claude/skills`.
- Whether hooks from project settings run outside the sandbox.
