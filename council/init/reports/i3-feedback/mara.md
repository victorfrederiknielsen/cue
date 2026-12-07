# Iteration 3, Feedback: Mara

## Priya

**Strongest.** The `partial` step state. The `server` and `admin` tests cannot run in the
sandbox, and the step row says so instead of claiming coverage.

**Problem.** "Always a mirror" puts a hook into every clone, even one that the daemon can
read directly: a write into the user's `.git` for no gain.

**Fix.** Keep rule 1: archive a readable clone, and add a hook only for a protected one.

## Kenji

**Strongest.** Signals come from the working tree. `.claude/scheduled_tasks.lock` is
untracked, so every other design, mine included, would miss setplanner's existing
automation.

**Problem.** `reference-transaction` fires on every ref update, including fetches,
rebases, and hive's worktree branches. A slow push then blocks the user's own `git`.

**Fix.** Use `post-commit` and `post-merge`. Push only the watched branch, in the
background (`&`). Keep his worktree hook test.

## Ada

**Strongest.** `cue validate` warns about a `.claude/settings*.json` that cue did not
write in a job's `cwd`. That hardens today's jobs.

**Problem.** Her slice defers code-source rules 1 and 3. setplanner is in `~/Documents`,
so without the hook the gate of `migration-pending` cannot read any code. The main sample
cannot try her slice.

**Fix.** Put rules 1 and 3 in the slice.

## Rosa

**Strongest.** The slice works without a TUI: the inbox row prints the `--select` command.

**Problems.** First, `--select` writes a job that the user has not seen: there is no
does, touches, or refuses before consent. Second, "chains an existing hook" edits the
user's own hook file, for example one from husky.

**Fix.** Add `cue init --show <id>`. It prints the detail block and every file to write,
and `--select` refuses an id that `--show` did not print. If a hook already exists, print
the line to add, and do not edit the file.

## Positions

- **A clone outside the protected folders:** `prepare` archives the clone. No hook, no
  token.
- **Which hook:** `post-commit` and `post-merge`, pushing the watched branch only, in the
  background. Never edit an existing hook.
- **If the user declines the hook:** the mirror holds pushed commits only. The row says
  "production may be ahead", and the suggestion becomes `?`.

## The first slice I would build

1. The harness fix (Ada): a cue-owned `cwd` for every run, archives without `.claude/` or
   `.mcp.json`, and the `cue validate` warning.
2. `cue init <path> --json`: the snapshot, signals from the working tree, the audit run,
   and the citation checks.
3. `migration-pending`, read only, with code-source rules 1 and 3, and `cue mark deployed`.
4. `--show <id>`, then `--select <id>`: writes the paused job, skill, and hook, and records
   `init_choices`.
5. `test/init-e2e.sh` with the hostile fixture and a canned `audit.json`.

**Yes, a user can try it end to end without the TUI.** Run `cue init
~/Documents/setplanner`. The inbox row prints `cue init --show migration-pending:studio`.
Then run `--select` and `cue resume`. A new migration makes an item, and the user's answer
records the deploy mark. The TUI comes in slice 2.
