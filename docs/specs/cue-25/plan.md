---
size: simple
stages: []
---

# Plan for CUE-25: One short outcome for each run

## Why this size
- reach: none. The change does not touch the guard, the sandbox, secrets, egress, or the files that a run may change.
- state: none that breaks. The `runs.summary` column and the `cue report summary <text>` verb already exist (`internal/store/runs.go`, `internal/cli/inrun.go`, `internal/daemon/runs.go`). The change fills the column and may add an optional argument to `cue report done`. Old job files and old stores keep working.
- platform: none. No new platform, install path, or service manager.
- journey: none. The TUI and `cue show` already have a place for the summary. The work shows one more field there.
- product: none. The task states the shape of the outcome, and its two open questions are design choices that the spec can settle.

## spec
The spec must cover:
- The outcome shape: a first line of at most about 100 characters, then the result link, what the run could not do, and the decisions that wait for a person.
- The path to `runs.summary`: either the existing `cue report summary` verb or an argument of `cue report done`. Choose one, and say what happens when a run gives none.
- The open questions of the task. Does the gate kit type the outcome, so that a gate can refuse a run with none? Is the PR body the outcome plus the detail in `out/summary.md`?
- Where the outcome shows: the TUI runs view, `cue show`, the inbox, and the PR body. Include 80x24 screenshots.
- The skills in `contrib/dev-cue/skills/` and `contrib/dev-cue/SUMMARY.md`: they stop asking for a second free-form summary.
- Tests for the gate kit, the daemon store path, and the dev-cue skill tests.

Split the work into two slices:
1. Capture: the report path, the store, the gate kit type, and the skills.
2. Display: the TUI, `cue show`, the inbox, and the PR body.
