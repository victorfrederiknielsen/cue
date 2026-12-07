# CUE-7.5: Release and CI policy for Linux

This spec covers **slice 5**, the last slice of CUE-7 (`docs/specs/cue-7.md`, Open question
1; `docs/specs/cue-7/engineering.md`, sections 6 and 8). The PRD and the engineering design
are approved. This spec does not reopen their decisions. It builds on the code of slices 1
to 4 as it is on main. The build starts after CUE-7.4 has merged.

## Problem

CI and release do not yet follow the policy that CUE-7 decided.

- **Scripts need zsh.** `test/ci.sh`, `test/e2e.sh`, `test/init-e2e.sh`, and
  `test/release-build.sh` start with `#!/bin/zsh` and use zsh features: `print`,
  `${0:A:h}` (`init-e2e.sh:7`), `{1..$(( … ))}` (`e2e.sh:13`, `init-e2e.sh:16`), and the glob
  `<->` (`release-build.sh:7`). The `test` job installs zsh on Linux (`ci.yml:43-45`). A
  contributor on a stock Linux image cannot run `test/ci.sh` (R28).
- **No macOS check runs after a merge.** CI has no macOS job. The macOS-only code
  (launchd, the BSD process table, `daemon.log`) is tested by hand before a merge
  (`ci.yml:4-6`). A break sits on `main` until someone runs it (R23).
- **One variable moves both platforms.** `CI_RUNS_ON` (`ci.yml:40`, `release.yml:15`)
  picks the runner for every job. A self-hosted Mac setting would move the Linux job too
  (R24).
- **A push to `main` can cancel the run before it.** `ci.yml:31-33` cancels in-progress
  runs on every ref. A `macos` job on `main` would miss commits.
- **Nothing checks an upgrade.** No check starts a new binary on state that the last
  release wrote (R7, R23).
- **The release ships two archives from one macOS runner.** `release.yml` runs the tests
  and the build in one job on `macos-latest`. `test/release-build.sh:11` builds only
  darwin. It publishes in one step, so a failed upload leaves a partial release. A missing
  notes file falls back to generated notes (`release.yml:45-48`; R27).
- **The README names one archive** (`README.md:192`), has no table of platform
  differences (R10), and still says Linux is a non-goal (`README.md:41-43`) and "macOS only"
  (`README.md:622`).

## Goal

When this slice is done:

1. `test/ci.sh`, `test/e2e.sh`, `test/init-e2e.sh`, and `test/release-build.sh` start with
   `#!/bin/bash` and pass in bash 3.2 (the bash of macOS) and in bash 5 (Ubuntu). The
   `test` job installs no zsh.
2. Every pull request runs the `test` and `install` jobs on Linux.
3. **No workflow ever runs on a macOS runner** (amended 2026-11-08, after macOS minutes used
   up the account's budget). There is no `macos` job, not even by `workflow_dispatch`, and
   the release tests no archive on macOS. `TestWorkflowsRunOnlyOnUbuntu`
   (`internal/job/contrib_test.go`) fails on any `runs-on` that is not `ubuntu-latest`.
   Before a merge that touches macOS-only code, and before a tag, a person runs
   `test/ci.sh` on a Mac. Where the rest of this spec names a `macos` job, a darwin leg, or
   `CI_RUNS_ON_MACOS`, this rule replaces it.
4. No runner is a variable: `CI_RUNS_ON` is gone (#109), and this slice adds no runner
   variable. A branch `cue/…` runs on GitHub's Ubuntu runners like every other ref.
5. A push to `main` runs the upgrade check on Linux. It starts the new binary on state that
   the last release wrote, and the jobs and items are unchanged.
6. `test/release-build.sh` builds four archives, `cue-<version>-{darwin,linux}-{amd64,arm64}.tar.gz`,
   and one `SHA256SUMS`, on a Linux runner. CI builds with the command that the release
   uses.
7. A tag publishes a release only when the notes file `docs/releases/<tag>.md` exists, the
   tag is on `main`, and the tests pass on both platforms. The release is a draft until
   every file is uploaded. A failed run leaves a draft or nothing, never a partial public
   release.
8. The README has the platform table (R10), the archive names for each platform, and no
   "macOS only" or "Linux is a non-goal" text. `AGENTS.md` and `docs/design.md` match.

## Not in scope

- The service, the guard, the sandbox, and the secrets on Linux (slices 2 to 4).
- A CI job that runs the canaries. They need a model key, and the person who tags runs them
  by hand (PRD, Open question 7).
- A nightly macOS run (PRD, Open question 5) and a macOS job on a pull request (R21).
- A test of the darwin/amd64 binary. `macos-latest` is arm64 (engineering, Open question 5).
- A hang check for the daemon, and a lock file for two daemons (engineering, Open
  questions 2 and 3).
- The scripts that no CI job runs: `test/claude-*.sh`, `test/demo.sh`,
  `test/forward-e2e.sh`, `test/webhook-e2e.sh`, `test/council-fixture.sh`,
  `test/runview-fixture.sh`, `test/jobs-fixture.sh`. They stay zsh (Open question 3).
- `test/service-e2e.sh` (already bash) and the `install` job. They do not change.
- A release for a version. This spec changes the process, and does not tag.

## Design

### 1. Port four scripts from zsh to bash

Change `#!/bin/zsh` to `#!/bin/bash` in `test/ci.sh`, `test/e2e.sh`, `test/init-e2e.sh`, and
`test/release-build.sh`. The port runs in bash 3.2: no `mapfile`, no associative arrays,
no `${var,,}`. Replace the zsh features that these scripts use:

| zsh | bash |
|---|---|
| `print "text"` | `echo "text"` |
| `print -n 'text'` | `printf '%s' 'text'` |
| `print '…\n…'` (text with `\n`) | `printf '%b\n' '…\n…'` |
| `${0:A:h}` (`init-e2e.sh:7`) | `$(cd "$(dirname "$0")" && pwd)` |
| `for i in {1..$(( $1 * 5 ))}` (`e2e.sh:13`, `init-e2e.sh:16`) | `for i in $(seq 1 $(( $1 * 5 )))` |
| `[[ $version == v<->.<->.<->* ]]` (`release-build.sh:7`) | `[[ $version =~ $re ]]` with `re='^v[0-9]+\.[0-9]+\.[0-9]+'` in a variable (bash 3.2 reads a quoted pattern as text) |

Quote each variable that holds a path or a command, because bash splits an unquoted
variable and zsh does not. The `eval` strings in `want` stay as they are, with quoted
paths inside.

The build runs each script on macOS and on Linux, and fixes what else differs. Known
spots: `echo` that carries a backslash, `$(cat file)` in a word, and the `wc -l` padding
on macOS (compare numbers, not text).

`test/init-e2e.sh` changes in one more way, from engineering 6.1. It builds its own binary
with cgo and overwrites `bin/cue` (`init-e2e.sh:10`). Change it to `CUE=${CUE:-$PWD/bin/cue}`,
as `e2e.sh:4` does, and build nothing. `test/ci.sh` has built `bin/cue` before it calls the
script (`ci.sh:19`). The README test list (`README.md:617`) says to build first.

### 2. One build command: `test/build.sh`

New script `test/build.sh <output file> [version]`. It runs
`CGO_ENABLED=0 go build -trimpath -ldflags "-s -w [-X …/internal/version.Version=<version>]" -o <output file> ./cmd/cue`.
`GOOS` and `GOARCH` from the environment select the target.

- `test/release-build.sh` calls it once for each of the four targets. It now builds
  `darwin` and `linux`, each for `arm64` and `amd64`. It keeps the archive layout
  (`cue-<version>-<os>-<arch>/cue` and `README.md`).
- `test/ci.sh` builds `bin/cue` with it (`ci.sh:19`), so CI starts the same binary
  flags that the release ships (engineering 6.1). `go test -race` keeps the default cgo
  setting, because the race detector needs cgo.
- `SHA256SUMS`: use `shasum -a 256` when it exists, and `sha256sum` otherwise. The build
  runs on Linux, and a Linux image may have only `sha256sum`. Each line has the file name
  with no path, so `shasum -c` and `sha256sum -c` both read it.
- Make a Linux build the normal path. The cross-build works because `modernc.org/sqlite`
  is pure Go (engineering 6.3).

### 3. The release check: `test/release-check.sh`

New script `test/release-check.sh <tag> [folder]`. It exits 1, with a message, when:

- `<tag>` is not `v<major>.<minor>.<patch>` with an optional suffix (the rule of
  `release-build.sh:7`); or
- `<folder>/<tag>.md` is missing or empty. `<folder>` defaults to `docs/releases`.

Moving the test into a script lets `test/ci.sh` test it (see Tests). The workflow runs it
in the `check` job (Design 4).

### 4. `.github/workflows/release.yml`

The build gate refuses every change in `.github/`, so the build writes the scripts and the
docs, and leaves Designs 4 and 5 for a person, who makes them in a PR of their own after the
build merges. The build says so in its PR.

Replace the single job with five jobs. The trigger stays: a push of a tag `v*`.

1. **`check`** (hosted `ubuntu-latest`).
   - Fetch the full history. Fail when the tagged commit is not an ancestor of
     `origin/main` (the code of `release.yml:28-34`).
   - Run `test/release-check.sh "$GITHUB_REF_NAME"`.
   - The fallback to generated notes (`release.yml:45-48`) is removed (R27).
2. **`build`** (needs `check`; hosted `ubuntu-latest`). Run
   `test/release-build.sh "$GITHUB_REF_NAME" dist`. Upload `dist/` as the workflow artifact
   `dist`, with `if-no-files-found: error`.
3. **`test`** (needs `build`; a matrix of platforms). Each leg:
   1. checks out the tag, sets up Go and Node, and runs `test/ci.sh`;
   2. downloads the artifact `dist`, unpacks its own platform's archive, and runs
      `CUE=<archive>/cue QUICK=1 test/e2e.sh` and `CUE=<archive>/cue test/init-e2e.sh`, so
      the end-to-end tests run on the binary that ships (R24, R25);
   3. runs the upgrade check on the unpacked binary (Design 6).

   | Leg | Runner | Condition |
   |---|---|---|
   | linux-amd64 | `fromJSON(vars.CI_RUNS_ON_LINUX \|\| '"ubuntu-latest"')` | always |
   | darwin-arm64 | `fromJSON(vars.CI_RUNS_ON_MACOS \|\| '"macos-latest"')` | always |
   | linux-arm64 | `fromJSON(vars.CI_RUNS_ON_LINUX_ARM64)` | only when that variable is set |

   The `linux-arm64` leg is a separate job, `test-arm64`, with `if: vars.CI_RUNS_ON_LINUX_ARM64 != ''`.
   A job on a runner label that does not exist waits in the queue, as the macOS run did on
   2026-11-06. With the variable unset, the job is skipped, and the release notes say
   "linux/arm64: built, not tested" (Open question 1).
4. **`publish`** (needs `check`, `build`, `test`, `test-arm64`; hosted `ubuntu-latest`;
   `permissions: contents: write`). It runs when `check`, `build`, and `test` succeeded and
   `test-arm64` succeeded or was skipped. Write the condition with `!cancelled()` and the
   `needs.<job>.result` values, because a skipped `needs` job skips this job by default.
   Steps:
   1. Download the artifact `dist` and check out the tag (for the notes file).
   2. When a **draft** release for the tag exists from a failed run, delete it:
      `gh release delete "$tag" --yes`. A published release for the tag stops the job
      (`gh release create` fails): a second run never replaces a public release. Do not
      pass `--cleanup-tag`.
   3. `gh release create "$tag" dist/* --draft --verify-tag --title "$tag" --notes-file "docs/releases/$tag.md"`.
   4. `gh release edit "$tag" --draft=false`.

   A failed upload leaves a draft. The next run of the workflow deletes it (step 2) and
   starts again, with no clean-up by hand (R24).

`permissions: contents: read` is the default for the file. Only `publish` has write access,
and it runs no repository script after the tests. Give each `gh` command an explicit
`--repo "$GITHUB_REPOSITORY"`.

The header comment of `release.yml` says: the tag must be on `main`, the notes file is
required, a release has four archives, and a draft is the state of a failed run.

### 5. `.github/workflows/ci.yml`

- **Runner names.** Replace `CI_RUNS_ON` by two variables.
  - `test` (Linux): `runs-on: ${{ startsWith(github.head_ref || github.ref_name, 'cue/') && 'ubuntu-latest' || fromJSON(vars.CI_RUNS_ON_LINUX || '"ubuntu-latest"') }}`.
    `github.head_ref` is empty on a push and on `workflow_dispatch`. `github.ref_name`
    covers a dispatch on a `cue/` branch, which `ci.yml:10-11` does not cover today.
  - `macos`: `runs-on: ${{ startsWith(github.ref_name, 'cue/') && 'macos-latest' || fromJSON(vars.CI_RUNS_ON_MACOS || '"macos-latest"') }}`.
    `cue/` branches get the hosted runner, never a self-hosted Mac.
- **The `macos` job** has `if: github.event_name == 'workflow_dispatch'`. It runs only when
  a person starts it, never on a push or a pull request. It runs `test/ci.sh`, then the upgrade check on
  `bin/cue`. No other job in the file has a macOS runner. `timeout-minutes: 30`.
- **The `test` job** drops the zsh step (`ci.yml:43-45`). On `push` (that is, on `main`) it
  runs the upgrade check after `test/ci.sh`.
- **Concurrency.** `cancel-in-progress: ${{ github.event_name == 'pull_request' }}`. A push
  to `main` never cancels the run before it.
- **Permissions.** `contents: read` stays. The upgrade check needs no more: it reads
  published releases with `GH_TOKEN: ${{ github.token }}`.
- **Header comment.** Rewrite `ci.yml:1-20`: the jobs and where each runs, the two
  variables, the `cue/` rule for all runners, and "merge a code PR when `test` and
  `install` pass". `paths-ignore` stays.
- **A tag** runs the macOS tests in `release.yml`, not in `ci.yml`. A tag has no `push` trigger
  here, so a release has one run of each platform, not two (Open question 2).

The old variable `CI_RUNS_ON` is not read any more. The release notes of this change, and
the PR summary, tell the maintainer to set the two new variables when they used the old one.

### 6. The upgrade check: `test/upgrade-check.sh`

New bash script. Usage: `test/upgrade-check.sh <new cue binary>`. Environment:
`UPGRADE_FROM` (the path of the old binary; skips the download), `GH_REPO` (default
`$GITHUB_REPOSITORY`), `GH_TOKEN`.

1. **Find the old binary** (unless `UPGRADE_FROM` is set). Name the platform
   `<os>-<arch>` from `uname`: `darwin` or `linux`, and `arm64` or `amd64`
   (`aarch64` is `arm64`, `x86_64` is `amd64`). List releases with
   `gh release list --limit 20 --json tagName`. For each tag, newest first, try
   `gh release download <tag> --pattern "cue-*-<os>-<arch>.tar.gz" --pattern SHA256SUMS --dir <tmp>`.
   Use the first tag that has the archive. Check the archive against `SHA256SUMS`, unpack
   it, and take `cue` from it. When no release has an archive for the platform, print
   "upgrade check skipped: no earlier release has a <os>-<arch> archive" and exit 0. This
   is how the check starts to test Linux with the second Linux release, with no workflow
   change (engineering 6.1). Any other `gh` failure (no token, no network) exits 1.
2. **Write state with the old binary.** In a temporary folder, set `CUE_HOME`, `CUE_CONFIG`,
   and `CUE_NO_NOTIFY=1`. Write the exec-harness fixture of `e2e.sh:21-61`, reduced: a gate
   that reports two items and a skill stand-in that reports the first `done` and the second
   `needs-input`. Start the old binary as `cue daemon`, resume the job, wait until the first
   item is `done` and the second is `waiting`, then stop the daemon and wait for it to exit.
   Save `cue jobs --json` and `cue items --json` as they print before the stop.
3. **Start the new binary** on the same `CUE_HOME` and `CUE_CONFIG`. Wait until `cue jobs`
   answers. Fail with the daemon's output when it does not.
4. **Compare.** Print both lists again with the new binary and compare them after the
   script removes the fields that change with time. For items, compare `id`, `job`,
   `source_id`, `key`, `title`, `status`, `attempts`, `requeues`, `question`, `answer`,
   `gone`, and `run_id`. For jobs, compare the name, the paused state, and the holds; the
   build reads the output of `cmdJobs` (`internal/cli/cli.go:334`) and keeps the fields that
   do not hold a time. Use `python3` to read JSON, as `e2e.sh` does. Exit 1 and print both
   lists when they differ.
5. **Stop the new daemon.** A trap stops every daemon the script started and removes the
   folder, also when the script fails.

The script does not add a Go dependency and does not call a model.

### 7. `test/ci.sh`

Keep the order of the steps. Changes:

- Bash port (Design 1) and `test/build.sh` for the binary (Design 2).
- New step "release scripts" after "go test -race":
  - run `test/release-check.sh` against a temporary folder, once with no notes file (must
    fail) and once with a file (must pass);
  - run `test/release-build.sh v0.0.0 <tmp>/dist`; check that it has the four archives and
    a `SHA256SUMS` that `shasum -c` or `sha256sum -c` accepts; unpack the archive of the
    host platform and check that `cue version` prints `v0.0.0`;
  - run `UPGRADE_FROM=bin/cue test/upgrade-check.sh bin/cue`, which checks the script with
    no network.

### 8. Docs

Each slice updates the docs when it lands (R29). This slice changes:

- **`README.md`**
  - Remove "Linux" from the non-goal at `:41-43`.
  - Install (`:192`): the archive is `cue-<version>-<os>-<arch>.tar.gz`, with `<os>`
    `darwin` or `linux` and `<arch>` `arm64` or `amd64`. Show how to read both from
    `uname`, and give the check command for each platform (`shasum -a 256 -c --ignore-missing SHA256SUMS`
    works on both when `shasum` is installed; `sha256sum -c --ignore-missing SHA256SUMS`
    is the alternative on Linux). Remove "Linux is not supported yet" from `### On Linux`
    (`:204`).
  - New section "Platform differences": one table. Each row names the difference, what
    macOS does, what Linux does, what the user does about it, and where it shows (`cue doctor`,
    `cue validate`, or an error). The build takes the rows from the README and from the
    output of `cue doctor` and `cue validate` on main, and adds none that code does not
    show. The rows known today:
    service manager (launchd, systemd user units, lingering); logs (`daemon.log` and
    `launchd.log`, the journal); signing (a local identity, none); secrets (`keychain:` is
    the default, no `keychain:` and no default, `daemon.env`); the sandbox (Seatbelt,
    bubblewrap, user namespaces); desktop alerts (`osascript`, `notify-send`); the socket
    path limit (104 bytes, 108 bytes); `~/Documents`, `~/Desktop`, `~/Downloads` (launchd
    cannot read them, no such limit); `policy.system_tls` (opens the trust service, no
    effect); the `start` value of a run's process (microseconds since the epoch on macOS,
    clock ticks since boot on Linux; an identity value, not a time; Open question 4); and
    a store, which never moves between platforms.
  - Tests list (`:609-617`): `test/ci.sh` runs on macOS and Linux with bash; `test/init-e2e.sh`
    needs a built `bin/cue` or `CUE`; add `test/upgrade-check.sh`.
  - Limits (`:622-625`): remove "macOS only for now".
- **`AGENTS.md`**
  - Build and test (`:9-26`): add `test/upgrade-check.sh`; say that the scripts use bash 3.2
    syntax.
  - Release (`:32-41`): write the order as: notes file (with the canaries' result for both
    platforms and the supported targets, R26, R27); tag on `main`; the workflow checks,
    builds four archives, tests each platform, and publishes as a draft first. Say that a
    tag without a notes file fails, and that a failed run leaves a draft that the next run
    deletes. Say that darwin/amd64 is built and not tested, and that linux/arm64 is
    tested only when `CI_RUNS_ON_LINUX_ARM64` is set.
  - Add one rule under Conventions: a script that CI runs uses `#!/bin/bash` and works in
    bash 3.2.
- **`docs/design.md`**: new short section "CI and release" that holds the policy: Linux on
  every PR, macOS by hand and on a tag, a draft before a public release, the notes file, the upgrade
  check, and why no PR job runs on macOS (cost, R21). The build puts it next to the
  recovery section that slice 1 changed.

## Security

No change to the guard, the job policy, or the secrets. Nothing that the guard refuses
becomes allowed, so this slice adds no inputs to `internal/guard/attacks_test.go`.

The workflows decide where code runs, so these rules apply and the build keeps them:

- **No code from a `cue/` branch runs on a self-hosted runner.** Both runner expressions
  test `github.head_ref || github.ref_name`, so a `workflow_dispatch` on a `cue/` branch
  also gets a hosted runner. `ci.yml:10-11` covers only pull requests today.
- **No macOS job runs for a pull request.** The `macos` job runs only when a person starts
  it, or on a tag that the check job proved is on `main`.
- **The write token is in one job.** Only `publish` has `contents: write`. It runs after
  every test, and runs `gh` only. The upgrade check has a read token.
- **A public release is never replaced.** `publish` deletes only a draft.
- **The upgrade check checks the download** against `SHA256SUMS` before it runs the old binary.
  The binary comes from the repository's own release, through the token of the job.

## Tests

| File | Change |
|---|---|
| `test/ci.sh` | New step "release scripts" (Design 7): `release-check.sh` fails with no notes and passes with a notes file; `release-build.sh` builds four archives and a checkable `SHA256SUMS`, and the host archive prints its version; `upgrade-check.sh` passes with `UPGRADE_FROM=bin/cue`. |
| `test/upgrade-check.sh` | Also a negative case in `ci.sh`: with a fake old binary (a script that starts a different store) the compare step exits 1. The build chooses the cheapest fake that proves the compare. |
| `test/e2e.sh`, `test/init-e2e.sh`, `test/release-build.sh`, `test/ci.sh` | Pass in `/bin/bash` 3.2 on macOS and in bash 5 on Linux. This is the check of the port. |
| `.github/workflows/ci.yml` | The `test` job passes on the PR of this slice, with no zsh step. The `macos` job does not run on the PR or on `main`; it runs only by `workflow_dispatch` (hosted runner on a `cue/…` branch). |
| `.github/workflows/release.yml` | Not run by CI. Before the first real tag, the maintainer runs one dry release: a tag `v0.0.0-rc.1` on a commit of `main` that holds a notes file. The result goes into the PR. See Open question 5. |
| Go tests | `go test ./...` passes unchanged on both platforms. The build greps the Go tests for a script that starts zsh. If one exists, it is ported or skipped with a comment that names the reason. |

`GOOS=darwin go vet ./...` and `GOOS=linux go vet ./...` pass. No Go code changes in this slice.

## Open questions

1. **linux/arm64 in the release test.** Is the hosted runner `ubuntu-24.04-arm` available
   to this private repository? This spec adds the variable `CI_RUNS_ON_LINUX_ARM64`: when it
   is set, the release tests the arm64 binary; when it is not, the job is skipped and the
   notes say "built, not tested". Suggestion: merge as written, set the variable when the
   repository owner confirms the runner, and do not wait for it.
2. **macOS on a tag.** The task says a `macos` job on `main` and tags. This spec runs the
   macOS tests of a tag in `release.yml` (the `test` job, darwin leg), because the release
   must wait for them, and a second tag run in `ci.yml` would test the same commit twice at
   the macOS rate. Suggestion: keep it in `release.yml`.
3. **The scripts that stay zsh.** Seven scripts that no CI job runs still use zsh
   (see Not in scope). R28 asks only that `test/ci.sh` run on a stock image. Suggestion:
   leave them, and port one when someone needs it on Linux.
4. **The `start` value in run JSON** (CUE-7 Open question 2). Suggestion, as in the
   approved spec: keep the value, and list it in the platform table, as Design 8 does. A
   script that reads it as a time is wrong on macOS too.
5. **A dry run of the release.** No test can run a tag workflow before a real tag.
   Suggestion: the maintainer pushes `v0.0.0-rc.1` once, and deletes the release and the tag
   after. This also needs a notes file `docs/releases/v0.0.0-rc.1.md` on the tagged commit.
   Say if you prefer to test the first real release only.
6. **Required checks.** Branch protection should require `test` and `install`, and no
   macOS check. Only the repository owner can change it. Suggestion: set it when this
   merges.
