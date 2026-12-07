# M0 Frame: Rosa

## The problem

`cue init` writes one fixed `dev:review` template (`internal/cli/cli.go`, `exampleJob`), and nothing reads the repository. The user must first learn triggers, gates, policy, and limits, and nothing says what a job costs per day.

## Who has it

A solo developer or a small team with a GitHub repository. Setplanner has 246 commits in 30 days, nearly all straight to `main`, and no `.github/`. Mono has 19 workflows; 7 are `workflow_dispatch` migrations.

## A good outcome

- The audit emits plain job YAML and gate files. `cue validate` and the kit's `--describe` check them. Every job lands paused.
- Suggestions reuse the gate kit (`internal/gate/kit`) and add no Go dependency.
- Each suggestion states its runs per day and cost per day, from evidence. Every run writes 30k to 50k start-up tokens (`docs/design.md`, "Found while building"), plus setplanner's 29 KB `CLAUDE.md`. One job per setplanner commit (about 8 a day) can alone pass the default `daily_cost` of 20.00.
- A test runs the flow on a fixture repository without model calls.

## Out of scope

New trigger kinds, a GitHub App, unattended production changes, and auto-resume of created jobs.

## Questions the design must answer

1. Does the audit run as an ordinary cue run under a read-only policy, or on a new path outside the guard? What file does it emit, and how does Go check it?
2. Does the LLM write gate code, or fill parameters of known gate templates? A gate runs outside the sandbox with the daemon's file rights (`docs/design.md`, "Gate"), so a generated gate is untrusted code.
3. How does a second `init` compare its suggestions with existing jobs, without overwriting hand edits (compare `kit.sum` in `gateInit`), and notice a stale clone? The local mono clone's last commit is 2026-10-15.
