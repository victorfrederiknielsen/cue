---
id: CUE-27
title: 'Let a build run execute tests'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

A build run cannot run tests. The build skill says so, and the guard refuses `go test`,
`node`, and the scripts in `test/`. The run can only call `gofmt`, `go build`, and `go
vet` (2 calls per run median, 28 at most). GitHub CI is therefore the test loop:

- 21 of 39 tasks needed at least one fix run after CI failed (31 fix runs), and 9 needed a
  revision.
- A fix run starts a median of 3 minutes after the previous run (p90 17), and the user
  waits for CI each round ("testing still takes like 7 mins in CI").
- Runs ruum8, rsw6f, and ra97r asked a person to make a file (`font.bin`, golden files),
  because the run cannot execute `go run` or `go test`.
- Build runs end with "I could not run any tests here".
- When GitHub billing blocked CI on 2026-11-07, the pipeline had no test loop.

Let the build run execute the tests of the checkout in a sandbox:

- A policy rule that allows a named test command of the job (such as `go test ./...` in
  the worktree), with the run's sandbox: no network, writes only under the run folder, a
  time limit.
- Tests execute code that the run wrote. The design says what this code can reach, and
  the attack inputs go in `internal/guard/attacks_test.go`.
- The build skill runs the tests before it reports done, and says in the outcome which
  tests it ran.

## Open questions

- Does the same rule cover `go run` for a generator, and `node --test` for the gate kit?
- Which tests does the run skip (end-to-end scripts that start a daemon)?
- Does the gate run the tests itself in its ended hook as a second check, or is CI that
  check?

## Source

Analysis of 228 run transcripts and the user's sessions, 2026-11-04 to 2026-11-09.
