---
id: CUE-27.2
title: 'Use the test rule in the build job and skill'
status: Ready
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-27]
---

## Description

Slice 2 of CUE-27: Let a build run execute tests. The approved documents are `docs/specs/cue-27/` and `docs/specs/cue-27.md`. Build on the code of the slices before this one, as it landed on main.

Slice 2 of CUE-27. It needs slice 1 in a cue release. A cue binary that does not know
`policy.test` must not load the new `build.yaml`. The design is
`docs/specs/CUE-27/engineering.md`, sections "contrib/dev-cue", "Second check", "Rollout", and
"Slices".

## Scope

- `contrib/dev-cue/build.yaml`: add `test: {commands: ["go test -count=1 -timeout 7m"],
  timeout: 8m, max: 4}`. With the spike (1 × 5m), the total is 37m of the 60m
  `limit.timeout`. Update the comment at `build.yaml:93-95`: the spike stays for `TestShots`
  and points to the `test:` key.
- `contrib/dev-cue/skills/build/SKILL.md`: remove "You cannot run the tests" (lines 58-61).
  Add a step before the summary. While working, run the tests of the changed packages. Before
  reporting done, run `go test -count=1 -timeout 7m ./...` once. A call whose output has no
  `exit status:` line counts as not run. Run `git status` and name each file that the tests
  created or changed, because the gate commits every file in `out/wt`. List each test
  command, its exit status, and the failed packages in the outcome and the PR summary. For a
  `fix` item, run the package that CI named first. Remove the line at `SKILL.md:96` that tells
  the run to write "the tests did not run here; CI runs them".
- `contrib/dev-cue/SUMMARY.md:48` and `contrib/dev-cue/README.md:45`: change the text on tests.
- `contrib/dev-cue/build.gate.ts`: the ended hook refuses a diff that adds the text
  `CUE_TEST_SANDBOX` to any file, except a file that a constant of the gate lists. A person
  changes that list by hand. The gate refuses only changes under `.github/workflows/` today
  (`build.gate.ts:413,668`).
- `contrib/dev-cue/build.test.ts`: the ended hook refuses a diff that adds `CUE_TEST_SANDBOX`
  outside the listed files, and in `test/ci.sh`.
- `contrib/dev-cue/skills.test.ts:84`: the skill text names the test command and no longer
  says that tests cannot run.
- `internal/guard/spike_jobs_test.go` and `internal/job/contrib_test.go:123`: the build job's
  `policy.test` validates and its time sum fits.
- `docs/design.md:1798-1800`: the build capture paragraph names the test step.

CI stays the second check. The gate does not run the tests again, because the gate holds
`CUE_DEV_TOKEN` and runs without a sandbox.

## Before the build: three results from a person

A person gives these in the PR of this slice:

- **Spike 4 on Linux.** Run the scripts of spikes 1 and 3 on a Linux host in a job with
  `policy.spike`. Tests that fail only in the sandbox join the skip table. A socket that test
  code can reach outside the run blocks this slice until it is hidden.
- **The fix-run count.** How many of the 31 fix runs had a cause that `go test` in the sandbox
  catches (not `-race`, not `test/*.sh`, not the release scripts), and the cost per run (236 s
  cold on macOS). If the share is small, the PR says so, and the open question on `TestShots`
  decides whether it moves to `policy.test`.
- **Two runs at once.** Run two full test calls at the same time on the build host. If one
  takes more than 5 minutes, add `-p 2` to the allow-list and the prefix, or raise the limits.

## Upgrade

The user runs `contrib/dev-cue/install.sh`, then `cue validate`, `cue check`, and `cue
resume`, as for any job change. A build run takes up to 4 minutes longer per full test run.
