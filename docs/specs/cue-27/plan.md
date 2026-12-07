---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-27: Let a build run execute tests

## Why this size
One reason applies: **reach**. A build run would execute code that it wrote, so the change alters what a run can reach and do: the guard, the sandbox, and the files that a run may change. No other reason applies: no stored state changes, no platform is added, no user journey spans screens, and the task answers the product question (a test loop inside the run). Reach alone makes the plan medium with one `engineering` stage.

## engineering
- Personas: security, go-engineer, maintainer, operator
- Focus:
  - What can test code reach under the run's sandbox (network, files, processes, secrets, the daemon state), on macOS and on Linux?
  - How does a policy rule name an allowed test command with literal arguments, and what does it still refuse (`go test` flags such as `-exec`, `-toolexec`, `-overlay`; `go run`; `node`; scripts in `test/`)?
  - Which tests does a run skip (end-to-end scripts that start a daemon), and how does the rule keep them out?
  - Does the gate run the tests again in its ended hook, or is CI the second check?
  - How does the build skill run the tests before it reports done, and how does the outcome name the tests that ran?
- Scores:
  - containment: test code cannot reach more than a build run can reach today. 10: every new attack input in `internal/guard/attacks_test.go` is refused on both platforms, and the sandbox has no network and no write outside the run folder.
  - rule-precision: the rule allows only the named test commands. 10: each flag and form that runs other code has a refusal test, and the allowed form is tested.
  - platform-parity: the rule behaves the same on macOS and Linux. 10: `test/ci.sh` passes on both, and the Linux-only gaps are listed.
  - loop-speed: a run saves CI rounds. 10: the run catches the failures that cause fix runs today, within a stated time limit.
  - second-check: the design says what verifies a run's test claim. 10: one named check (gate hook or CI) fails when the run's claim is false.

## spec
The spec covers: the policy rule and its sandbox settings, the guard changes with attack inputs, the build skill change (run the tests, report which ones), the answer on `go run` and `node --test`, the skip list, the second check, and the change to `docs/design.md`. Split into two slices: (1) the guard rule and sandbox with attack tests, (2) the build skill and gate change that use it.
