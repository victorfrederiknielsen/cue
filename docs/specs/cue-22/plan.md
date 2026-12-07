---
size: medium
stages: engineering
rounds: 1
---

# Plan for CUE-22: Remove the most common tool errors in dev-cue runs

## Why this size
- **reach**: the task may allow a new Bash form (`sed -n <range>p <file>`) and may change which tools a run has (Grep, Glob). Both change what the guard allows. One engineering council can check this.
- **state**: does not apply. No store, protocol, or job file changes.
- **platform**, **journey**, **product**: do not apply. The task names its causes and its fixes. The doctor/TUI counter is an open question, and a spec can put it in a separate slice.
- Exactly one reason, so the size is medium with one stage.

## engineering
- Personas: security, go-engineer, maintainer
- Focus:
  - Why are Grep and Glob absent in a run, although `internal/harness/claude.go` allows them? Does the fix supply the tools or change the skill text?
  - Is `sed -n <range>p <file>` safe to allow? Which attack inputs must the guard still refuse (`sed -n '1e cmd'`, `w file`, `-i`, `-f`, several files)? Or is "use Read with `offset` and `limit`" enough?
  - How does a build run vet the other platform (`GOOS=linux go vet`) without a variable assignment, and without a wider guard?
  - What does the one shared paragraph on refused Bash forms say, and how do five skills use it without drift?
  - Should the error counter be in this task or in a separate one?
- Scores:
  - guard-integrity: the guard refuses every attack input that it refused before. 10: each new allowed form has a test with attack inputs, and no refusal is lost.
  - error-removal: the top causes in the table go away. 10: each cause has a fix that a run uses without trial.
  - single-source: the guard rules are written once. 10: one shared paragraph lists the refused forms, and the skills link to it.
  - verifiability: the next cause is visible. 10: the plan says how to measure the error rate after the change.

## spec
The spec must cover: the root cause of the missing Grep and Glob tools and the chosen fix; the decision on `sed -n` (allow with tests, or Read only); a way to vet another platform; the shared paragraph and the five skills that change; and tests for the guard. It should split into two slices: (1) the tool and skill text fixes, and (2) the guard change, if the council allows one. The error counter in `cue doctor` or the TUI goes in a separate task unless the council asks for it.
