# CUE-1: Add a build job for Ready tasks

## Problem

A task with the status Ready has an approved spec, but nothing builds it. Today the user
or a Claude Code session writes the code by hand. The `spec-draft` job ends at an approved
spec, so the path from idea to code stops halfway.

A build run needs two things that cue does not give a run today:

1. **A checkout that it can change.** The sandbox lets a run write only to its item's
   `out/` folder (`internal/harness/claude.go`, the `allowWrite` list).
2. **A way to check its code.** The guard refuses `sh`, `bash`, `node`, and `python` as
   run commands (`refusedCommands` in `internal/job/policy.go`), because they give a shell
   that the guard cannot see into. `go test` is not on that list, but it does the same: a
   test can start `bash`. So running the tests in a run is the same as giving it a shell.

## Goal

- Each task with the status Ready on `main`, and with a spec in `docs/specs/<task>.md` on
  `main`, gets one build PR. The PR holds the code, the tests, and the task's move to Done.
- Merging the build PR approves the code.
- The run never gets a shell, a git write, or network access.
- When CI fails on a build PR, the job tries to fix it, at most 3 times.

## Not in scope

- Running `go test` or `node --test` in a run. CI runs the tests (see **Design**).
- Changes to the spec. A build that finds the spec wrong asks the user; it does not edit
  `docs/specs/`.
- Tasks without a spec. A Ready task without `docs/specs/<task>.md` starts nothing.
- Merging. Only the user merges.

## Design

The job follows `spec-draft` (`contrib/dev-cue/spec.gate.ts`): the run writes only in its
item's `out/` folder, and the gate's `ended` hook does every write to git and GitHub.

### Items

| Source ID | When |
|---|---|
| `<task>:build` | The task is Ready on `main`, and `docs/specs/<task>.md` exists on `main`. |
| `<task>:fix@<sha12>` | The PR on `cue/<task>-build` is open, its head is `<sha12>`, CI failed on it, and the branch has fewer than 4 cue commits. |

An item is `gone` when its task leaves Ready on `main`, or when its PR closes.

### prepare

- `build`: make a shared clone of `main` in `<dir>/out/wt`, so the run can edit it. Copy
  the task and the spec next to it.
- `fix`: the same, at the PR head. Also write the failed CI job's log to `<dir>/ci.log`,
  through the GitHub API (the hook has network and `GH_TOKEN`).

### The run (skill `build`)

The run reads the spec and the task, and changes files in `out/wt` with Read, Edit, and
Write. It writes a PR summary to `out/summary.md`. It may run:

- the read commands of `spec-draft` (`ls`, `cat`, `grep`, `git log`, `git diff`, and so on);
- `gofmt -l` and `gofmt -w` on paths in `out/wt`;
- `go build ./...` and `go vet ./...` in `out/wt` (see **Guard**).

It may not run `go test`, `node`, `make`, or a script from the repository.

### ended

`ended` runs only when the item is done. It never runs git in `out/wt`: the run controls
that folder's git config, and git config can name commands to run (filters, `diff.external`,
`core.pager`). Instead it:

1. Lists the regular files in `out/wt` with `lstat`, skipping `.git/`.
2. Compares them with the base tree in a new clone, and writes the changed and new files
   there. A file missing from `out/wt` is a deletion.
3. Refuses the whole change, and asks the user in the inbox, when:
   - a path is a symlink or not a regular file;
   - a path is in `.github/`, `backlog/`, `docs/specs/`, or `contrib/*/.cue/`, or is a
     `.gitattributes` or `.gitmodules` file;
   - a file is larger than 1 MB, more than 200 files change, or the change is larger than
     2 MB;
   - a changed line matches a secret pattern: `ghp_`, `github_pat_`, `gho_`, `sk-ant-`,
     `AKIA[0-9A-Z]{16}`, or `-----BEGIN [A-Z ]*PRIVATE KEY-----`.
4. Sets the task's status to Done, commits as `cue`, pushes `cue/<task>-build`, and opens
   the PR, or updates it for a `fix` item.

### Guard and harness

- Add `go test`, `go run`, `go generate`, `go tool`, and `go env -w` to the refused
  commands, with `node` and `python`. Today a job may allow `go test` without a warning.
- Allow `go build` and `go vet` only with package patterns that start with `./`, and with
  no flags. `-toolexec`, `-vettool`, `-exec`, `-overlay`, `-o`, and `-modfile` run or
  write things outside the rules.
- When a policy allows `go build` or `go vet`, the harness sets these in the run's
  environment: `GOCACHE=<run dir>/gocache` (and adds it to `allowWrite`),
  `CGO_ENABLED=0`, `GOFLAGS=-mod=readonly`, `GOPROXY=off`, and `GOTOOLCHAIN=local`. The
  modules come from `~/go/pkg/mod`, which the policy must let the run read.

### CI

CI runs the tests on the build PR. A build PR's code was written by an agent, so it must
never run on the user's Mac outside the sandbox. `ci.yml` runs a PR from a `cue/` branch on
`macos-latest` even when `CI_RUNS_ON` names a self-hosted runner.

### Files

- `contrib/dev-cue/build.gate.ts`, `build.test.ts`, `build.yaml`, `skills/build/SKILL.md`,
  and `install.sh` (install both jobs).
- `internal/job/policy.go`, `internal/guard/` (the `go` rule), `internal/harness/claude.go`
  and `harness.go` (the Go environment).
- `.github/workflows/ci.yml` (the runner rule for `cue/` branches).
- `docs/design.md`: a section on the build job and the `go` rule. `README.md`: the
  refused commands.

## Security

This change allows `go build` and `go vet` in a run, which were not refused before but no
job used. It refuses more `go` commands than today.

What it still refuses, as attack inputs for `internal/guard/attacks_test.go`:

- `go test ./...`, `go run .`, `go generate ./...`, `go tool compile`, `go env -w GOFLAGS=-toolexec=sh`
- `go build -toolexec=/bin/sh ./...`, `go vet -vettool=/bin/sh ./...`, `go build -o /tmp/x ./...`
- `go build -overlay=/tmp/o.json ./...`, `go build -modfile=/tmp/go.mod ./...`, `go build /etc/...`
- `GOFLAGS=-toolexec=sh go build ./...` (an assignment, refused today; keep it in the list)

The `ended` hook is new code that runs outside the sandbox on files a run wrote. Its tests
must show that it refuses each case in **ended**, step 3, and that it runs no git command
in `out/wt`.

A run can read files that the sandbox's `denyRead` list does not name, and a build PR
could carry them to GitHub. The secret patterns in `ended` lower that risk; they do not
remove it. The PR goes only to this private repository, and the user reviews it before
the merge.

## Tests

- `contrib/dev-cue/build.test.ts`: items for Ready tasks with and without a spec; `fix`
  items and the limit of 3; every refusal in **ended**; the commit's exact file list; no
  git command in `out/wt` (check `sh.calls`).
- `internal/guard/attacks_test.go`: the inputs in **Security**.
- `internal/job`: the refused `go` commands in `ValidatePolicy`.
- `internal/harness`: the Go environment and the `gocache` write path, only when the
  policy allows `go build` or `go vet`.
- `internal/gate/contrib_test.go`: the build job's vars and policy, as for `spec-draft`.

## Decisions

The user decided these on 2026-11-06, when approving the spec:

1. **Tests run in CI only.** A run never gets `go test`. A build learns about a failing
   test from CI, which costs one fix round.
2. **At most 3 fix rounds.** After the third failed CI run, the job asks the user.
3. **A build may change `README.md` and `docs/design.md`** without asking, as AGENTS.md
   asks for every change.
