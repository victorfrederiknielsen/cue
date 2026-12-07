# CUE-23: Start a run without the user's skills and agents in its context

## Problem

Claude Code attaches about 65,000 characters to a run before its first turn. In the one
transcript that was itemised, 35,000 characters list the user's personal skills and 7,500
list the user's agents. The job's own prompt is 4,800 to 9,200 characters.

The `run_usage` table records 7.1 million startup tokens and $31.60 of startup cost across
327 runs. That is about 9% of the total cost of $345. (Figures from the task; not
re-measured for this spec.)

The listing is dead weight. The guard already refuses a skill that is not in
`policy.skills` (`internal/guard/guard.go:127`) and an agent that is not in
`policy.agents` (`internal/guard/guard.go:133`). A run pays for names that it may not use.

## Goal

- A run that the daemon starts loads no setting source of the user: not their skills,
  agents, plugins, `CLAUDE.md`, hooks, or permission rules in `~/.claude`.
- A run still loads the project sources in its `cwd`: the project's skills, agents,
  `CLAUDE.md`, and settings. The `board-*` jobs and the dev-cue jobs depend on the
  project's skills (`docs/design.md:2112`).
- The job's skill, the agents in `policy.agents`, and the MCP servers of the job keep
  working.
- `cue show run:<id>` prints the startup tokens and startup cost of the run, so a
  regression is visible.
- A job whose `policy.skills` or `policy.agents` names something that only the user's
  folder provides gets a `cue validate` warning, because the name no longer resolves.
- An end-to-end script measures the startup size with and without the change.

## Not in scope

- The guard, the sandbox, and the policy do not change.
- `cue attach` (`ModeAttach`) does not change. The user takes over that session, and they
  may want their own skills.
- MCP servers do not change (`mcpArgs`, `internal/harness/claude.go:143`). Servers that
  `~/.claude.json` defines still load for a job that uses MCP without `mcp_servers`.
- No new job field. A job cannot opt back in to the user's sources in this slice.
- The system prompt and tool definitions that Claude Code adds (30k to 50k tokens,
  `docs/design.md:2105`) do not change.
- No change to the `run_usage` schema or to how usage is computed (`internal/usage`).

## Design

### Which option removes the user's skills and agents

Claude Code reads skills, agents, plugins, `CLAUDE.md`, and settings from "setting
sources": `user` (`~/.claude`), `project` (`<cwd>/.claude`), and `local`
(`<cwd>/.claude/settings.local.json`). The option `--setting-sources <list>` picks which
sources load. The harness already passes `--setting-sources ""` in `Health`
(`internal/harness/claude.go:41`). A run passes no `--setting-sources`, so all three load.

The change: `Build` adds `--setting-sources project,local` to every run that it starts
headless, which is `ModeReply` and the default mode. `ModeAttach` keeps no flag.

`--settings <run>/settings.json` is a flag-level settings file. It does not depend on a
source, so the run's hook, permission rules, and sandbox stay in force.

This is the one point that this spec does not check on a real Claude Code: the effect of
`project,local` on user skills, agents, and plugins is what the Claude Code documentation
and the task's analysis say. The end-to-end script below measures it, and a failing
assertion there shows that the option is wrong.

### Changes

1. `internal/harness/claude.go`, `Build`:
   - Add a function `sourceArgs(mode)` that returns `["--setting-sources", "project,local"]`
     for every mode except `ModeAttach`.
   - Append it after `--settings` in the headless `argv` (line 126). A reply resumes the
     session with the same flag, so the sources stay the same for the whole session.
2. `internal/job/projectsettings.go`: add `UserOnlyNameWarnings(home, cwd string, skills,
   agents []string) []string`.
   - For each name in `policy.skills`, the warning fires when the folders
     `<cwd>/.claude/skills/<name>` and `<cwd>/.claude/commands/<name>.md` do not exist and
     `<home>/.claude/skills/<name>` does. A name with a `plugin:` prefix gets the same
     warning when it is not a project plugin.
   - For each name in `policy.agents`, the warning fires when `<cwd>/.claude/agents/<name>.md`
     does not exist and `<home>/.claude/agents/<name>.md` does.
   - The text: `policy.skills names "<name>", which only ~/.claude provides; runs no longer
     load it. Copy it to <cwd>/.claude/skills/.`
   - A built-in agent such as `general-purpose` or `Explore` has no file and gets no warning.
3. `internal/cli` (the `validate` command) and `internal/tui/spec.go` (the Spec tab): print
   the new warnings next to `ProjectSettingsWarnings`. Find the two call sites of
   `ProjectSettingsWarnings` and add the call there.
4. `internal/store/usage.go`: add `func (s *Store) Usage(run string) (*usage.Usage, error)`.
   It reads one `run_usage` row and returns nil with no error when the run has none.
5. `internal/daemon/api.go:681`, `GET /runs/{id}`: add the key `"usage"` to the response
   (the value, or `null`).
6. `internal/cli/cli.go`:
   - Add `Usage *usage.Usage \`json:"usage"\`` to `runDetail` (line 657).
   - In `printRun`, after the `started` line, print one line when usage is present and
     `Startup > 0`:
     `startup  7,120 tokens · $0.0431 of $0.1530 (28%)`
     The third part is `StartupCost` of `Cost`. Use the usage cost, not `r.Cost`, so both
     numbers share a source. When the run has no usage yet (still running) print nothing.
     The TUI run view does not change.
7. `test/claude-startup-e2e.sh` (new, zsh like `test/claude-settings-e2e.sh`): see Tests.
8. `docs/design.md:2105-2116`: replace the "A run loads the Claude Code project settings"
   note. It now says that runs pass `--setting-sources project,local`, that user skills,
   agents, plugins, hooks, and `CLAUDE.md` no longer load, that project settings still
   load and keep their warning, and that a job names a user-only skill at its own risk (the
   `validate` warning). Add the measured startup size from the e2e script. Add the flag to
   the table row for the harness near line 1213 if that table lists run flags.
   `AGENTS.md` lists `test/claude-settings-e2e.sh`: add a line for the new script.

### Resolved questions from the task

- *Does a job that needs a user skill name it in `policy.skills`, and does that still work?*
  It names it, and it stops working: the skill is no longer listed, and a call to it fails.
  The guard would allow the call, but Claude Code does not know the skill. The `validate`
  warning (item 2) tells the author to copy the skill into the project. See Open question 1.
- *Does the same apply on Linux?* The flag is a Claude Code option, so it is the same on
  both platforms. The harness code has no platform split for it. This spec did not run it
  on Linux. The e2e script runs on Linux in a `golang`-style container only if Claude Code
  is installed there. Say so in the PR.

## Security

No change to the guard, the policy, or the secrets. No new attack input for
`internal/guard/attacks_test.go`.

The change removes things from a run:

- The user's hooks, `env`, `apiKeyHelper`, and status line no longer run in a job. They ran
  outside the guard and the sandbox before. This closes a gap that `docs/design.md` named
  for project settings; it does not open one.
- The user's `permissions.allow` rules no longer load. They never widened the policy,
  because the guard still decides. The user's `permissions.deny` rules also stop loading.
  The run's own deny rules (`Settings`, `internal/harness/claude.go:236-264`) and the
  guard stay. A test shows that the run's settings still deny the credential paths.
- A skill or agent that is not in the policy is still refused by the guard. The existing
  guard tests for `Skill` and `Agent` cover it; the new harness test shows that the
  settings file is unchanged.

## Tests

- `internal/harness/claude_test.go`:
  - `TestBuildPassesSettingSources`: the headless default and `ModeReply` argv contain
    `--setting-sources project,local` as two adjacent elements. `ModeAttach` contains
    neither element. Use the setup of `TestBuildPassesMCPFlags` (line 203).
  - `TestBuildKeepsSettingsAndMCPFlags`: with the new flag, `--settings <path>`,
    `--strict-mcp-config`, and `--append-system-prompt` are still in the argv, and the
    settings file still has the run's `deny` rules and `hooks`. This covers the Security
    section.
- `internal/job/projectsettings_test.go`: `TestUserOnlyNameWarnings` with a temp `home` and
  `cwd`. Cases: a skill only in home gives a warning; the same skill in the project gives
  none; an agent only in home gives a warning; `general-purpose` gives none; empty lists
  give none.
- `internal/store/usage_test.go` (or `item_runs_test.go`, which already reads `run_usage`):
  `TestUsageRead` stores usage with `SetUsage` and reads it back; a run with no row
  returns nil.
- `internal/daemon` API test (follow the existing `/runs/{id}` test): the response has
  `usage` for a run with a row and `null` for one without.
- `internal/cli/inrun_test.go` (next to `TestShowPrintsTheProgressAndPRLines`):
  `TestPrintRunStartupLine` captures `printRun` for a run with usage and checks the exact
  line, including the thousands separator and the percent. A run with no usage and a run
  with `Startup == 0` print no `startup` line.
- `test/claude-startup-e2e.sh` (real Claude Code on Haiku, costs a few cents; not part of
  CI, like the other `claude-*-e2e.sh` scripts):
  1. Make a sample `HOME` folder with 40 fake skills in `.claude/skills/` and 5 in
     `.claude/agents/`, and a project with one skill and one agent in its `cwd`.
  2. Run a trivial job twice on a sample daemon: once with `--setting-sources` left out
     (use a job-level env switch in the script that removes the flag, or run `claude`
     directly with the same arguments) and once through `cue run`.
  3. Read `startup` from `cue show run:<id> --json` (`usage.startup`). Assert that the
     second is smaller by at least the size of the fake listing, and that the run's
     transcript lists none of the fake skills and does list the project's skill.
  4. Run a job whose `policy.skills` names the project skill. Assert that the skill
     runs. Run a job that names a home-only skill. Assert that it does not, and that
     `cue validate` prints the warning.
  Print the measured startup tokens in both cases. Put them in the `docs/design.md` note.
- Run `test/ci.sh`, `GOOS=linux go vet ./...`, and `GOOS=darwin go vet ./...`.

## Open questions

1. A job that needs a user skill. Suggestion: warn at `validate` and require the author to
   copy the skill into the project's `.claude/skills/`. The alternative is a job field
   `user_skills: [name]` that builds a run-local plugin folder with `--plugin-dir`. It adds
   a field to `schema/job.v1.json` and a copy step. Build it only when a real job needs it.
2. The user's global `CLAUDE.md` (`~/.claude/CLAUDE.md`) no longer reaches a run, because
   it is part of the `user` source. This saves tokens, but a run loses the user's writing
   style rules. Suggestion: accept it. A job that needs a rule puts it in its skill or in
   the project's `CLAUDE.md`.
3. This spec could not run Claude Code, so the effect of `--setting-sources project,local`
   on user skills and agents rests on documentation and the task's analysis. Suggestion:
   merge the spec, and let the build's e2e script give the number. If the script shows
   that user skills still load, the build reports the item as failed and does not ship a
   guess.
