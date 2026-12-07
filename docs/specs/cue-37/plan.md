---
size: medium
stages: engineering
rounds: 1
---

# Plan for CUE-37: One command to update the daemon and the jobs

## Why this size
One reason applies: **state**. The install must record the source commit for each installed file. That changes the install record that `internal/lifecycleinstall/record.go` writes, and installs made before this change have no such field. The upgrade path must read old records.

The other reasons do not apply. **reach**: the command installs files that the user already installs by hand, and no run gains access. **platform**: no new platform or service manager. **journey**: the drift warning is one line in three existing places, not a new flow. **product**: the task states who it is for and what it does; the open questions are design choices for engineering.

## engineering
- Personas: go-engineer, release-engineer, operator
- Focus:
  - Where the install records the source commit for each file, and how an old record without it reads (as "unknown source", not as drift).
  - How drift is found: compare the installed file with the file at the recorded commit, from a local checkout or from a git remote and branch in the lifecycle file. Pick one.
  - Whether the update waits for runs in flight or applies to the next run.
  - How the update command refuses a checkout that is behind `origin/main`, and how the user names a commit.
  - Where the drift check lives so that `cue doctor`, `cue show lifecycle:x`, and the TUI share one function.
- Scores:
  - upgrade: an existing install with no recorded commit keeps working. 10: no manual step, and no false drift warning.
  - stale-safety: the command cannot install old gates by mistake. 10: a stale checkout is refused unless the user names the commit.
  - run-safety: a run in flight is not broken by the update. 10: the update has a defined effect on each run state, and a test shows it.
  - single-source: one drift check serves all three surfaces. 10: doctor, show, and the TUI call the same code and print the same commit.

## spec
The spec covers:
- the update command: name, arguments, order (build, daemon install, lifecycle install), and the refusal rule;
- the record format change and the read of old records;
- the drift check and its three surfaces, with sample output;
- tests: stale checkout refused, old record read, drift shown, no job runs the command.

Work should split into two slices. Slice 1: record the source commit and show drift. Slice 2: the update command. Slice 2 depends on slice 1 only for the order check, so the slices can merge separately.
