# Working on cue

Read `README.md` first: it says what cue is, how to install it, and how it keeps runs safe.
`docs/reference.md` describes every feature for users, and `CONTRIBUTING.md` is the short
version of this file for people. `docs/design.md` has the detail: the item transition table, the guard, the shim, recovery,
and the alternatives that were rejected. Change it when a change alters the design.

## Build and test

```sh
test/ci.sh              # what CI runs (.github/workflows/ci.yml); run it before you push
go build -o bin/cue ./cmd/cue
go vet ./...
GOOS=darwin go vet ./...   # check the other platform's code before you push
GOOS=linux go vet ./...    # test/ci.sh does both; a cue run does not set GOOS
go test -race ./...
QUICK=1 test/e2e.sh     # daemon, gate, shim, journal, recovery; no model calls; QUICK skips one slow section
test/upgrade-check.sh bin/cue # a new binary on the state of the last release; needs gh and GH_REPO, or UPGRADE_FROM=<old binary>
test/claude-e2e.sh      # the guard on real Claude Code with Haiku; costs a few cents
test/claude-items-e2e.sh # item folders of a protocol 2 gate on real Claude Code; a few cents
test/claude-settings-e2e.sh # project settings in a run's cwd on real Claude Code; a few cents
test/claude-startup-e2e.sh # start-up size of a run with and without the user's skills and agents, on real Claude Code; a few cents
go run ./cmd/cue-dev    # the TUI from source, restarted on every save
test/demo.sh            # the TUI on a sample daemon in /tmp/cue-demo
CUE_SERVICE_E2E=1 test/service-e2e.sh # install, doctor, reinstall with a run, and uninstall of the Linux service; needs a systemd user session; changes the real user's units
test/webhook-e2e.sh     # webhook deliveries on a sample daemon in a new /tmp/cue-hook.XXXXXX (KEEP=1 keeps it)
zsh test/forward-e2e.sh # the forwarder with a fake gh on a sample daemon in a new /tmp/cue-fwd.XXXXXX: a push starts a check within 2 s
```

The scripts that CI runs (`test/ci.sh`, `test/e2e.sh`,
`test/build.sh`, `test/release-build.sh`, `test/release-check.sh`, `test/upgrade-check.sh`,
and `test/workflow-check.sh`) start with `#!/bin/bash` and use bash 3.2 syntax, the bash of macOS.

Go 1.26 (`go.mod` pins the toolchain). Dependencies: Bubble Tea v1.3.6, Bubbles v0.21.0,
Lip Gloss v1.1.0, `modernc.org/sqlite`, yaml.v3, robfig/cron. Do not add others without a
reason.

## Release

1. Write the notes in `docs/releases/v<major>.<minor>.<patch>.md` and merge them into `main`.
   The notes give the result of the canaries (`cue doctor --canaries`) on both platforms,
   and the supported targets.
2. Tag a commit on `main`, such as `git tag v0.1.0 && git push origin v0.1.0`.
3. `.github/workflows/release.yml` checks the tag and the notes file, builds four archives
   with `test/release-build.sh`, tests the linux/amd64 archive, and then publishes. The
   release is a draft until every file is uploaded. Only the publish job can write to the repository. No workflow runs on
   a macOS runner, so run `test/ci.sh` on a Mac before step 2.

A tag that is not on `main`, or that has no notes file, fails the check. A failed run
leaves a draft or nothing. The next run deletes the draft and starts again. A published
release is never replaced.

darwin/amd64 and linux/arm64 are built and not tested; the notes say so. darwin/arm64 is
tested by the `test/ci.sh` run on a Mac before the tag.

Each action in a workflow is pinned to a full commit SHA with a `# vX.Y.Z` comment, and
`test/workflow-check.sh` checks the pins and the permissions ("CI and release" in
`docs/design.md`).

Only the user tags a release. The version is stamped into `internal/version` at build time;
a build without it is `dev`, with its commit.

## Layout

| Package | What it holds |
|---|---|
| `cmd/cue` | the one binary; every role is a subcommand |
| `cmd/cue-dev` | the TUI dev runner |
| `internal/paths` | file locations; `CUE_HOME`, `CUE_CONFIG`, and `CUE_SHARE` move them |
| `internal/version` | the build's version, stamped at release; `dev` with the commit otherwise |
| `internal/job` | job files, lifecycles, validation, templates, policy, refused and egress commands |
| `internal/config` | `~/.config/cue/config.yaml`: `Load`, `LoadChecked` (with the error), and `Live` (the six keys that the daemon reloads) |
| `internal/settings` | the table of settings that the TUI edits, their checks, the YAML writer that changes one value, list, or mapping in place (`yamlwrite.go`, `yamlnode.go`), the lexer that edits the `job({...})` literal of a `.job.ts` source (`jobts.go`), the targets and base checks of an install folder (`target.go`), the rule for a change that widens a run (`widen.go`), and `Check` and `Save` |
| `internal/store` | SQLite: items and their transitions, runs, keys, guard decisions, gate checks, webhook deliveries |
| `internal/gate` | runs a gate and parses its output; protocol 2: types (`schema.go`, with the `context` keyword and `ContextFiles`), hooks (`v2.go`), prepare checks; the render of a job source (`render.go`: `RenderFile`, and `RenderJobFile` with the modules that the render loaded) |
| `internal/gate/kit` | the TypeScript gate kit (KIT 13: `gate.ts`, `run.ts`, `github.ts` for git, GitHub, and the merge of main into a PR, and `output.ts` for a run's files), embedded; `job()` holds a job and its gate in one source; `run.ts` also renders a job source (`--render`, for `cue job render`); `jev()` asks TypeSafe typed questions; its tests are in `kit/testdata` (`node --test`) |
| `internal/daemon` | scheduling, dispatch, the control API, the webhook listener (`webhook.go`), the inbox, holds (`ReleaseBudgetHold` clears a budget hold without an unpause), recovery |
| `internal/shim` | one process per run: process tree, guard socket, journal, timeout, exit record; the first message of a run with context files (`context.go`) |
| `internal/guard` | the tool-call decision: shell parsing, paths, commands, repos, egress, MCP |
| `internal/lifecycleinstall` | `cue install lifecycle:`: the plan of files from a source folder, the install record of that folder (`record.go`), and the all-or-none write |
| `internal/harness` | the Claude Code adapter: settings file, system prompt, arguments |
| `internal/protocol` | files and messages between the daemon, shim, and hook |
| `internal/proc` | the process table and process start values: BSD sysctls on macOS, `/proc` on Linux |
| `internal/client` | the control API client (Unix socket, token, events) |
| `internal/flow` | the graph of a lifecycle as lines of segments with roles: nodes, hand-overs, item kinds, counts, and the glyph rule of a job; it imports `internal/daemon` and the standard library only |
| `internal/cli` | commands, `doctor`, and the service: launchd and signing in `service_darwin.go`, systemd in `service_linux.go` |
| `internal/tui` | the TUI; `jobrows.go` is the Jobs tab row model; `drive_test.go` captures screens for reviews |
| `schema/job.v1.json` | the job file schema |
| `test/` | end-to-end scripts and sample daemons |
| `backlog/` | the task tracker ([Backlog.md](https://github.com/MrLesk/Backlog.md)): `config.yml` and one file per task in `tasks/` |
| `docs/specs/` | one spec per task, `<task id>.md`, and the task's plan and stage documents in `<task id>/`; `README.md` has the format |
| `contrib/dev-cue` | the jobs that develop cue: `triage` plans an idea, the `council-*` jobs write its PRD, UX, and engineering documents, `spec-draft` writes the spec, `build` writes the code, `review` reviews the build PR |

## Tasks and specs

A task moves Idea → Ready → Done, and only its status and documents on `main` count. The
`triage` job plans each Idea task: its size, and the stages (`prd`, `ux`, `engineering`)
that a council of personas writes before the spec. A simple idea has no stages. Each
stage and the spec is a PR, and merging it approves it; `spec-draft`'s PR moves the task
to Ready. The `build` job builds each Ready task with a spec, and opens a PR that moves it
to Done. Merging that PR approves the code. To add an idea, add a task file with
`status: Idea` (or run `backlog task create`) and merge it. Build only what a merged spec
says.

CI does not run on a change only to `backlog/` and `docs/specs/`, so merge a task or a
spec PR without waiting.

## Rules

- **Never touch the installed daemon** (`~/.local/state/cue`, launchd `com.cue.daemon`) or
  the user's jobs in `~/.config/cue/jobs` while you test. Start a sample daemon with its
  own `CUE_HOME` and `CUE_CONFIG` (see `test/council-fixture.sh` and `test/demo.sh`), and
  stop it by the pid you recorded.
- Do not kill Claude Code processes by name; stop runs with `cue cancel`.
- A gate gets a secret only through `gate.env`, with a source in `config.yaml` `secrets`.
  Never put `TYPESAFE_API_KEY` or another gate secret in `policy.env` of a run. A gate sends
  to a third party only what `jev()` sends (see "Gates that call a model service" in
  `docs/design.md`), and the guard does not cover a gate.
- Unix socket paths have a 104-byte limit on macOS, so test state lives under `/tmp`.
- The control socket never listens on TCP. The webhook listener serves only
  `POST /hooks/<job>` and `POST /hooks`, answers every refusal of a signature or job with
  the same 404, and never reaches a control action.
- A webhook delivery never reaches an argument, an environment variable, or a prompt. The
  forwarder supervisor builds its argument list from the validated config and the secret, and
  its environment is `HOME` and `PATH`. A gate reads a payload as a hint, never as truth.
- No run reads `forward.secret` in the state folder, and no run writes the daemon config:
  `webhooks.forward` runs a process with the user's `gh` login. The guard's
  `~/.local/state/cue/**` rule and the policy globs deny both; `internal/guard/attacks_test.go`
  holds the inputs.
- launchd agents cannot read `~/Documents`. Jobs need a `cwd` outside it.
- Reinstall with `bin/cue daemon install` only when the user asks. It signs the binary with
  the local identity "cue local signing", so macOS keeps its file-access decisions.
- Work in a git worktree on a branch. `main` moves only by a merged PR or a fast-forward
  push; a PR may merge with a merge commit. Never force-push `main`.

## Conventions

- Prose (README, help, messages, commit messages) is plain language: short sentences,
  active voice, one term per concept. Refer to objects as `job:x`, `run:x`, `item:x` in
  the CLI, and as "run x" in TUI prose.
- Code comments describe what the code does. The reasons for a change go in the commit
  message.
- Platform code goes in `_darwin.go` and `_linux.go` files that give the same functions.
  Do not test `runtime.GOOS`.
- A script that CI runs uses `#!/bin/bash` and works in bash 3.2 (no `mapfile`, no
  associative arrays, no `${var,,}`). Do not use zsh features such as `print`, `${0:A:h}`,
  or `<->` in it.
- Every change comes with tests. TUI changes extend `internal/tui/view_test.go`. Guard
  changes add the attack inputs to `internal/guard/attacks_test.go`.
- The guard denies by default. A new tool, command, or flag is refused until a rule
  allows it, and a rule that allows more needs a test that shows what it still refuses.
- The guard's lists (`job.AlwaysDeniedPaths`, `job.AlwaysDeniedWrites`, the refused
  commands) are shared by macOS and Linux: a path that does not exist on one platform
  costs nothing there. Only the shared temp folder differs (`temp_darwin.go` allows
  `os.TempDir()`; Linux allows none, and a run writes its own `<run dir>/tmp`). Each new
  rule needs an attack input and an allowed form in `internal/guard/attacks_test.go`, and
  Linux-only cases go in a `_linux_test.go` file. Run `test/ci.sh` on both platforms, for
  example Linux in a `golang` container, before a guard or sandbox change merges.
- The TUI keeps its rules (see "Work on the TUI" in `CONTRIBUTING.md`): one meaning per key, glyph, and colour;
  only valid keys in the key bar; the detail block at the bottom; ANSI-aware widths with
  `fit`, `cell`, and `rcell`; relative times; no line wider than the screen.
- To review a TUI change, capture screens with `TestDrive` and a flow script against a
  sample daemon (`test/council-fixture.sh`). `internal/tui/drive_test.go` shows how.
