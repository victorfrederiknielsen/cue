---
size: large
stages: ux, engineering
---

# Plan for CUE-6: Show a run's progress in its PR

## Why this size
The preferred design adds a report verb (`cue report progress`) and a new gate hook. These change cue's report API, the protocol 2 gate envelope, and the daemon's hook queue. They also touch the security model: text that a run writes goes to GitHub through a hook that runs outside the sandbox and holds the token. The task already settles the what and the why, so there is no `prd` stage. Open questions remain about what a person sees on the PR, and about the hook's semantics.

## ux
- Personas: ux-designer, user (as a reviewer who follows a run on GitHub), operator, product
- Rounds: at most 2
- Focus:
  - What the draft PR body shows at each state: started, each round or step, failed, needs-input, and done.
  - The overall-state line, and the history comments: one comment per step or one edited comment. Avoid noise in the reviewer's notifications.
  - How the final summary (`contrib/dev-cue/SUMMARY.md`) replaces the progress body, and what stays.
  - How a run's updates fit with the reviewer's comments of CUE-4 in one conversation.
  - What cue's TUI and CLI show for progress, so that cue and GitHub tell the same story.

## engineering
- Personas: go-engineer, security, operator, maintainer
- Rounds: at most 3
- Focus:
  - Preferred design (`cue report progress` and a new gate hook) against the `policy.egress` alternative. Make one decision and record the reason.
  - The new hook: its name, its request in the envelope, when cue calls it, how often (the rate limit and coalescing), retries, and what happens to updates after `ended` or after a restart.
  - Where the PR opens as a draft: in `prepare`, or in the first progress hook. What branch and commit the draft needs before the run writes anything.
  - Security: a limit on progress text length and content, the secret scan that `ended` does today, Markdown and mention injection, and that a run can update only its own PR.
  - Changes to `contrib/dev-cue` gates (`lib.ts`, `council.gate.ts`, `build.gate.ts`) and to the council and build skills, so that they report progress.
  - Tests: the guard attack tests for the new verb, the store triggers, and the gate tests.

## spec
The spec must cover the report verb, the hook contract in `docs/design.md`, the daemon queue and rate limit, the draft-to-ready flow in the dev-cue gates, and the skill changes. Split it into two slices:
1. cue core: `cue report progress`, the hook, the rate limit, and the docs.
2. dev-cue: draft PR on start, progress updates from council and build runs, and ready-for-review at `ended`.
